package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/api"
)

type fakeGuard struct{ p access.Principal }

func (g fakeGuard) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.p) }
}
func (g fakeGuard) RequireActiveSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.p) }
}
func (g fakeGuard) RequirePermission(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.p) }
}

type fakeResponder struct{}

func (fakeResponder) OK(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	var m *transport.Meta
	if len(meta) > 0 {
		m = meta[0]
	}
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data, Meta: m})
}
func (fakeResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}
func (fakeResponder) NoContent(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
func (fakeResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{Error: transport.ErrorBody{Code: spec.Code, Message: spec.Message}})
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

type memTeamStore struct {
	teams   map[string]api.Team
	members map[string]map[string]api.Member
}

func newMemTeamStore() *memTeamStore {
	return &memTeamStore{
		teams:   map[string]api.Team{},
		members: map[string]map[string]api.Member{},
	}
}

func (m *memTeamStore) ResolveAccountTeams(_ context.Context, accountID string) ([]string, []string, error) {
	var direct []string
	eff := map[string]struct{}{}
	for tid, byAcc := range m.members {
		if _, ok := byAcc[accountID]; ok {
			direct = append(direct, tid)
			eff[tid] = struct{}{}
			for _, anc := range m.teams[tid].AncestorTeamIDs {
				eff[anc] = struct{}{}
			}
		}
	}
	var out []string
	for id := range eff {
		out = append(out, id)
	}
	return direct, out, nil
}
func (m *memTeamStore) BatchTeamSummaries(_ context.Context, ids []string) (map[string]api.TeamSummary, error) {
	out := map[string]api.TeamSummary{}
	for _, id := range ids {
		if t, ok := m.teams[id]; ok {
			out[id] = api.TeamSummary{TeamID: t.TeamID, Slug: t.Slug, Name: t.Name, Kind: t.Kind, ParentTeamID: t.ParentTeamID, AncestorTeamIDs: t.AncestorTeamIDs, MemberCount: t.MemberCount}
		}
	}
	return out, nil
}
func (m *memTeamStore) MembershipEpoch(_ context.Context) (int64, error) { return 1, nil }
func (m *memTeamStore) CreateTeam(_ context.Context, in api.CreateTeamInput) (api.Team, error) {
	for _, t := range m.teams {
		if t.Slug == in.Slug {
			return api.Team{}, api.ErrSlugTaken
		}
	}
	id := "team-" + in.Slug
	var anc []string
	if in.ParentTeamID != "" {
		parent, ok := m.teams[in.ParentTeamID]
		if !ok {
			return api.Team{}, api.ErrParentNotFound
		}
		anc = append(slices.Clone(parent.AncestorTeamIDs), parent.TeamID)
	}
	t := api.Team{TeamID: id, Slug: in.Slug, Name: in.Name, Kind: in.Kind, ParentTeamID: in.ParentTeamID, AncestorTeamIDs: anc}
	if t.Kind == "" {
		t.Kind = api.KindDepartment
	}
	m.teams[id] = t
	return t, nil
}
func (m *memTeamStore) GetTeam(_ context.Context, id string) (api.Team, error) {
	t, ok := m.teams[id]
	if !ok {
		return api.Team{}, api.ErrNotFound
	}
	return t, nil
}
func (m *memTeamStore) ListTeams(_ context.Context, _ string, _ *string, _, _ int) ([]api.Team, int64, error) {
	var out []api.Team
	for _, t := range m.teams {
		out = append(out, t)
	}
	return out, int64(len(out)), nil
}
func (m *memTeamStore) CountTeams(_ context.Context) (int64, error) { return int64(len(m.teams)), nil }
func (m *memTeamStore) UpdateTeam(_ context.Context, in api.UpdateTeamInput) (api.Team, error) {
	t, ok := m.teams[in.TeamID]
	if !ok {
		return api.Team{}, api.ErrNotFound
	}
	if in.Name != nil {
		t.Name = *in.Name
	}
	m.teams[in.TeamID] = t
	return t, nil
}
func (m *memTeamStore) DeleteTeam(_ context.Context, id string, _ int64) error {
	for _, t := range m.teams {
		if t.ParentTeamID == id {
			return api.ErrHasChildTeams
		}
	}
	delete(m.teams, id)
	return nil
}
func (m *memTeamStore) UpsertMember(_ context.Context, tid, aid, role, actor string, now int64) (api.Member, error) {
	if _, ok := m.teams[tid]; !ok {
		return api.Member{}, api.ErrNotFound
	}
	if role == "" {
		role = api.RoleMember
	}
	if m.members[tid] == nil {
		m.members[tid] = map[string]api.Member{}
	}
	mem := api.Member{TeamID: tid, AccountID: aid, Role: role, AddedBy: actor, AddedAt: now}
	m.members[tid][aid] = mem
	return mem, nil
}
func (m *memTeamStore) RemoveMember(_ context.Context, tid, aid string, _ int64) error {
	if _, ok := m.members[tid][aid]; !ok {
		return api.ErrMemberNotFound
	}
	delete(m.members[tid], aid)
	return nil
}
func (m *memTeamStore) ListMembers(_ context.Context, tid string, _, _ int) ([]api.Member, int64, error) {
	var out []api.Member
	for _, mem := range m.members[tid] {
		out = append(out, mem)
	}
	return out, int64(len(out)), nil
}
func (m *memTeamStore) GetMemberRole(_ context.Context, tid, aid string) (string, bool, error) {
	mem, ok := m.members[tid][aid]
	return mem.Role, ok, nil
}
func (m *memTeamStore) ListAccountTeams(_ context.Context, aid string) ([]api.Team, []api.Member, error) {
	var ts []api.Team
	var ms []api.Member
	for tid, byAcc := range m.members {
		if mem, ok := byAcc[aid]; ok {
			ts = append(ts, m.teams[tid])
			ms = append(ms, mem)
		}
	}
	return ts, ms, nil
}
func (m *memTeamStore) CleanupAccount(_ context.Context, _ string, _ int64) error { return nil }

type routeMux struct{ mux *http.ServeMux }

func (m routeMux) AddRoute(rt transport.Route) error {
	m.mux.Handle(rt.Method+" "+rt.Path, rt.Handle)
	return nil
}

func TestTeamsHTTPHandlers(t *testing.T) {
	st := newMemTeamStore()
	mux := http.NewServeMux()
	h := Handlers{
		Store:     st,
		Guard:     fakeGuard{p: access.Principal{AccountID: "acct-admin", UID: 1}},
		Responder: fakeResponder{},
	}
	if err := h.Register(routeMux{mux: mux}); err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/admin/teams", bytes.NewBufferString(`{"slug":"eng","name":"Engineering","kind":"department"}`)))
	if w.Code != http.StatusCreated {
		t.Fatalf("create team: %d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/admin/teams", bytes.NewBufferString(`{"slug":"eng-fe","name":"Frontend","kind":"department","parentTeamId":"team-eng"}`)))
	if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"team-eng"`) {
		t.Fatalf("create child team: %d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/api/v1/admin/teams/team-eng", nil))
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "teams.has_children") {
		t.Fatalf("expected has_children 409, got %d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/v1/admin/teams/team-eng-fe/members/acct-admin", bytes.NewBufferString(`{"role":"owner"}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("add member: %d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/teams/team-eng-fe/members", bytes.NewBufferString(`{"accountId":"acct-bob","role":"member"}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("owner add member: %d %s", w.Code, w.Body.String())
	}

	_, eff, _ := st.ResolveAccountTeams(t.Context(), "acct-bob")
	if !slices.Contains(eff, "team-eng") || !slices.Contains(eff, "team-eng-fe") {
		t.Fatalf("expected inherited ancestor team-eng, got %v", eff)
	}
}
