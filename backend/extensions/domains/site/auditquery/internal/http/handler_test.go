package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/auditquery/internal/locales"
)

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

type routeTable struct {
	routes map[string]transport.Route
}

func (r *routeTable) AddRoute(rt transport.Route) error {
	if r.routes == nil {
		r.routes = map[string]transport.Route{}
	}
	r.routes[rt.ID] = rt
	return nil
}

type bearerGuard struct {
	requiredPerms map[string]int
	principal     access.Principal
	resp          transport.Responder
}

func (g *bearerGuard) RequireBearerOnly(perm string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	if g.requiredPerms == nil {
		g.requiredPerms = map[string]int{}
	}
	g.requiredPerms[perm]++
	return func(w http.ResponseWriter, r *http.Request) {
		authz := strings.TrimSpace(r.Header.Get("Authorization"))
		if !strings.HasPrefix(authz, "Bearer ") || strings.TrimSpace(strings.TrimPrefix(authz, "Bearer ")) == "" {
			code := "auth.unauthenticated"
			if _, err := r.Cookie("kanri_session"); err == nil {
				code = "auth.bearer_required"
			}
			g.resp.Error(w, r, transport.ErrorSpec{
				Status:  http.StatusUnauthorized,
				Code:    code,
				Message: code,
			})
			return
		}
		next(w, r, g.principal)
	}
}

type testResponder struct{}

func (testResponder) OK(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	env := transport.Envelope[any]{Data: data}
	if len(meta) > 0 {
		env.Meta = meta[0]
	}
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(env)
}

func (testResponder) Created(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	env := transport.Envelope[any]{Data: data}
	if len(meta) > 0 {
		env.Meta = meta[0]
	}
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(env)
}

func (testResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func (testResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	if spec.RetryAfter > 0 {
		w.Header().Set("Retry-After", "5")
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{
		Error: transport.ErrorBody{
			Code:    spec.Code,
			Message: spec.Message,
			Params:  spec.Params,
			Details: spec.Details,
		},
	})
}

func (testResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{
			Error: transport.ErrorBody{Code: "http.invalid_json", Message: "invalid json"},
		})
		return false
	}
	return true
}

type memReader struct {
	facts     []audit.Fact
	lastQuery audit.QueryFilter
	allCalls  []audit.QueryFilter
	err       error
}

func (m *memReader) Query(_ context.Context, filter audit.QueryFilter) (audit.QueryPage, error) {
	m.lastQuery = filter
	m.allCalls = append(m.allCalls, filter)
	if m.err != nil {
		return audit.QueryPage{}, m.err
	}
	var matched []audit.Fact
	for _, f := range m.facts {
		if filter.Action != "" && f.Action != filter.Action {
			continue
		}
		if filter.Actor != "" && f.Actor != filter.Actor {
			continue
		}
		if filter.Object != "" && f.Object != filter.Object {
			continue
		}
		if filter.Outcome != "" && f.Outcome != filter.Outcome {
			continue
		}
		if filter.From != nil && f.OccurredAt.Before(*filter.From) {
			continue
		}
		if filter.To != nil && f.OccurredAt.After(*filter.To) {
			continue
		}
		matched = append(matched, f)
	}
	start := (filter.Page - 1) * filter.PageSize
	if start >= len(matched) {
		return audit.QueryPage{Items: []audit.Fact{}, Total: int64(len(matched))}, nil
	}
	end := min(start+filter.PageSize, len(matched))
	return audit.QueryPage{Items: matched[start:end], Total: int64(len(matched))}, nil
}

type recorderSpy struct {
	events []audit.Event
}

func (s *recorderSpy) Record(_ context.Context, ev audit.Event) error {
	s.events = append(s.events, ev)
	return nil
}

type denyAdmission struct{}

func (denyAdmission) Begin(context.Context, admission.Class, admission.Subject) (func(), bool) {
	return func() {}, false
}

func (denyAdmission) AllowOrigin(context.Context, admission.Class) bool { return true }

type stubCfgReader struct{ raw []byte }

func (s stubCfgReader) GetRaw(_ context.Context, ns string) ([]byte, int64, bool, error) {
	if ns != "auditquery" {
		return nil, 0, false, nil
	}
	return s.raw, 1, true, nil
}

func TestLocaleCatalogParity(t *testing.T) {
	keys, err := locales.Catalog().Validate()
	if err != nil {
		t.Fatalf("locale catalog validation failed: %v", err)
	}
	if len(keys) != 13 {
		t.Fatalf("expected 13 locale keys, got %d: %v", len(keys), keys)
	}
}

