package verification

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/testdata/memds"
)

type stubConfig map[string]string

func (c stubConfig) Lookup(key string) (string, bool) { v, ok := c[key]; return v, ok }

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type captureDelivery struct {
	mu       sync.Mutex
	messages []api.Message
	failErr  error
}

func (*captureDelivery) Ready(context.Context) (bool, error) { return true, nil }
func (c *captureDelivery) Deliver(_ context.Context, msg api.Message) (api.DeliveryResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failErr != nil {
		return api.DeliveryResult{Stage: "rejected"}, c.failErr
	}
	c.messages = append(c.messages, msg)
	return api.DeliveryResult{Stage: "accepted"}, nil
}

func (c *captureDelivery) Last() (api.Message, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.messages) == 0 {
		return api.Message{}, false
	}
	return c.messages[len(c.messages)-1], true
}

type testRoutes map[string]http.Handler

func (r testRoutes) AddRoute(rt transport.Route) error {
	r[rt.Method+" "+rt.Path] = rt.Handle
	return nil
}

type testResponder struct{}

func (testResponder) OK(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (testResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (testResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (testResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if spec.RetryAfter > 0 {
		w.Header().Set("Retry-After", "60")
	}
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{Error: transport.ErrorBody{Code: spec.Code, Message: spec.Message}})
}
func (testResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

type denyMailPolicy struct{}

func (denyMailPolicy) AllowOrigin(context.Context, admission.Class) bool { return true }
func (denyMailPolicy) Begin(context.Context, admission.Class, admission.Subject) (func(), bool) {
	return nil, false
}

func extractTokenFromMessage(t *testing.T, text string) string {
	t.Helper()
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "http://") || strings.HasPrefix(line, "https://") {
			u, err := url.Parse(line)
			if err != nil {
				t.Fatalf("parse magic link url %q: %v", line, err)
			}
			tok := u.Query().Get("token")
			if tok != "" {
				return tok
			}
		}
	}
	t.Fatalf("no magic link token URL found in text:\n%s", text)
	return ""
}

type testBrandingReader struct{}

func (testBrandingReader) GetRaw(_ context.Context, namespace string) ([]byte, int64, bool, error) {
	return []byte(`{"publicBaseUrl":"https://public.example.test/library/"}`), 1, namespace == "site.branding", nil
}

func TestMagicLinkLifecycleSingleUseRaceAndAlertsDatastore(t *testing.T) {
	ctx := t.Context()
	st := memds.NewStore("magic-link")
	if err := store.Descriptor().Prepare(ctx, st); err != nil {
		t.Fatalf("prepare descriptor: %v", err)
	}
	router := memds.NewRouter(st)

	settings, err := LoadMagicLinkSettings(ctx, stubConfig{"SERVER_ROOT_URL": "https://app.kanri.test/"})
	if err != nil || settings.RootURL != "https://app.kanri.test" {
		t.Fatalf("unexpected settings: %+v err=%v", settings, err)
	}
	dotSettings, err := LoadMagicLinkSettings(ctx, stubConfig{"SERVER_ROOT_URL": ".kanri.test"})
	if err != nil || dotSettings.RootURL != "https://kanri.test" {
		t.Fatalf("unexpected dot settings: %+v err=%v", dotSettings, err)
	}

	units := new(unitSink)
	templates, err := RegisterTemplates(units)
	if err != nil {
		t.Fatal(err)
	}
	if err := units.unit.Init(ctx, nil, nil); err != nil {
		t.Fatal(err)
	}

	storage, err := BindMagicLinkStorage(MagicLinkStorageInputs{Router: router})
	if err != nil {
		t.Fatal(err)
	}
	clk := &testClock{now: time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)}
	mailer := &captureDelivery{}
	routes := testRoutes{}
	outs, err := BindMagicLink(MagicLinkInputs{
		Settings:   settings,
		RuntimeCfg: testBrandingReader{},
		Storage:    storage,
		Templates:  templates,
		Mailer:     mailer,
		Responder:  testResponder{},
		Routes:     routes,
		Clock:      clk,
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := routes["POST /api/v1/auth/magic-link"]
	if handler == nil {
		t.Fatal("POST /api/v1/auth/magic-link route was not registered")
	}

	// 1. Invalid email -> 422.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/magic-link", strings.NewReader(`{"email":"not-an-email"}`)))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid email status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 2. Valid request -> 200 OK, stores ONLY SHA-256 hash in magic-login-tokens, delivers URL.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/magic-link", strings.NewReader(`{"email":"Alice@Example.Test"}`))
	req = req.WithContext(transport.WithAcceptedLocales(req.Context(), []string{"zh-Hans"}))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"sent":true`) {
		t.Fatalf("magic link request failed: status=%d body=%s", rec.Code, rec.Body.String())
	}
	msg, ok := mailer.Last()
	if !ok || msg.Recipient != "Alice@Example.Test" || !strings.Contains(msg.Text, "https://public.example.test/library/auth/magic-link?token=") {
		t.Fatalf("unexpected delivered magic link mail: %+v", msg)
	}
	rawToken := extractTokenFromMessage(t, msg.Text)

	// Verify raw token is NOT stored verbatim.
	var stored map[string]any
	found, err := st.Collection("magic-login-tokens").FindOne(ctx, datastore.Eq("emailLowerCase", "alice@example.test"), &stored)
	if err != nil || !found {
		t.Fatalf("stored magic-login-tokens missing: found=%v err=%v", found, err)
	}
	if stored["tokenHash"] == rawToken || len(stored["tokenHash"].(string)) != 64 {
		t.Fatalf("expected 64-char sha256 hex tokenHash distinct from raw token, got %v", stored["tokenHash"])
	}

	// 3. Concurrent atomic CAS consume: 10 goroutines race on the same raw token -> EXACTLY 1 succeeds!
	var wins atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			res, ok, err := outs.MagicLink.ConsumeMagicLink(ctx, rawToken)
			if err != nil {
				t.Errorf("consume error: %v", err)
				return
			}
			if ok {
				if res.EmailLowerCase != "alice@example.test" {
					t.Errorf("unexpected emailLowerCase: %q", res.EmailLowerCase)
				}
				wins.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("expected exactly 1 atomic CAS consume win, got %d", wins.Load())
	}

	// 4. Expired token cannot be consumed.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/magic-link", strings.NewReader(`{"email":"expiring@example.test"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	msg, _ = mailer.Last()
	expToken := extractTokenFromMessage(t, msg.Text)
	clk.Advance(16 * time.Minute)
	if _, ok, err := outs.MagicLink.ConsumeMagicLink(ctx, expToken); err != nil || ok {
		t.Fatalf("expired token should not verify: ok=%v err=%v", ok, err)
	}

	// 5. Delivery failure rolls back token doc and returns 503.
	mailer.failErr = errors.New("smtp unavailable")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/magic-link", strings.NewReader(`{"email":"failed@example.test"}`)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on delivery error, got %d body=%s", rec.Code, rec.Body.String())
	}
	cnt, err := st.Collection("magic-login-tokens").Count(ctx, datastore.Eq("emailLowerCase", "failed@example.test"))
	if err != nil || cnt != 0 {
		t.Fatalf("expected unsent token cleanup, count=%d err=%v", cnt, err)
	}
	mailer.failErr = nil

	// 6. Rate limiting via admission.Mail -> 429.
	limitedRoutes := testRoutes{}
	_, err = BindMagicLink(MagicLinkInputs{
		Settings:  settings,
		Storage:   storage,
		Templates: templates,
		Mailer:    mailer,
		Responder: testResponder{},
		Routes:    limitedRoutes,
		Admission: denyMailPolicy{},
		Clock:     clk,
	})
	if err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	limitedRoutes["POST /api/v1/auth/magic-link"].ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/magic-link", strings.NewReader(`{"email":"limited@example.test"}`)))
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on rate limit, got %d", rec.Code)
	}

	// 7. Security alert delivery renders localized email.
	if err := outs.SecurityAlert.SendLoginAlert(ctx, api.LoginAlertInput{
		RecipientEmail: "alice@example.test",
		Locale:         "ja",
		MaskedIP:       "198.51.100.0/24",
		Region:         "Osaka",
		UserAgent:      "TestBrowser/1.0",
		OccurredAt:     "2026-12-06T08:16:00Z",
	}); err != nil {
		t.Fatalf("SendLoginAlert failed: %v", err)
	}
	alertMsg, _ := mailer.Last()
	if alertMsg.Recipient != "alice@example.test" || !strings.Contains(alertMsg.HTML, "198.51.100.0/24") || !strings.Contains(alertMsg.Text, "Osaka") {
		t.Fatalf("unexpected alert mail: %+v", alertMsg)
	}
}
