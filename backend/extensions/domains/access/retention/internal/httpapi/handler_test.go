package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/compliance"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/access/retention/api"
	"github.com/reina0721/kanri/backend/extensions/domains/access/retention/internal/store"
)

type fixedClock struct{ t time.Time }

func (f fixedClock) Now() time.Time { return f.t }

// bearerEnforcingGuard mirrors platform/sessionguard RequireBearerOnly / RequirePermission semantics.
type bearerEnforcingGuard struct {
	principal   access.Principal
	permissions map[string]bool
}

func (g bearerEnforcingGuard) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.principal) }
}
func (g bearerEnforcingGuard) RequireActiveSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.principal) }
}
func (g bearerEnforcingGuard) RequirePermission(perm string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !g.permissions[perm] {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next(w, r, g.principal)
	}
}
func (g bearerEnforcingGuard) RequireBearerOnly(perm string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		if !strings.HasPrefix(auth, "Bearer ") || strings.TrimSpace(strings.TrimPrefix(auth, "Bearer ")) == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if !g.permissions[perm] {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next(w, r, g.principal)
	}
}

type testResponder struct{}

func (testResponder) OK(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}
func (testResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}
func (testResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (testResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": spec})
}
func (testResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

type routeCapture struct {
	routes map[string]transport.Route
}

func (c *routeCapture) AddRoute(rt transport.Route) error {
	if c.routes == nil {
		c.routes = map[string]transport.Route{}
	}
	c.routes[rt.ID] = rt
	return nil
}

type auditCapture struct {
	events []audit.Event
}

func (a *auditCapture) Record(_ context.Context, ev audit.Event) error {
	a.events = append(a.events, ev)
	return nil
}

type stubACL struct {
	allowSpaces map[string]bool
}

func (s stubACL) Evaluate(_ context.Context, in ACLEvaluateInput) (ACLDecision, error) {
	if s.allowSpaces[in.SpaceID] {
		return ACLDecision{Capabilities: []string{"browse"}}, nil
	}
	return ACLDecision{}, nil
}

type stubPermCheck struct {
	allowed map[string]bool
}

func (s stubPermCheck) AllowedPermission(_ context.Context, _ access.Principal, permission string) (bool, error) {
	return s.allowed[permission], nil
}

func seedRetentionTestEnv(
	t *testing.T,
	guard Guard,
	aclEval ACLEvaluator,
	permCheck PlatformPermCheck,
) (*routeCapture, *auditCapture, *ComplianceContributors) {
	t.Helper()
	now := time.Date(2026, 12, 11, 15, 30, 0, 0, time.UTC)
	clk := fixedClock{t: now}

	ms := memstore.New("retention-http")
	for _, sc := range store.Schemas() {
		if err := ms.EnsureSchema(context.Background(), sc); err != nil {
			t.Fatal(err)
		}
	}
	handle := memstore.NewRouter(ms, nil).For(store.OwnerID)
	chk := store.NewChecker(handle, clk, nil)
	svc := store.NewStore(handle, chk, clk, nil)

	ctx := context.Background()
	hold, err := svc.CreateLegalHold(ctx, api.CreateLegalHoldInput{
		CaseNumber:     "CASE-2026-99",
		Name:           "=SUM(A1:A2) Litigation Hold",
		Reason:         "Regulatory subpoena",
		ScopeType:      api.ScopeSpace,
		SpaceID:        "sp-1",
		TargetID:       "sp-1",
		ActorAccountID: "admin-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateWORMPolicy(ctx, api.CreateWORMPolicyInput{
		Name:           "SOX 7Y Lock",
		ScopeType:      api.ScopeSpace,
		SpaceID:        "sp-1",
		TargetID:       "sp-1",
		RetentionDays:  365,
		Mode:           api.WORMModeCompliance,
		ImmutableEdits: true,
		ActorAccountID: "admin-1",
	}); err != nil {
		t.Fatal(err)
	}
	hash := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if err := chk.PinBlob(ctx, hash, "hold", hold.HoldID, "sp-1", "doc-1", 0); err != nil {
		t.Fatal(err)
	}

	contribs := NewComplianceContributors()
	if err := contribs.AddSectionContributor(compliance.SectionContributor{
		ID:      "permission_review",
		Section: "permission_review",
		Collect: func(_ context.Context, _ compliance.Filter) (compliance.SectionSnapshot, error) {
			return compliance.SectionSnapshot{
				Section: "permission_review",
				Summary: map[string]any{"protectedDirectoriesCount": int64(2), "explicitDenyRulesCount": int64(1)},
				Rows: []compliance.ReviewRow{
					{
						Section:      "permission_review",
						Category:     "protected_node_policy",
						ResourceType: "node",
						ResourceID:   "dir-1",
						SpaceID:      "sp-1",
						Subject:      "admin-1",
						Status:       "active",
						Detail:       "@step_up_2fa",
						UpdatedAt:    now.UnixMilli(),
					},
				},
			}, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := contribs.AddSectionContributor(compliance.SectionContributor{
		ID:      "dlp_and_labels",
		Section: "dlp_and_labels",
		Collect: func(_ context.Context, _ compliance.Filter) (compliance.SectionSnapshot, error) {
			return compliance.SectionSnapshot{
				Section: "dlp_and_labels",
				Summary: map[string]any{"sensitivityLabelsEnabledCount": int64(3)},
				Rows: []compliance.ReviewRow{
					{
						Section:      "dlp_and_labels",
						Category:     "sensitivity_label",
						ResourceType: "sensitivity_label",
						ResourceID:   "lbl-1",
						ResourceName: "Top Secret",
						Status:       "enabled",
						Detail:       "rank=90",
						UpdatedAt:    now.UnixMilli(),
					},
				},
			}, nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	rc := &routeCapture{}
	ac := &auditCapture{}
	if err := (Handlers{
		Store:        svc,
		Guard:        guard,
		Responder:    testResponder{},
		Audit:        ac,
		Clock:        clk,
		Contributors: contribs,
		ACL:          aclEval,
		PermCheck:    permCheck,
	}).Register(rc); err != nil {
		t.Fatal(err)
	}
	return rc, ac, contribs
}

func TestComplianceContributorsValidation(t *testing.T) {
	c := NewComplianceContributors()
	if err := c.AddSectionContributor(compliance.SectionContributor{}); err == nil {
		t.Fatal("expected error for empty contributor")
	}
	item := compliance.SectionContributor{
		ID:      "dlp_and_labels",
		Section: "dlp_and_labels",
		Collect: func(context.Context, compliance.Filter) (compliance.SectionSnapshot, error) {
			return compliance.SectionSnapshot{}, nil
		},
	}
	if c.ContributorID(item) != "dlp_and_labels" {
		t.Fatalf("unexpected ContributorID: %q", c.ContributorID(item))
	}
	if err := c.AddSectionContributor(item); err != nil {
		t.Fatalf("AddSectionContributor: %v", err)
	}
	if err := c.AddSectionContributor(item); err == nil {
		t.Fatal("expected duplicate contributor error")
	}
}

func TestCompliancePostureAggregation(t *testing.T) {
	guard := bearerEnforcingGuard{
		principal:   access.Principal{AccountID: "admin-1"},
		permissions: map[string]bool{"admin.retention.read": true},
	}
	rc, _, _ := seedRetentionTestEnv(t, guard, nil, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/compliance/posture", nil)
	rec := httptest.NewRecorder()
	rc.routes["GET /api/v1/admin/compliance/posture"].Handle.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var env struct {
		Data struct {
			GeneratedAt string                       `json:"generatedAt"`
			Sections    []compliance.SectionSnapshot `json:"sections"`
			Summary     map[string]any               `json:"summary"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if env.Data.GeneratedAt != "2026-12-11T15:30:00Z" {
		t.Fatalf("unexpected generatedAt: %q", env.Data.GeneratedAt)
	}
	if len(env.Data.Sections) != 3 {
		t.Fatalf("expected 3 sections (dlp_and_labels, permission_review, retention), got %d", len(env.Data.Sections))
	}
	for k, want := range map[string]float64{
		"legalHoldsActive":              1,
		"wormPoliciesActive":            1,
		"complianceModeWormPolicies":    1,
		"pinnedBlobsCount":              1,
		"protectedDirectoriesCount":     2,
		"sensitivityLabelsEnabledCount": 3,
		"totalRows":                     4,
	} {
		got, _ := env.Data.Summary[k].(float64)
		if got != want {
			t.Fatalf("summary[%q] = %v, want %v (full summary: %+v)", k, env.Data.Summary[k], want, env.Data.Summary)
		}
	}
}

func TestComplianceReportExportBearerOnlySHA256AndCSVNeutralization(t *testing.T) {
	// 1. Negative control: missing Bearer token -> 401.
	guard := bearerEnforcingGuard{
		principal:   access.Principal{AccountID: "admin-1"},
		permissions: map[string]bool{"admin.retention.read": true},
	}
	rc, ac, _ := seedRetentionTestEnv(t, guard, nil, nil)

	noBearerReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/compliance/reports/export", bytes.NewBufferString(`{"format":"json"}`))
	noBearerRec := httptest.NewRecorder()
	rc.routes["POST /api/v1/admin/compliance/reports/export"].Handle.ServeHTTP(noBearerRec, noBearerReq)
	if noBearerRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without Bearer token, got %d", noBearerRec.Code)
	}

	// 2. Negative control: Bearer token WITHOUT admin.retention.read -> 403.
	forbiddenGuard := bearerEnforcingGuard{
		principal:   access.Principal{AccountID: "user-1"},
		permissions: map[string]bool{},
	}
	rcForbidden, _, _ := seedRetentionTestEnv(t, forbiddenGuard, nil, nil)
	forbidReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/compliance/reports/export", bytes.NewBufferString(`{"format":"json"}`))
	forbidReq.Header.Set("Authorization", "Bearer user-token")
	forbidRec := httptest.NewRecorder()
	rcForbidden.routes["POST /api/v1/admin/compliance/reports/export"].Handle.ServeHTTP(forbidRec, forbidReq)
	if forbidRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without permission, got %d", forbidRec.Code)
	}

	// 3. Valid Bearer JSON export with section filter.
	jsonReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/compliance/reports/export", bytes.NewBufferString(`{
		"format": "json",
		"sections": ["retention", "permission_review"]
	}`))
	jsonReq.Header.Set("Authorization", "Bearer admin-token")
	jsonRec := httptest.NewRecorder()
	rc.routes["POST /api/v1/admin/compliance/reports/export"].Handle.ServeHTTP(jsonRec, jsonReq)
	if jsonRec.Code != http.StatusOK {
		t.Fatalf("expected 200 JSON export, got %d: %s", jsonRec.Code, jsonRec.Body.String())
	}
	if !strings.HasPrefix(jsonRec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("unexpected Content-Type: %q", jsonRec.Header().Get("Content-Type"))
	}
	if !strings.Contains(jsonRec.Header().Get("Content-Disposition"), "kanri-compliance-review-20261211T153000Z.json") {
		t.Fatalf("unexpected Content-Disposition: %q", jsonRec.Header().Get("Content-Disposition"))
	}
	if jsonRec.Header().Get("X-Export-Count") != "3" {
		t.Fatalf("expected X-Export-Count=3, got %q", jsonRec.Header().Get("X-Export-Count"))
	}
	jsonSum := sha256.Sum256(jsonRec.Body.Bytes())
	if got := jsonRec.Header().Get("X-Export-SHA256"); got != hex.EncodeToString(jsonSum[:]) {
		t.Fatalf("JSON X-Export-SHA256 mismatch: got %q want %q", got, hex.EncodeToString(jsonSum[:]))
	}
	var exported complianceExportDocument
	if err := json.Unmarshal(jsonRec.Body.Bytes(), &exported); err != nil {
		t.Fatalf("unmarshal exported JSON: %v", err)
	}
	if len(exported.Sections) != 2 {
		t.Fatalf("expected 2 filtered sections, got %d", len(exported.Sections))
	}

	// 4. Valid Bearer CSV export with exact SHA-256 and RFC-4180 + formula neutralization.
	csvReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/compliance/reports/export", bytes.NewBufferString(`{"format":"csv"}`))
	csvReq.Header.Set("Authorization", "Bearer admin-token")
	csvRec := httptest.NewRecorder()
	rc.routes["POST /api/v1/admin/compliance/reports/export"].Handle.ServeHTTP(csvRec, csvReq)
	if csvRec.Code != http.StatusOK {
		t.Fatalf("expected 200 CSV export, got %d: %s", csvRec.Code, csvRec.Body.String())
	}
	if !strings.HasPrefix(csvRec.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("unexpected CSV Content-Type: %q", csvRec.Header().Get("Content-Type"))
	}
	if !strings.Contains(csvRec.Header().Get("Content-Disposition"), "kanri-compliance-review-20261211T153000Z.csv") {
		t.Fatalf("unexpected CSV Content-Disposition: %q", csvRec.Header().Get("Content-Disposition"))
	}
	if !bytes.Contains(csvRec.Body.Bytes(), []byte("\r\n")) {
		t.Fatal("expected RFC-4180 CRLF endings in CSV export")
	}
	csvSum := sha256.Sum256(csvRec.Body.Bytes())
	if got := csvRec.Header().Get("X-Export-SHA256"); got != hex.EncodeToString(csvSum[:]) {
		t.Fatalf("CSV X-Export-SHA256 mismatch: got %q want %q", got, hex.EncodeToString(csvSum[:]))
	}
	rows, err := csv.NewReader(bytes.NewReader(csvRec.Body.Bytes())).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v", err)
	}
	wantCount, _ := strconv.Atoi(csvRec.Header().Get("X-Export-Count"))
	if len(rows) != wantCount+1 || wantCount != 4 {
		t.Fatalf("expected header + 4 rows, got len=%d X-Export-Count=%d", len(rows), wantCount)
	}
	csvText := csvRec.Body.String()
	if !strings.Contains(csvText, "'=SUM(A1:A2) Litigation Hold") || !strings.Contains(csvText, "'@step_up_2fa") {
		t.Fatalf("expected CSV formula neutralization, got:\n%s", csvText)
	}

	// 5. Verify audit trail recorded retention.compliance_report.export for both exports.
	if len(ac.events) != 2 || ac.events[0].Action.String() != "retention.compliance_report.export" || ac.events[1].Action.String() != "retention.compliance_report.export" {
		t.Fatalf("unexpected export audit events: %+v", ac.events)
	}

	// 6. Invalid format -> 422.
	badReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/compliance/reports/export", bytes.NewBufferString(`{"format":"xml"}`))
	badReq.Header.Set("Authorization", "Bearer admin-token")
	badRec := httptest.NewRecorder()
	rc.routes["POST /api/v1/admin/compliance/reports/export"].Handle.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for unsupported format, got %d", badRec.Code)
	}
}

func TestSpaceRetentionStatusAccessControl(t *testing.T) {
	guard := bearerEnforcingGuard{
		principal:   access.Principal{AccountID: "user-1"},
		permissions: map[string]bool{},
	}
	rc, _, _ := seedRetentionTestEnv(t, guard, stubACL{allowSpaces: map[string]bool{"sp-1": true}}, stubPermCheck{})

	// Authorized space member -> 200.
	okReq := httptest.NewRequest(http.MethodGet, "/api/v1/spaces/sp-1/retention/status", nil)
	okReq.SetPathValue("spaceId", "sp-1")
	okRec := httptest.NewRecorder()
	rc.routes["GET /api/v1/spaces/{spaceId}/retention/status"].Handle.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for authorized member, got %d: %s", okRec.Code, okRec.Body.String())
	}

	// Unauthorized user -> 404 (no cross-space enumeration).
	denyReq := httptest.NewRequest(http.MethodGet, "/api/v1/spaces/sp-other/retention/status", nil)
	denyReq.SetPathValue("spaceId", "sp-other")
	denyRec := httptest.NewRecorder()
	rc.routes["GET /api/v1/spaces/{spaceId}/retention/status"].Handle.ServeHTTP(denyRec, denyReq)
	if denyRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unauthorized space, got %d", denyRec.Code)
	}
}
