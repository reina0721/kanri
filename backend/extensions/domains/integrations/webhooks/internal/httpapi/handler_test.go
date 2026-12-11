package httpapi_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/integrations/webhooks/api"
	"github.com/reina0721/kanri/backend/extensions/domains/integrations/webhooks/internal/http/outbound"
	"github.com/reina0721/kanri/backend/extensions/domains/integrations/webhooks/internal/httpapi"
	"github.com/reina0721/kanri/backend/extensions/domains/integrations/webhooks/internal/store"
	swh "github.com/standard-webhooks/standard-webhooks/libraries/go"
)

type routeMux struct {
	mux    *http.ServeMux
	routes []transport.Route
}

func newRouteMux() *routeMux {
	return &routeMux{mux: http.NewServeMux()}
}

func (m *routeMux) AddRoute(rt transport.Route) error {
	m.routes = append(m.routes, rt)
	m.mux.Handle(rt.Method+" "+rt.Path, rt.Handle)
	return nil
}

type switchableGuard struct {
	mu        sync.Mutex
	principal access.Principal
}

func (g *switchableGuard) set(p access.Principal) {
	g.mu.Lock()
	g.principal = p
	g.mu.Unlock()
}

func (g *switchableGuard) current() access.Principal {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.principal
}

func (g *switchableGuard) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		next(w, r, g.current())
	}
}

func (g *switchableGuard) RequireActiveSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		next(w, r, g.current())
	}
}

type permTable struct {
	mu     sync.Mutex
	grants map[string]map[string]bool // accountID -> permission -> allowed
}

func newPermTable() *permTable {
	return &permTable{grants: map[string]map[string]bool{}}
}

func (p *permTable) grant(accountID string, perms ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.grants[accountID] == nil {
		p.grants[accountID] = map[string]bool{}
	}
	for _, perm := range perms {
		p.grants[accountID][perm] = true
	}
}

func (p *permTable) AllowedPermission(_ context.Context, principal access.Principal, perm string) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.grants[principal.AccountID][perm], nil
}

type stubResponder struct{}

func (stubResponder) OK(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	var m *transport.Meta
	if len(meta) > 0 {
		m = meta[0]
	}
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data, Meta: m})
}

func (stubResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}

func (stubResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func (stubResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{
		Error: transport.ErrorBody{Code: spec.Code, Message: spec.Message},
	})
}

func (stubResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{
			Error: transport.ErrorBody{Code: "validation.invalid_json", Message: "invalid json"},
		})
		return false
	}
	return true
}

type auditRecorder struct {
	mu     sync.Mutex
	events []audit.Event
}

func (a *auditRecorder) Record(_ context.Context, evt audit.Event) error {
	a.mu.Lock()
	a.events = append(a.events, evt)
	a.mu.Unlock()
	return nil
}

type spaceACLStub struct {
	allowedSpaces map[string]bool
}

func (a spaceACLStub) Evaluate(_ context.Context, in store.ACLEvaluateInput) (store.ACLDecision, error) {
	if a.allowedSpaces[in.SpaceID] {
		return store.ACLDecision{Capabilities: []string{"manage_acl"}}, nil
	}
	return store.ACLDecision{}, nil
}

type capturedOutbound struct {
	headers http.Header
	body    []byte
}

type outboundStub struct {
	mu       sync.Mutex
	status   int
	respBody string
	captured []capturedOutbound
}

func (o *outboundStub) DoWithPolicy(req *http.Request, _ []string, _ bool) (*http.Response, error) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	o.mu.Lock()
	status := o.status
	if status == 0 {
		status = http.StatusOK
	}
	respBody := o.respBody
	o.captured = append(o.captured, capturedOutbound{
		headers: req.Header.Clone(),
		body:    body,
	})
	o.mu.Unlock()
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(respBody)),
	}, nil
}

func (o *outboundStub) last() capturedOutbound {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.captured[len(o.captured)-1]
}

type testHarness struct {
	ds       datastore.Store
	store    *store.Store
	mux      *routeMux
	guard    *switchableGuard
	perms    *permTable
	audit    *auditRecorder
	outbound *outboundStub
}

