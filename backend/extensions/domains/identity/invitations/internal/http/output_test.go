package http

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/internal/issue"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/internal/query"
)

type fakeRoutes map[string]http.Handler

func (f fakeRoutes) AddRoute(r transport.Route) error {
	f[r.Method+" "+r.Path] = r.Handle
	return nil
}

type fakeGuard struct {
	principal access.Principal
	allowPerm bool
}

func (g fakeGuard) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.principal) }
}
func (g fakeGuard) RequireActiveSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.principal) }
}
func (g fakeGuard) RequirePermission(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !g.allowPerm {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next(w, r, g.principal)
	}
}

type stubResponder struct{}

func (stubResponder) OK(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	var m *transport.Meta
	if len(meta) > 0 {
		m = meta[0]
	}
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data, Meta: m})
}
func (stubResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (stubResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (stubResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Language", spec.Locale)
	if spec.RetryAfter > 0 {
		w.Header().Set("Retry-After", "604800")
	}
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{Error: transport.ErrorBody{Code: spec.Code, Message: spec.Message}})
}
func (stubResponder) Decode(http.ResponseWriter, *http.Request, any) bool { return true }

type fakeSvc struct {
	issueRes issue.Result
	avail    query.Availability
	listRes  query.List
	userRes  query.Assignee
}

func (f fakeSvc) CreateInvitation(context.Context, int64) issue.Result { return f.issueRes }
func (f fakeSvc) AdminCreateBatch(_ context.Context, _ int64, _ string, count int, note string) ([]api.Invitation, error) {
	out := make([]api.Invitation, 0, count)
	for range count {
		inv := f.issueRes.Invitation
		inv.Note = note
		out = append(out, inv)
	}
	return out, nil
}
func (f fakeSvc) DisableInvitation(context.Context, string, string) error { return nil }
func (f fakeSvc) CheckInvitation(context.Context, string) (query.Availability, error) {
	return f.avail, nil
}
func (f fakeSvc) MyInvitations(context.Context, int64, int, int) query.List { return f.listRes }
func (f fakeSvc) AdminListInvitations(context.Context, api.AdminListFilter) (api.InvitationPage, error) {
	return f.listRes.Page, nil
}
func (f fakeSvc) AdminInspect(_ context.Context, code string) (api.Invitation, error) {
	uid := f.userRes.UID
	return api.Invitation{
		InvitationID: "0194a1b2-0000-7000-8000-000000000030",
		Code:         code,
		Assignee:     &uid,
		AssigneeUUID: f.userRes.AccountID,
		Used:         f.userRes.UsedAt,
	}, nil
}
func (f fakeSvc) InvitationUser(context.Context, string) query.Assignee { return f.userRes }

func TestInvitationsModernHTTPAndCooldown(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC).UnixMilli()
	svc := fakeSvc{
		issueRes: issue.Result{
			State:      issue.Issued,
			Invitation: api.Invitation{InvitationID: "0194a1b2-0000-7000-8000-000000000030", Code: "ABCD-EF12-3456", Generated: now},
		},
		avail: query.Available,
		listRes: query.List{
			State: query.Listed,
			Page: api.InvitationPage{
				Items: []api.InvitationListItem{{InvitationID: "0194a1b2-0000-7000-8000-000000000030", Code: "ABCD-EF12-3456", Generated: now}},
				Total: 1,
			},
		},
		userRes: query.Assignee{State: query.UserFound, UID: 17, AccountID: "0194a1b2-0000-7000-8000-000000000099"},
	}
	routes := fakeRoutes{}
	g := fakeGuard{principal: access.Principal{AccountID: "0194a1b2-0000-7000-8000-000000000001", UID: 9}, allowPerm: true}
	if err := Register(routes, svc, svc, g, stubResponder{}); err != nil {
		t.Fatal(err)
	}
	if len(routes) != 7 {
		t.Fatalf("expected 7 routes, got %d", len(routes))
	}

	// 1. POST /api/v1/me/invitations -> 201 Created
	rec := httptest.NewRecorder()
	routes["POST /api/v1/me/invitations"].ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/me/invitations", nil))
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"ABCD-EF12-3456"`) {
		t.Fatalf("unexpected create: %d %s", rec.Code, rec.Body.String())
	}

	// 2. Cooldown returns 429 + Retry-After + zh-Hans i18n (NO legacy success:true!)
	coolRoutes := fakeRoutes{}
	coolSvc := svc
	coolSvc.issueRes = issue.Result{State: issue.Cooling}
	_ = Register(coolRoutes, coolSvc, coolSvc, g, stubResponder{})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/me/invitations", nil)
	req = req.WithContext(transport.WithAcceptedLocales(req.Context(), []string{"zh-Hans"}))
	rec = httptest.NewRecorder()
	coolRoutes["POST /api/v1/me/invitations"].ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" || rec.Header().Get("Content-Language") != "zh-Hans" {
		t.Fatalf("unexpected cooldown: %d retry=%q lang=%q body=%s", rec.Code, rec.Header().Get("Retry-After"), rec.Header().Get("Content-Language"), rec.Body.String())
	}

	// 3. GET /api/v1/me/invitations -> 200 OK with pagination meta
	rec = httptest.NewRecorder()
	routes["GET /api/v1/me/invitations"].ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/me/invitations?page=1&pageSize=20", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"total":1`) {
		t.Fatalf("unexpected list: %d %s", rec.Code, rec.Body.String())
	}

	// 4. GET /api/v1/invitations/{code}/availability -> 200 OK
	req = httptest.NewRequest(http.MethodGet, "/api/v1/invitations/ABCD-EF12-3456/availability", nil)
	req.SetPathValue("code", "ABCD-EF12-3456")
	rec = httptest.NewRecorder()
	routes["GET /api/v1/invitations/{code}/availability"].ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"available":true`) {
		t.Fatalf("unexpected availability: %d %s", rec.Code, rec.Body.String())
	}

	// 5. GET /api/v1/admin/invitations/{code} -> 200 OK
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/invitations/ABCD-EF12-3456", nil)
	req.SetPathValue("code", "ABCD-EF12-3456")
	rec = httptest.NewRecorder()
	routes["GET /api/v1/admin/invitations/{code}"].ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"assigneeUid":17`) {
		t.Fatalf("unexpected admin inspect: %d %s", rec.Code, rec.Body.String())
	}
}
