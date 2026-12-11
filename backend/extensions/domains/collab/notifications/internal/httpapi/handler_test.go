package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/push"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/internal/store"
)

type fakeGuard struct {
	principal access.Principal
}

func (g *fakeGuard) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.principal) }
}

func (g *fakeGuard) RequireActiveSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.principal) }
}

func (g *fakeGuard) RequirePermission(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.principal) }
}

type fakeResponder struct{}

func (fakeResponder) OK(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}

func (fakeResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}

func (fakeResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func (fakeResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{
		Error: transport.ErrorBody{Code: spec.Code, Message: spec.Message},
	})
}

func (fakeResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

// fakeNamespaceRecord mirrors domains/site/runtimeconfig/api.NamespaceRecord's named return type.
type fakeNamespaceRecord struct {
	Namespace string
	Version   int64
	Values    map[string]any
}

type fakeConfigStore struct {
	mu      sync.Mutex
	docs    map[string]map[string]any
	version int64
	lastBy  string
	lastMsg string
}

func newFakeConfigStore() *fakeConfigStore {
	return &fakeConfigStore{docs: map[string]map[string]any{}}
}

func (f *fakeConfigStore) GetRaw(_ context.Context, namespace string) ([]byte, int64, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	vals, ok := f.docs[namespace]
	if !ok {
		return nil, 0, false, nil
	}
	raw, err := json.Marshal(vals)
	return raw, f.version, true, err
}

// PutNamespace matches domains/site/runtimeconfig/internal/store.*Service's exact method signature.
func (f *fakeConfigStore) PutNamespace(_ context.Context, namespace string, values map[string]any, actorAccountID, changeNote string) (fakeNamespaceRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.version++
	cp := make(map[string]any, len(values))
	for k, v := range values {
		cp[k] = v
	}
	f.docs[namespace] = cp
	f.lastBy = actorAccountID
	f.lastMsg = changeNote
	return fakeNamespaceRecord{Namespace: namespace, Version: f.version, Values: cp}, nil
}

type fakePushTransport struct {
	mu      sync.Mutex
	sent    []push.Message
	imSent  []push.IMTarget
	imCards []push.IMMessage
}

func (p *fakePushTransport) Send(_ context.Context, msg push.Message) (push.DeliveryResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sent = append(p.sent, msg)
	return push.DeliveryResult{Delivered: true, StatusCode: 201, ChannelUsed: msg.Subscription.Channel, LatencyMs: 10}, nil
}

func (p *fakePushTransport) SendIM(_ context.Context, target push.IMTarget, msg push.IMMessage) (push.DeliveryResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.imSent = append(p.imSent, target)
	p.imCards = append(p.imCards, msg)
	return push.DeliveryResult{Delivered: true, StatusCode: 200, ChannelUsed: "im:" + target.Provider, LatencyMs: 14}, nil
}

type fakeClock struct{ now time.Time }

func (c fakeClock) Now() time.Time { return c.now }

type routeRecorder struct {
	mux    *http.ServeMux
	routes []transport.Route
}

func (rr *routeRecorder) AddRoute(rt transport.Route) error {
	rr.routes = append(rr.routes, rt)
	rr.mux.Handle(rt.Method+" "+rt.Path, rt.Handle)
	return nil
}

func TestRouteParityWithManifestAndOpenAPI(t *testing.T) {
	router := memstore.NewRouter(memstore.New("notif-http-parity"), nil)
	st := store.New(store.Deps{Handle: router.For(store.OwnerID)})
	rec := &routeRecorder{mux: http.NewServeMux()}
	h := Handlers{
		Store:     st,
		Guard:     &fakeGuard{},
		Responder: fakeResponder{},
	}
	if err := h.Register(rec); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if len(rec.routes) != 18 {
		t.Fatalf("expected 18 registered routes, got %d", len(rec.routes))
	}

	// Check every admin route carries an explicit static Permission.
	for _, rt := range rec.routes {
		if strings.HasPrefix(rt.Path, "/api/v1/admin/") && rt.Permission == "" {
			t.Fatalf("admin route %s missing static Permission", rt.ID)
		}
	}

	// Verify 1:1 parity against extension.json route IDs and openapi.yaml paths.
	manifestRaw, err := os.ReadFile(filepath.Join("..", "..", "extension.json"))
	if err != nil {
		t.Fatalf("read extension.json: %v", err)
	}
	var manifest struct {
		Units []struct {
			ID          string `json:"id"`
			Contributes []struct {
				Slot string   `json:"slot"`
				IDs  []string `json:"ids"`
			} `json:"contributes"`
		} `json:"units"`
	}
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		t.Fatal(err)
	}
	manifestRoutes := map[string]bool{}
	for _, u := range manifest.Units {
		for _, c := range u.Contributes {
			if c.Slot == "transport.http.routes" {
				for _, id := range c.IDs {
					manifestRoutes[id] = true
				}
			}
		}
	}
	if len(manifestRoutes) != len(rec.routes) {
		t.Fatalf("manifest has %d routes, handler registered %d", len(manifestRoutes), len(rec.routes))
	}
	openapiRaw, err := os.ReadFile(filepath.Join("..", "..", "openapi.yaml"))
	if err != nil {
		t.Fatalf("read openapi.yaml: %v", err)
	}
	openapiText := string(openapiRaw)
	for _, rt := range rec.routes {
		if !manifestRoutes[rt.ID] {
			t.Fatalf("route %q missing from extension.json", rt.ID)
		}
		if !strings.Contains(openapiText, "  "+rt.Path+":") {
			t.Fatalf("path %q missing from openapi.yaml", rt.Path)
		}
	}
}