func newTestHarness(t *testing.T) *testHarness {
	t.Helper()
	mem := memstore.New("webhooks-http-test")
	router := memstore.NewRouter(mem, nil)
	out := &outboundStub{status: http.StatusOK, respBody: `{"ok":true}`}
	st := store.New(store.Deps{
		Handle: router.For(store.OwnerID),
		Sender: outbound.Sender{Client: out},
		ACL:    spaceACLStub{allowedSpaces: map[string]bool{"space-alpha": true, "space-beta": true}},
	})
	guard := &switchableGuard{
		principal: access.Principal{AccountID: "acct-admin", AuthMethod: access.AuthBearer},
	}
	perms := newPermTable()
	perms.grant("acct-admin", "admin.webhooks.read", "admin.webhooks.write")
	perms.grant("acct-reader", "admin.webhooks.read")
	perms.grant("acct-pat", "admin.webhooks.read", "admin.webhooks.write")
	aud := &auditRecorder{}
	rm := newRouteMux()
	if err := (httpapi.Handlers{
		Store:     st,
		PermCheck: perms,
		Guard:     guard,
		Responder: stubResponder{},
		Audit:     aud,
	}).Register(rm); err != nil {
		t.Fatalf("register routes: %v", err)
	}
	return &testHarness{
		ds:       mem,
		store:    st,
		mux:      rm,
		guard:    guard,
		perms:    perms,
		audit:    aud,
		outbound: out,
	}
}

func (h *testHarness) do(t *testing.T, method, target string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
		body = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, target, body)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.mux.mux.ServeHTTP(rec, req)
	return rec
}