func TestListAuditLogsMultiDimFilterPaginationAndBearerOnly(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	actor1 := audit.UID(7).String()
	actor2 := audit.UUID("admin-uuid-2").String()
	reader := &memReader{
		facts: []audit.Fact{
			{
				ID:            "11111111111111111111111111111111",
				CorrelationID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
				Action:        "account.login",
				Actor:         actor1,
				Object:        audit.Ref("session", "s1").String(),
				Outcome:       string(audit.Succeeded),
				OccurredAt:    now.Add(-2 * time.Hour),
			},
			{
				ID:            "22222222222222222222222222222222",
				CorrelationID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
				Action:        "rbac.grant",
				Actor:         actor2,
				Object:        audit.Ref("role", "r1").String(),
				Outcome:       string(audit.Denied),
				OccurredAt:    now.Add(-1 * time.Hour),
			},
		},
	}
	guard := &bearerGuard{
		principal: access.Principal{AccountID: "auditor-1"},
		resp:      testResponder{},
	}
	rt := &routeTable{}
	err := Handlers{
		Reader:     reader,
		Guard:      guard,
		Responder:  testResponder{},
		RuntimeCfg: stubCfgReader{raw: []byte(`{"maxPageSize": 50, "maxWindowDays": 30}`)},
		Clock:      fixedClock{now: now},
	}.Register(rt)
	if err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	if guard.requiredPerms[PermAuditRead] != 4 || guard.requiredPerms[PermAuditWrite] != 6 {
		t.Fatalf("expected 4 read and 6 write Bearer-only routes, got %v", guard.requiredPerms)
	}

	// Cookie-only request must be rejected with 401 auth.bearer_required.
	cookieReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/audit-logs", nil)
	cookieReq.AddCookie(&http.Cookie{Name: "kanri_session", Value: "cookie-val"})
	cookieRec := httptest.NewRecorder()
	rt.routes["GET /api/v1/admin/audit-logs"].Handle.ServeHTTP(cookieRec, cookieReq)
	if cookieRec.Code != http.StatusUnauthorized || !strings.Contains(cookieRec.Body.String(), "auth.bearer_required") {
		t.Fatalf("expected 401 auth.bearer_required for cookie auth, got %d %s", cookieRec.Code, cookieRec.Body.String())
	}

	// Query with raw uid:7 helper, outcome, and oversized pageSize (clamped to 50).
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/audit-logs?action=account.login&actor=uid:7&outcome=succeeded&page=1&pageSize=200", nil)
	req.Header.Set("Authorization", "Bearer valid-admin-token")
	rec := httptest.NewRecorder()
	rt.routes["GET /api/v1/admin/audit-logs"].Handle.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if reader.lastQuery.Actor != actor1 {
		t.Fatalf("expected raw uid:7 translated to %q, got %q", actor1, reader.lastQuery.Actor)
	}
	if reader.lastQuery.PageSize != 50 {
		t.Fatalf("expected pageSize clamped to 50, got %d", reader.lastQuery.PageSize)
	}
	var env struct {
		Data struct {
			Items []auditFactDTO `json:"items"`
		} `json:"data"`
		Meta transport.Meta `json:"meta"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(env.Data.Items) != 1 || env.Data.Items[0].ID != "11111111111111111111111111111111" {
		t.Fatalf("unexpected items: %+v", env.Data.Items)
	}
	if env.Meta.Page == nil || env.Meta.Page.Total != 1 || env.Meta.Page.HasMore {
		t.Fatalf("unexpected page meta: %+v", env.Meta.Page)
	}

	// Window exceeding maxWindowDays (30d) must return 422 auditquery.window_too_large.
	winReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/audit-logs?from=2026-01-01T00:00:00Z&to=2026-12-06T00:00:00Z", nil)
	winReq.Header.Set("Authorization", "Bearer valid-admin-token")
	winRec := httptest.NewRecorder()
	rt.routes["GET /api/v1/admin/audit-logs"].Handle.ServeHTTP(winRec, winReq)
	if winRec.Code != http.StatusUnprocessableEntity || !strings.Contains(winRec.Body.String(), "auditquery.window_too_large") {
		t.Fatalf("expected 422 auditquery.window_too_large, got %d %s", winRec.Code, winRec.Body.String())
	}

	// Invalid outcome returns 422 auditquery.invalid_outcome.
	outReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/audit-logs?outcome=bogus", nil)
	outReq.Header.Set("Authorization", "Bearer valid-admin-token")
	outRec := httptest.NewRecorder()
	rt.routes["GET /api/v1/admin/audit-logs"].Handle.ServeHTTP(outRec, outReq)
	if outRec.Code != http.StatusUnprocessableEntity || !strings.Contains(outRec.Body.String(), "auditquery.invalid_outcome") {
		t.Fatalf("expected 422 auditquery.invalid_outcome, got %d %s", outRec.Code, outRec.Body.String())
	}
}

func TestExportAuditLogsCSVNDJSONDigestAndSelfAudit(t *testing.T) {
	now := time.Date(2026, 12, 6, 15, 30, 0, 0, time.UTC)
	reader := &memReader{
		facts: []audit.Fact{
			{
				ID:            "11111111111111111111111111111111",
				CorrelationID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
				Action:        "=SUM(A1:A2)",
				Actor:         audit.UUID("admin-1").String(),
				Object:        "+danger",
				Outcome:       string(audit.Succeeded),
				OccurredAt:    now.Add(-10 * time.Minute),
			},
			{
				ID:            "22222222222222222222222222222222",
				CorrelationID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
				Action:        "policy.update",
				Actor:         audit.UUID("admin-1").String(),
				Object:        "-sheet",
				Outcome:       string(audit.Allowed),
				OccurredAt:    now.Add(-5 * time.Minute),
			},
		},
	}
	auditSpy := &recorderSpy{}
	guard := &bearerGuard{
		principal: access.Principal{AccountID: "compliance-officer-1"},
		resp:      testResponder{},
	}
	rt := &routeTable{}
	if err := (Handlers{
		Reader:    reader,
		Guard:     guard,
		Responder: testResponder{},
		Audit:     auditSpy,
		Clock:     fixedClock{now: now},
	}).Register(rt); err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	// 1. CSV Export with formula injection neutralization + SHA-256 + self-audit.
	csvBody := bytes.NewBufferString(`{"format":"csv","actor":"uuid:admin-1","maxRecords":50,"reason":"quarterly audit"}`)
	csvReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/audit-logs/export", csvBody)
	csvReq.Header.Set("Authorization", "Bearer admin-token")
	csvRec := httptest.NewRecorder()
	rt.routes["POST /api/v1/admin/audit-logs/export"].Handle.ServeHTTP(csvRec, csvReq)
	if csvRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for CSV export, got %d: %s", csvRec.Code, csvRec.Body.String())
	}
	if !strings.HasPrefix(csvRec.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("unexpected CSV Content-Type: %q", csvRec.Header().Get("Content-Type"))
	}
	if !strings.Contains(csvRec.Header().Get("Content-Disposition"), "audit-export-20261206T153000Z.csv") {
		t.Fatalf("unexpected Content-Disposition: %q", csvRec.Header().Get("Content-Disposition"))
	}
	if csvRec.Header().Get("X-Export-Count") != "2" {
		t.Fatalf("expected X-Export-Count=2, got %q", csvRec.Header().Get("X-Export-Count"))
	}
	csvSum := sha256.Sum256(csvRec.Body.Bytes())
	wantCSVSHA := hex.EncodeToString(csvSum[:])
	if csvRec.Header().Get("X-Export-SHA256") != wantCSVSHA {
		t.Fatalf("X-Export-SHA256 mismatch: got %q want %q", csvRec.Header().Get("X-Export-SHA256"), wantCSVSHA)
	}
	rows, err := csv.NewReader(bytes.NewReader(csvRec.Body.Bytes())).ReadAll()
	if err != nil || len(rows) != 3 {
		t.Fatalf("expected 3 CSV rows (header + 2 facts), got len=%d err=%v", len(rows), err)
	}
	if rows[1][2] != "'=SUM(A1:A2)" || rows[1][4] != "'+danger" || rows[2][4] != "'-sheet" {
		t.Fatalf("expected formula neutralization in CSV rows, got %#v / %#v", rows[1], rows[2])
	}
	if len(auditSpy.events) != 1 {
		t.Fatalf("expected 1 self-audit event, got %d", len(auditSpy.events))
	}
	ev := auditSpy.events[0]
	if ev.Action.String() != "auditquery.logs.export" ||
		ev.Actor != audit.UUID("compliance-officer-1") ||
		ev.Object != audit.Ref("export", wantCSVSHA[:16]) ||
		ev.Outcome != audit.Succeeded {
		t.Fatalf("unexpected self-audit event: %+v", ev)
	}

	// 2. NDJSON export with unix millis timestamps.
	ndBody := bytes.NewBufferString(`{"format":"ndjson","from":1796569200000,"to":1796571000000,"maxRecords":1}`)
	ndReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/audit-logs/export", ndBody)
	ndReq.Header.Set("Authorization", "Bearer admin-token")
	ndRec := httptest.NewRecorder()
	rt.routes["POST /api/v1/admin/audit-logs/export"].Handle.ServeHTTP(ndRec, ndReq)
	if ndRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for NDJSON export, got %d: %s", ndRec.Code, ndRec.Body.String())
	}
	if !strings.HasPrefix(ndRec.Header().Get("Content-Type"), "application/x-ndjson") {
		t.Fatalf("unexpected NDJSON Content-Type: %q", ndRec.Header().Get("Content-Type"))
	}
	if ndRec.Header().Get("X-Export-Count") != "1" {
		t.Fatalf("expected X-Export-Count=1, got %q", ndRec.Header().Get("X-Export-Count"))
	}
	lines := strings.Split(strings.TrimSpace(ndRec.Body.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected 1 NDJSON line, got %d", len(lines))
	}
	var lineObj auditFactDTO
	if err := json.Unmarshal([]byte(lines[0]), &lineObj); err != nil || lineObj.ID != "11111111111111111111111111111111" {
		t.Fatalf("unexpected NDJSON line: %s (err=%v)", lines[0], err)
	}
	if len(auditSpy.events) != 2 {
		t.Fatalf("expected 2 self-audit events after NDJSON export, got %d", len(auditSpy.events))
	}

	// 3. Unsupported format returns 422.
	badReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/audit-logs/export", bytes.NewBufferString(`{"format":"xml"}`))
	badReq.Header.Set("Authorization", "Bearer admin-token")
	badRec := httptest.NewRecorder()
	rt.routes["POST /api/v1/admin/audit-logs/export"].Handle.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusUnprocessableEntity || !strings.Contains(badRec.Body.String(), "auditquery.unsupported_format") {
		t.Fatalf("expected 422 auditquery.unsupported_format, got %d %s", badRec.Code, badRec.Body.String())
	}
}

func TestStoreUnavailableAndRateLimitErrors(t *testing.T) {
	guard := &bearerGuard{
		principal: access.Principal{AccountID: "auditor-1"},
		resp:      testResponder{},
	}

	// Nil reader -> 503 auditquery.store_unavailable.
	rtNil := &routeTable{}
	_ = Handlers{Reader: nil, Guard: guard, Responder: testResponder{}}.Register(rtNil)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/audit-logs", nil)
	req.Header.Set("Authorization", "Bearer token")
	rec := httptest.NewRecorder()
	rtNil.routes["GET /api/v1/admin/audit-logs"].Handle.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "auditquery.store_unavailable") {
		t.Fatalf("expected 503 auditquery.store_unavailable for nil reader, got %d %s", rec.Code, rec.Body.String())
	}

	// ErrDisabled -> 503 auditquery.store_unavailable.
	rtDis := &routeTable{}
	_ = Handlers{Reader: &memReader{err: audit.ErrDisabled}, Guard: guard, Responder: testResponder{}}.Register(rtDis)
	recDis := httptest.NewRecorder()
	rtDis.routes["GET /api/v1/admin/audit-logs"].Handle.ServeHTTP(recDis, req)
	if recDis.Code != http.StatusServiceUnavailable || !strings.Contains(recDis.Body.String(), "auditquery.store_unavailable") {
		t.Fatalf("expected 503 auditquery.store_unavailable for ErrDisabled, got %d %s", recDis.Code, recDis.Body.String())
	}

	// Transient query error -> 503 auditquery.query_failed.
	rtFail := &routeTable{}
	_ = Handlers{Reader: &memReader{err: errors.New("backend timeout")}, Guard: guard, Responder: testResponder{}}.Register(rtFail)
	recFail := httptest.NewRecorder()
	rtFail.routes["GET /api/v1/admin/audit-logs"].Handle.ServeHTTP(recFail, req)
	if recFail.Code != http.StatusServiceUnavailable || !strings.Contains(recFail.Body.String(), "auditquery.query_failed") {
		t.Fatalf("expected 503 auditquery.query_failed, got %d %s", recFail.Code, recFail.Body.String())
	}

	// Admission rate limit -> 429 auditquery.rate_limited.
	rtRL := &routeTable{}
	_ = Handlers{Reader: &memReader{}, Guard: guard, Responder: testResponder{}, Admission: denyAdmission{}}.Register(rtRL)
	recRL := httptest.NewRecorder()
	rtRL.routes["GET /api/v1/admin/audit-logs"].Handle.ServeHTTP(recRL, req)
	if recRL.Code != http.StatusTooManyRequests || !strings.Contains(recRL.Body.String(), "auditquery.rate_limited") {
		t.Fatalf("expected 429 auditquery.rate_limited, got %d %s", recRL.Code, recRL.Body.String())
	}
}