func TestPreferencesVAPIDPushTestAndIMChannelEndpoints(t *testing.T) {
	router := memstore.NewRouter(memstore.New("notif-http-e2e"), nil)
	cfgStore := newFakeConfigStore()
	cfgStore.docs["push.delivery"] = map[string]any{
		"fcmProjectId":          "proj-123",
		"fcmServiceAccountJson": `{"type":"service_account"}`,
		"apnsKeyId":             "KEY1",
		"apnsTeamId":            "TEAM1",
		"apnsBundleId":          "app.kanri",
		"apnsAuthKeyP8":         "-----BEGIN PRIVATE KEY-----",
		"apnsProduction":        true,
		"mobileGatewayUrl":      "https://gateway.kanri.example/push",
	}
	cfgStore.docs["site.branding"] = map[string]any{
		"siteName":      "Kanri",
		"publicBaseUrl": "https://docs.kanri.example",
	}

	k1, err := secrets.ParseKeyEntry("k1:http-test-master-key", "k1")
	if err != nil {
		t.Fatal(err)
	}
	pushMock := &fakePushTransport{}
	st := store.New(store.Deps{
		Handle:     router.For(store.OwnerID),
		Push:       pushMock,
		RuntimeCfg: cfgStore,
		Cipher:     secrets.NewKeyringCipher(&k1, nil, "test", nil),
		Clock:      fakeClock{now: time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)},
	})

	rec := &routeRecorder{mux: http.NewServeMux()}
	guard := &fakeGuard{principal: access.Principal{AccountID: "admin-1"}}
	h := Handlers{
		Store:       st,
		Guard:       guard,
		Responder:   fakeResponder{},
		RuntimeCfg:  cfgStore,
		ConfigStore: cfgStore,
		Clock:       fakeClock{now: time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)},
	}
	if err := h.Register(rec); err != nil {
		t.Fatal(err)
	}

	doReq := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		w := httptest.NewRecorder()
		rec.mux.ServeHTTP(w, req)
		return w
	}

	// 1. Update & get preferences with quiet hours + digest mode.
	qOn := true
	qStart := "22:30"
	qEnd := "07:30"
	qTZ := "Asia/Tokyo"
	dMode := "daily"
	dHour := 8
	w := doReq(http.MethodPut, "/api/v1/me/notification-preferences", map[string]any{
		"inAppEnabled":       true,
		"emailEnabled":       true,
		"pushEnabled":        true,
		"quietHoursEnabled":  qOn,
		"quietHoursStart":    qStart,
		"quietHoursEnd":      qEnd,
		"quietHoursTimezone": qTZ,
		"digestMode":         dMode,
		"digestHour":         dHour,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("PUT preferences status = %d body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"quietHoursTimezone":"Asia/Tokyo"`) || !strings.Contains(w.Body.String(), `"digestHour":8`) {
		t.Fatalf("unexpected preferences response: %s", w.Body.String())
	}

	// Invalid quietHoursStart returns 422.
	w = doReq(http.MethodPut, "/api/v1/me/notification-preferences", map[string]any{
		"inAppEnabled":    true,
		"emailEnabled":    true,
		"pushEnabled":     true,
		"quietHoursStart": "25:99",
	})
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid quietHoursStart, got %d", w.Code)
	}

	// 2. Generate VAPID keypair with apply=true -> preserves existing FCM/APNs fields and sets Cache-Control: no-store.
	w = doReq(http.MethodPost, "/api/v1/admin/notifications/vapid/generate", map[string]any{
		"apply":   true,
		"subject": "mailto:ops@kanri.example",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("POST vapid/generate status = %d body=%s", w.Code, w.Body.String())
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}
	var vapidEnv struct {
		Data struct {
			VAPIDPublicKey  string `json:"vapidPublicKey"`
			VAPIDPrivateKey string `json:"vapidPrivateKey"`
			Applied         bool   `json:"applied"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &vapidEnv); err != nil {
		t.Fatal(err)
	}
	if !vapidEnv.Data.Applied || vapidEnv.Data.VAPIDPublicKey == "" || vapidEnv.Data.VAPIDPrivateKey == "" {
		t.Fatalf("unexpected VAPID generate payload: %+v", vapidEnv.Data)
	}
	if cfgStore.docs["push.delivery"]["fcmProjectId"] != "proj-123" {
		t.Fatalf("existing fcmProjectId was clobbered during VAPID apply: %+v", cfgStore.docs["push.delivery"])
	}
	if cfgStore.docs["push.delivery"]["vapidPublicKey"] != vapidEnv.Data.VAPIDPublicKey {
		t.Fatalf("VAPID public key not persisted to runtimecfg.store")
	}

	// 3. Register a push device and test via both /me/push-devices/{id}/test and /admin/notifications/push/test.
	w = doReq(http.MethodPost, "/api/v1/me/push-devices", map[string]any{
		"channel":  "fcm",
		"platform": "android",
		"label":    "Pixel",
		"endpoint": "fcm-token-1",
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("register device status = %d body=%s", w.Code, w.Body.String())
	}
	var devEnv struct {
		Data struct {
			DeviceID string `json:"deviceId"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &devEnv)

	w = doReq(http.MethodPost, "/api/v1/me/push-devices/"+devEnv.Data.DeviceID+"/test", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"delivered":true`) {
		t.Fatalf("test my push device failed: status=%d body=%s", w.Code, w.Body.String())
	}

	w = doReq(http.MethodPost, "/api/v1/admin/notifications/push/test", map[string]any{
		"subscription": map[string]any{
			"channel":  "webpush",
			"endpoint": "https://push.example/inline",
			"p256dh":   "k1",
			"authSecret": "a1",
		},
	})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"delivered":1`) {
		t.Fatalf("admin inline push test failed: status=%d body=%s", w.Code, w.Body.String())
	}

	// 4. IM Channels CRUD + Test.
	w = doReq(http.MethodPost, "/api/v1/admin/notifications/im-channels", map[string]any{
		"name":       "Ops DingTalk",
		"provider":   "dingtalk",
		"webhookUrl": "https://oapi.dingtalk.com/robot/send?access_token=abc",
		"secret":     "SEC123",
		"spaceId":    "sp-1",
		"events":     []string{"approval.*", "comment.mention"},
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("create IM channel failed: status=%d body=%s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "SEC123") || !strings.Contains(w.Body.String(), `"hasSecret":true`) {
		t.Fatalf("IM channel response must hide raw secret and show hasSecret:true: %s", w.Body.String())
	}
	var imEnv struct {
		Data struct {
			ChannelID string `json:"channelId"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &imEnv)
	chID := imEnv.Data.ChannelID

	// List IM channels.
	w = doReq(http.MethodGet, "/api/v1/admin/notifications/im-channels?spaceId=sp-1", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), chID) {
		t.Fatalf("list IM channels failed: status=%d body=%s", w.Code, w.Body.String())
	}

	// Patch IM channel (omit secret -> preserves hasSecret=true).
	w = doReq(http.MethodPatch, "/api/v1/admin/notifications/im-channels/"+chID, map[string]any{
		"name": "Ops DingTalk Renamed",
	})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"hasSecret":true`) || !strings.Contains(w.Body.String(), `"Ops DingTalk Renamed"`) {
		t.Fatalf("patch IM channel failed: status=%d body=%s", w.Code, w.Body.String())
	}

	// Test IM channel.
	w = doReq(http.MethodPost, "/api/v1/admin/notifications/im-channels/"+chID+"/test", map[string]any{
		"title": "Test Card",
	})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"delivered":true`) {
		t.Fatalf("test IM channel failed: status=%d body=%s", w.Code, w.Body.String())
	}

	// 5. Admin Status endpoint reports all flags & counts cleanly.
	w = doReq(http.MethodGet, "/api/v1/admin/notifications/status", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET status failed: %d body=%s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	for _, want := range []string{
		`"vapidConfigured":true`,
		`"fcmConfigured":true`,
		`"apnsConfigured":true`,
		`"apnsProduction":true`,
		`"mobileGatewayConfigured":true`,
		`"imEnabled":true`,
		`"imChannelCount":1`,
		`"imEnabledChannelCount":1`,
		`"activePushDeviceCount":1`,
		`"digestIntervalMinutes":60`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("status response missing %s: %s", want, body)
		}
	}

	// Delete IM channel.
	w = doReq(http.MethodDelete, "/api/v1/admin/notifications/im-channels/"+chID, nil)
	if w.Code != http.StatusNoContent {
		t.Fatalf("delete IM channel status = %d", w.Code)
	}
}