func decodeEnvelope[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var env struct {
		Data T `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode success envelope (status=%d body=%s): %v", rec.Code, rec.Body.String(), err)
	}
	return env.Data
}

func decodeErrCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var env transport.ErrorEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope (status=%d body=%s): %v", rec.Code, rec.Body.String(), err)
	}
	return env.Error.Code
}

type subResp struct {
	WebhookID    string   `json:"webhookId"`
	Scope        string   `json:"scope"`
	SpaceID      string   `json:"spaceId"`
	Name         string   `json:"name"`
	URL          string   `json:"url"`
	Secret       string   `json:"secret"`
	SecretPrefix string   `json:"secretPrefix"`
	Events       []string `json:"events"`
	Enabled      bool     `json:"enabled"`
}

type deliveryResp struct {
	DeliveryID   string  `json:"deliveryId"`
	WebhookID    string  `json:"webhookId"`
	EventID      string  `json:"eventId"`
	EventType    string  `json:"eventType"`
	PayloadJSON  string  `json:"payloadJson"`
	Status       string  `json:"status"`
	Attempts     int     `json:"attempts"`
	StatusCode   int     `json:"statusCode"`
	ResponseSnip string  `json:"responseSnip"`
	ErrorMessage string  `json:"errorMessage"`
	CreatedAt    string  `json:"createdAt"`
	CompletedAt  *string `json:"completedAt"`
}

func verifySignature(t *testing.T, secret string, cap capturedOutbound) error {
	t.Helper()
	verifier, err := swh.NewWebhook(secret)
	if err != nil {
		return err
	}
	if err := verifier.Verify(cap.body, cap.headers); err != nil {
		return err
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(cap.body)
	want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if got := cap.headers.Get("X-Kanri-Signature-256"); got != want {
		return &sigMismatchErr{want: want, got: got}
	}
	return nil
}

type sigMismatchErr struct{ want, got string }

func (e *sigMismatchErr) Error() string { return "signature mismatch: " + e.got + " != " + e.want }

func TestRegisterAdminRoutePermissions(t *testing.T) {
	h := newTestHarness(t)
	if len(h.mux.routes) != 16 {
		t.Fatalf("expected 16 registered routes, got %d", len(h.mux.routes))
	}
	wantAdminPerms := map[string]string{
		"GET /api/v1/admin/webhooks":                                                 "admin.webhooks.read",
		"POST /api/v1/admin/webhooks":                                                "admin.webhooks.write",
		"PATCH /api/v1/admin/webhooks/{webhookId}":                                   "admin.webhooks.write",
		"DELETE /api/v1/admin/webhooks/{webhookId}":                                  "admin.webhooks.write",
		"POST /api/v1/admin/webhooks/{webhookId}/rotate-secret":                      "admin.webhooks.write",
		"GET /api/v1/admin/webhooks/{webhookId}/deliveries":                          "admin.webhooks.read",
		"POST /api/v1/admin/webhooks/{webhookId}/deliveries/{deliveryId}/redeliver":  "admin.webhooks.write",
		"POST /api/v1/admin/webhooks/{webhookId}/test":                               "admin.webhooks.write",
	}
	seenAdmin := map[string]bool{}
	for _, rt := range h.mux.routes {
		if strings.HasPrefix(rt.Path, "/api/v1/admin/") {
			want, ok := wantAdminPerms[rt.ID]
			if !ok {
				t.Fatalf("unexpected admin route %q", rt.ID)
			}
			if rt.Permission != want {
				t.Fatalf("route %q permission = %q, want %q", rt.ID, rt.Permission, want)
			}
			seenAdmin[rt.ID] = true
		} else if rt.Permission != "" {
			t.Fatalf("space route %q must not declare static admin permission, got %q", rt.ID, rt.Permission)
		}
	}
	if len(seenAdmin) != len(wantAdminPerms) {
		t.Fatalf("expected %d admin routes, saw %d", len(wantAdminPerms), len(seenAdmin))
	}
}

func TestAdminRotateSecretUpdatesSigningKeyAndRejectsUnauthorized(t *testing.T) {
	h := newTestHarness(t)

	// Create a global webhook and verify initial signing secret.
	rec := h.do(t, http.MethodPost, "/api/v1/admin/webhooks", map[string]any{
		"name":   "Global Ops Hook",
		"url":    "https://ops.example/hook",
		"events": []string{"*"},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create global webhook status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected Cache-Control: no-store on create response")
	}
	created := decodeEnvelope[subResp](t, rec)
	if created.WebhookID == "" || created.Secret == "" || created.Scope != api.ScopeGlobal {
		t.Fatalf("unexpected created subscription: %+v", created)
	}
	secret1 := created.Secret

	// Send connectivity test before rotation and confirm signature uses secret1.
	testBefore := h.do(t, http.MethodPost, "/api/v1/admin/webhooks/"+created.WebhookID+"/test", nil)
	if testBefore.Code != http.StatusOK {
		t.Fatalf("test before rotation status=%d body=%s", testBefore.Code, testBefore.Body.String())
	}
	if err := verifySignature(t, secret1, h.outbound.last()); err != nil {
		t.Fatalf("initial delivery signature failed with secret1: %v", err)
	}

	// Reject unauthorized callers: read-only admin, no-permission user, and PAT caller.
	for _, tc := range []struct {
		name      string
		principal access.Principal
	}{
		{"read-only admin", access.Principal{AccountID: "acct-reader", AuthMethod: access.AuthBearer}},
		{"no permissions", access.Principal{AccountID: "acct-user", AuthMethod: access.AuthBearer}},
		{"PAT auth rejected on admin endpoint", access.Principal{AccountID: "acct-pat", AuthMethod: access.AuthPAT}},
	} {
		h.guard.set(tc.principal)
		denied := h.do(t, http.MethodPost, "/api/v1/admin/webhooks/"+created.WebhookID+"/rotate-secret", nil)
		if denied.Code != http.StatusForbidden {
			t.Fatalf("%s: expected 403, got %d body=%s", tc.name, denied.Code, denied.Body.String())
		}
		if code := decodeErrCode(t, denied); code != "webhooks.forbidden" {
			t.Fatalf("%s: expected webhooks.forbidden, got %q", tc.name, code)
		}
	}

	// Authorized admin rotates secret.
	h.guard.set(access.Principal{AccountID: "acct-admin", AuthMethod: access.AuthBearer})
	rotRec := h.do(t, http.MethodPost, "/api/v1/admin/webhooks/"+created.WebhookID+"/rotate-secret", nil)
	if rotRec.Code != http.StatusOK {
		t.Fatalf("rotate admin secret status=%d body=%s", rotRec.Code, rotRec.Body.String())
	}
	if rotRec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected Cache-Control: no-store on rotate-secret response")
	}
	rotated := decodeEnvelope[subResp](t, rotRec)
	if rotated.WebhookID != created.WebhookID || rotated.Scope != api.ScopeGlobal {
		t.Fatalf("unexpected rotated webhook identity: %+v", rotated)
	}
	if rotated.Secret == "" || rotated.Secret == secret1 || !strings.HasPrefix(rotated.Secret, "whsec_") {
		t.Fatalf("expected fresh whsec_ signing secret, got %q (old %q)", rotated.Secret, secret1)
	}
	if rotated.SecretPrefix == "" || !strings.HasPrefix(rotated.Secret, strings.TrimSuffix(rotated.SecretPrefix, "...")) {
		t.Fatalf("secretPrefix %q does not match rotated secret", rotated.SecretPrefix)
	}
	secret2 := rotated.Secret

	// Audit event recorded for rotation.
	foundRotateAudit := false
	for _, evt := range h.audit.events {
		if evt.Action.String() == "webhooks.rotate_secret" && evt.Outcome == audit.Succeeded {
			foundRotateAudit = true
		}
	}
	if !foundRotateAudit {
		t.Fatalf("expected webhooks.rotate_secret audit event, got %+v", h.audit.events)
	}

	// Secret must only be returned once; listing must omit secret while exposing new prefix.
	listRec := h.do(t, http.MethodGet, "/api/v1/admin/webhooks", nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list admin webhooks status=%d body=%s", listRec.Code, listRec.Body.String())
	}
	listed := decodeEnvelope[struct {
		Webhooks []subResp `json:"webhooks"`
	}](t, listRec)
	if len(listed.Webhooks) != 1 || listed.Webhooks[0].Secret != "" || listed.Webhooks[0].SecretPrefix != rotated.SecretPrefix {
		t.Fatalf("list after rotation leaked secret or stale prefix: %+v", listed.Webhooks)
	}

	// Next outbound delivery must be signed with secret2 and fail verification with secret1.
	testAfter := h.do(t, http.MethodPost, "/api/v1/admin/webhooks/"+created.WebhookID+"/test", nil)
	if testAfter.Code != http.StatusOK {
		t.Fatalf("test after rotation status=%d body=%s", testAfter.Code, testAfter.Body.String())
	}
	lastCap := h.outbound.last()
	if err := verifySignature(t, secret2, lastCap); err != nil {
		t.Fatalf("post-rotation delivery signature failed with secret2: %v", err)
	}
	if err := verifySignature(t, secret1, lastCap); err == nil {
		t.Fatal("post-rotation delivery unexpectedly verified with old secret1")
	}

	// Missing global webhook returns 404.
	missingRec := h.do(t, http.MethodPost, "/api/v1/admin/webhooks/wh_missing/rotate-secret", nil)
	if missingRec.Code != http.StatusNotFound || decodeErrCode(t, missingRec) != "webhooks.not_found" {
		t.Fatalf("expected 404 webhooks.not_found, got %d %s", missingRec.Code, missingRec.Body.String())
	}

	// Space webhook cannot be rotated through the global admin route, and space rotate-secret returns identical DTO keys.
	spaceCreate := h.do(t, http.MethodPost, "/api/v1/spaces/space-alpha/webhooks", map[string]any{
		"name": "Space Hook",
		"url":  "https://space.example/hook",
	})
	if spaceCreate.Code != http.StatusCreated {
		t.Fatalf("create space webhook status=%d body=%s", spaceCreate.Code, spaceCreate.Body.String())
	}
	spaceSub := decodeEnvelope[subResp](t, spaceCreate)
	crossScope := h.do(t, http.MethodPost, "/api/v1/admin/webhooks/"+spaceSub.WebhookID+"/rotate-secret", nil)
	if crossScope.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when rotating space webhook via global admin route, got %d", crossScope.Code)
	}
	spaceRot := h.do(t, http.MethodPost, "/api/v1/spaces/space-alpha/webhooks/"+spaceSub.WebhookID+"/rotate-secret", nil)
	if spaceRot.Code != http.StatusOK {
		t.Fatalf("rotate space webhook status=%d body=%s", spaceRot.Code, spaceRot.Body.String())
	}
	adminKeys := decodeDataKeys(t, rotRec)
	spaceKeys := decodeDataKeys(t, spaceRot)
	// Global webhook omits empty spaceId (omitempty); every other response key must match space-level rotate-secret.
	var spaceKeysWithoutSpaceID []string
	for _, k := range spaceKeys {
		if k != "spaceId" {
			spaceKeysWithoutSpaceID = append(spaceKeysWithoutSpaceID, k)
		}
	}
	if !slices.Equal(adminKeys, spaceKeysWithoutSpaceID) {
		t.Fatalf("rotate-secret response shape mismatch: admin=%v space=%v", adminKeys, spaceKeysWithoutSpaceID)
	}
}

func decodeDataKeys(t *testing.T, rec *httptest.ResponseRecorder) []string {
	t.Helper()
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal response keys: %v", err)
	}
	keys := make([]string, 0, len(env.Data))
	for k := range env.Data {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func TestAdminRedeliverReplaysDeliveryAndRejectsUnauthorized(t *testing.T) {
	h := newTestHarness(t)

	// Create global webhook while remote returns 503.
	h.outbound.status = http.StatusServiceUnavailable
	h.outbound.respBody = "upstream unavailable"
	createRec := h.do(t, http.MethodPost, "/api/v1/admin/webhooks", map[string]any{
		"name": "Global Replay Hook",
		"url":  "https://replay.example/hook",
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create global webhook status=%d body=%s", createRec.Code, createRec.Body.String())
	}
	sub := decodeEnvelope[subResp](t, createRec)

	// Trigger failed delivery.
	testRec := h.do(t, http.MethodPost, "/api/v1/admin/webhooks/"+sub.WebhookID+"/test", nil)
	if testRec.Code != http.StatusOK {
		t.Fatalf("test delivery status=%d body=%s", testRec.Code, testRec.Body.String())
	}
	first := decodeEnvelope[deliveryResp](t, testRec)
	if first.Status != api.StatusFailed || first.StatusCode != http.StatusServiceUnavailable || first.PayloadJSON == "" {
		t.Fatalf("unexpected initial failed delivery: %+v", first)
	}

	// Reject unauthorized callers on redeliver.
	for _, principal := range []access.Principal{
		{AccountID: "acct-reader", AuthMethod: access.AuthBearer},
		{AccountID: "acct-user", AuthMethod: access.AuthBearer},
		{AccountID: "acct-pat", AuthMethod: access.AuthPAT},
	} {
		h.guard.set(principal)
		denied := h.do(t, http.MethodPost, "/api/v1/admin/webhooks/"+sub.WebhookID+"/deliveries/"+first.DeliveryID+"/redeliver", nil)
		if denied.Code != http.StatusForbidden || decodeErrCode(t, denied) != "webhooks.forbidden" {
			t.Fatalf("expected 403 webhooks.forbidden for %+v, got %d %s", principal, denied.Code, denied.Body.String())
		}
	}

	// Remote recovers; admin triggers redeliver.
	h.guard.set(access.Principal{AccountID: "acct-admin", AuthMethod: access.AuthBearer})
	h.outbound.status = http.StatusAccepted
	h.outbound.respBody = `{"accepted":true}`
	redelRec := h.do(t, http.MethodPost, "/api/v1/admin/webhooks/"+sub.WebhookID+"/deliveries/"+first.DeliveryID+"/redeliver", nil)
	if redelRec.Code != http.StatusOK {
		t.Fatalf("admin redeliver status=%d body=%s", redelRec.Code, redelRec.Body.String())
	}
	replayed := decodeEnvelope[deliveryResp](t, redelRec)
	if replayed.DeliveryID == "" || replayed.DeliveryID == first.DeliveryID {
		t.Fatalf("expected fresh deliveryId, got %q (orig %q)", replayed.DeliveryID, first.DeliveryID)
	}
	if replayed.EventID != first.EventID || replayed.EventType != first.EventType || replayed.PayloadJSON != first.PayloadJSON {
		t.Fatalf("replayed delivery metadata/payload mismatch: got %+v want eventId=%q payload=%q", replayed, first.EventID, first.PayloadJSON)
	}
	if replayed.Status != api.StatusSucceeded || replayed.StatusCode != http.StatusAccepted || replayed.Attempts != 1 || replayed.ErrorMessage != "" {
		t.Fatalf("unexpected replayed delivery status: %+v", replayed)
	}
	if err := verifySignature(t, sub.Secret, h.outbound.last()); err != nil {
		t.Fatalf("redelivered request signature invalid: %v", err)
	}
	if string(h.outbound.last().body) != first.PayloadJSON {
		t.Fatalf("redelivered body %q != original payload %q", string(h.outbound.last().body), first.PayloadJSON)
	}

	// Deliveries log now contains both the original failed attempt and the new succeeded replay.
	logRec := h.do(t, http.MethodGet, "/api/v1/admin/webhooks/"+sub.WebhookID+"/deliveries", nil)
	if logRec.Code != http.StatusOK {
		t.Fatalf("list deliveries status=%d body=%s", logRec.Code, logRec.Body.String())
	}
	logData := decodeEnvelope[struct {
		Deliveries []deliveryResp `json:"deliveries"`
		Total      int64          `json:"total"`
	}](t, logRec)
	if logData.Total != 2 || len(logData.Deliveries) != 2 {
		t.Fatalf("expected 2 deliveries after redeliver, got total=%d len=%d", logData.Total, len(logData.Deliveries))
	}

	// Nonexistent delivery returns 404.
	notFound := h.do(t, http.MethodPost, "/api/v1/admin/webhooks/"+sub.WebhookID+"/deliveries/del_missing/redeliver", nil)
	if notFound.Code != http.StatusNotFound || decodeErrCode(t, notFound) != "webhooks.not_found" {
		t.Fatalf("expected 404 webhooks.not_found, got %d %s", notFound.Code, notFound.Body.String())
	}
}

func TestAdminListScopeAndSpaceIdFiltering(t *testing.T) {
	h := newTestHarness(t)

	// Seed 1 global webhook, 2 space-alpha webhooks, 1 space-beta webhook.
	gRec := h.do(t, http.MethodPost, "/api/v1/admin/webhooks", map[string]any{"name": "Global-1", "url": "https://g.example/1"})
	if gRec.Code != http.StatusCreated {
		t.Fatalf("seed global: %d %s", gRec.Code, gRec.Body.String())
	}
	a1Rec := h.do(t, http.MethodPost, "/api/v1/spaces/space-alpha/webhooks", map[string]any{"name": "Alpha-1", "url": "https://a.example/1"})
	a2Rec := h.do(t, http.MethodPost, "/api/v1/spaces/space-alpha/webhooks", map[string]any{"name": "Alpha-2", "url": "https://a.example/2"})
	b1Rec := h.do(t, http.MethodPost, "/api/v1/spaces/space-beta/webhooks", map[string]any{"name": "Beta-1", "url": "https://b.example/1"})
	for _, r := range []*httptest.ResponseRecorder{a1Rec, a2Rec, b1Rec} {
		if r.Code != http.StatusCreated {
			t.Fatalf("seed space webhook: %d %s", r.Code, r.Body.String())
		}
	}

	// Reader admin (admin.webhooks.read only) is allowed to list.
	h.guard.set(access.Principal{AccountID: "acct-reader", AuthMethod: access.AuthBearer})

	listNames := func(query string) []string {
		t.Helper()
		rec := h.do(t, http.MethodGet, "/api/v1/admin/webhooks"+query, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/admin/webhooks%s -> %d %s", query, rec.Code, rec.Body.String())
		}
		res := decodeEnvelope[struct {
			Webhooks []subResp `json:"webhooks"`
		}](t, rec)
		names := make([]string, 0, len(res.Webhooks))
		for _, w := range res.Webhooks {
			names = append(names, w.Name)
		}
		slices.Sort(names)
		return names
	}

	// Default (no params) remains global-only for backward compatibility.
	if got := listNames(""); !slices.Equal(got, []string{"Global-1"}) {
		t.Fatalf("default list = %v, want [Global-1]", got)
	}
	if got := listNames("?scope=global"); !slices.Equal(got, []string{"Global-1"}) {
		t.Fatalf("scope=global = %v, want [Global-1]", got)
	}
	if got := listNames("?scope=space"); !slices.Equal(got, []string{"Alpha-1", "Alpha-2", "Beta-1"}) {
		t.Fatalf("scope=space = %v, want [Alpha-1 Alpha-2 Beta-1]", got)
	}
	if got := listNames("?scope=space&spaceId=space-alpha"); !slices.Equal(got, []string{"Alpha-1", "Alpha-2"}) {
		t.Fatalf("scope=space&spaceId=space-alpha = %v, want [Alpha-1 Alpha-2]", got)
	}
	if got := listNames("?spaceId=space-beta"); !slices.Equal(got, []string{"Beta-1"}) {
		t.Fatalf("spaceId=space-beta = %v, want [Beta-1]", got)
	}
	if got := listNames("?scope=all"); !slices.Equal(got, []string{"Alpha-1", "Alpha-2", "Beta-1", "Global-1"}) {
		t.Fatalf("scope=all = %v, want all 4 webhooks", got)
	}
	if got := listNames("?scope=all&spaceId=space-alpha"); !slices.Equal(got, []string{"Alpha-1", "Alpha-2", "Global-1"}) {
		t.Fatalf("scope=all&spaceId=space-alpha = %v, want [Alpha-1 Alpha-2 Global-1]", got)
	}

	// Invalid scope returns 422 webhooks.invalid_input.
	badScope := h.do(t, http.MethodGet, "/api/v1/admin/webhooks?scope=invalid", nil)
	if badScope.Code != http.StatusUnprocessableEntity || decodeErrCode(t, badScope) != "webhooks.invalid_input" {
		t.Fatalf("expected 422 webhooks.invalid_input, got %d %s", badScope.Code, badScope.Body.String())
	}

	// Unauthorized user without admin.webhooks.read gets 403.
	h.guard.set(access.Principal{AccountID: "acct-user", AuthMethod: access.AuthBearer})
	denied := h.do(t, http.MethodGet, "/api/v1/admin/webhooks?scope=all", nil)
	if denied.Code != http.StatusForbidden || decodeErrCode(t, denied) != "webhooks.forbidden" {
		t.Fatalf("expected 403 webhooks.forbidden, got %d %s", denied.Code, denied.Body.String())
	}
}

func TestListDeliveriesFiltersAndPayloadJSON(t *testing.T) {
	h := newTestHarness(t)
	ctx := t.Context()

	// Create one global webhook and one space webhook.
	gSub := decodeEnvelope[subResp](t, h.do(t, http.MethodPost, "/api/v1/admin/webhooks", map[string]any{
		"name": "Global Filter Hook",
		"url":  "https://filter.example/global",
	}))
	sSub := decodeEnvelope[subResp](t, h.do(t, http.MethodPost, "/api/v1/spaces/space-alpha/webhooks", map[string]any{
		"name": "Space Filter Hook",
		"url":  "https://filter.example/space",
	}))

	// Seed deliveries covering all 4 statuses (pending, succeeded, failed, dead_letter) and multiple event types.
	type rawDelivery struct {
		DeliveryID  string `ds:"deliveryId"`
		WebhookID   string `ds:"webhookId"`
		EventID     string `ds:"eventId"`
		EventType   string `ds:"eventType"`
		PayloadJSON string `ds:"payloadJson"`
		Status      string `ds:"status"`
		Attempts    int    `ds:"attempts"`
		CreatedAt   int64  `ds:"createdAt"`
	}
	seedFor := func(webhookID string) {
		rows := []rawDelivery{
			{
				DeliveryID:  "del_" + webhookID + "_1",
				WebhookID:   webhookID,
				EventID:     "evt_1",
				EventType:   "node.created",
				PayloadJSON: `{"id":"evt_1","type":"node.created","data":{"nodeId":"n1"}}`,
				Status:      api.StatusPending,
				Attempts:    0,
				CreatedAt:   1000,
			},
			{
				DeliveryID:  "del_" + webhookID + "_2",
				WebhookID:   webhookID,
				EventID:     "evt_2",
				EventType:   "node.created",
				PayloadJSON: `{"id":"evt_2","type":"node.created","data":{"nodeId":"n2"}}`,
				Status:      api.StatusSucceeded,
				Attempts:    1,
				CreatedAt:   2000,
			},
			{
				DeliveryID:  "del_" + webhookID + "_3",
				WebhookID:   webhookID,
				EventID:     "evt_3",
				EventType:   "space.updated",
				PayloadJSON: `{"id":"evt_3","type":"space.updated","data":{"spaceId":"space-alpha"}}`,
				Status:      api.StatusFailed,
				Attempts:    2,
				CreatedAt:   3000,
			},
			{
				DeliveryID:  "del_" + webhookID + "_4",
				WebhookID:   webhookID,
				EventID:     "evt_4",
				EventType:   "node.created",
				PayloadJSON: `{"id":"evt_4","type":"node.created","data":{"nodeId":"n4"}}`,
				Status:      api.StatusDeadLetter,
				Attempts:    5,
				CreatedAt:   4000,
			},
		}
		for _, row := range rows {
			if err := h.ds.Collection("webhook_deliveries").Insert(ctx, row); err != nil {
				t.Fatalf("seed delivery %s: %v", row.DeliveryID, err)
			}
		}
	}
	seedFor(gSub.WebhookID)
	seedFor(sSub.WebhookID)

	verifyEndpoint := func(label, basePath string) {
		t.Helper()
		fetch := func(query string) ([]deliveryResp, int64) {
			rec := h.do(t, http.MethodGet, basePath+query, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s GET %s%s -> %d %s", label, basePath, query, rec.Code, rec.Body.String())
			}
			out := decodeEnvelope[struct {
				Deliveries []deliveryResp `json:"deliveries"`
				Total      int64          `json:"total"`
			}](t, rec)
			return out.Deliveries, out.Total
		}

		// Unfiltered returns all 4 with payloadJson intact.
		all, total := fetch("")
		if total != 4 || len(all) != 4 {
			t.Fatalf("%s unfiltered: total=%d len=%d", label, total, len(all))
		}
		for _, d := range all {
			if d.PayloadJSON == "" || !strings.Contains(d.PayloadJSON, d.EventID) {
				t.Fatalf("%s missing or mismatched payloadJson on %+v", label, d)
			}
		}

		// Filter by each valid status including dead_letter.
		for _, tc := range []struct {
			status      string
			wantEventID string
		}{
			{api.StatusPending, "evt_1"},
			{api.StatusSucceeded, "evt_2"},
			{api.StatusFailed, "evt_3"},
			{api.StatusDeadLetter, "evt_4"},
		} {
			items, cnt := fetch("?status=" + tc.status)
			if cnt != 1 || len(items) != 1 || items[0].EventID != tc.wantEventID || items[0].Status != tc.status {
				t.Fatalf("%s status=%s: got cnt=%d items=%+v", label, tc.status, cnt, items)
			}
			if !strings.Contains(items[0].PayloadJSON, tc.wantEventID) {
				t.Fatalf("%s status=%s: payloadJson=%q missing %s", label, tc.status, items[0].PayloadJSON, tc.wantEventID)
			}
		}

		// Filter by eventType alone.
		byEvt, cnt := fetch("?eventType=node.created")
		if cnt != 3 || len(byEvt) != 3 {
			t.Fatalf("%s eventType=node.created: got cnt=%d len=%d", label, cnt, len(byEvt))
		}

		// Combined status + eventType filter.
		combined, cnt := fetch("?status=dead_letter&eventType=node.created")
		if cnt != 1 || len(combined) != 1 || combined[0].EventID != "evt_4" {
			t.Fatalf("%s combined filter: got cnt=%d items=%+v", label, cnt, combined)
		}
		if combined[0].PayloadJSON != `{"id":"evt_4","type":"node.created","data":{"nodeId":"n4"}}` {
			t.Fatalf("%s combined payloadJson = %q", label, combined[0].PayloadJSON)
		}

		// Non-matching intersection returns empty slice with total=0.
		empty, cnt := fetch("?status=failed&eventType=node.created")
		if cnt != 0 || len(empty) != 0 {
			t.Fatalf("%s empty intersection: got cnt=%d len=%d", label, cnt, len(empty))
		}

		// Invalid status returns 422 webhooks.invalid_input.
		bad := h.do(t, http.MethodGet, basePath+"?status=invalid_status", nil)
		if bad.Code != http.StatusUnprocessableEntity || decodeErrCode(t, bad) != "webhooks.invalid_input" {
			t.Fatalf("%s invalid status: got %d %s", label, bad.Code, bad.Body.String())
		}
	}

	h.guard.set(access.Principal{AccountID: "acct-reader", AuthMethod: access.AuthBearer})
	verifyEndpoint("admin", "/api/v1/admin/webhooks/"+gSub.WebhookID+"/deliveries")
	verifyEndpoint("space", "/api/v1/spaces/space-alpha/webhooks/"+sSub.WebhookID+"/deliveries")
}
