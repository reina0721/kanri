package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

type govTeamsStub struct {
	summaries map[string]TeamSummary
	ctxByAcc  map[string]AccountOrgContext
}

func (g govTeamsStub) BatchTeamSummaries(_ context.Context, ids []string) (map[string]TeamSummary, error) {
	out := make(map[string]TeamSummary, len(ids))
	for _, id := range ids {
		if sm, ok := g.summaries[id]; ok {
			out[id] = sm
		}
	}
	return out, nil
}
func (g govTeamsStub) ResolveAccountOrgContext(_ context.Context, accountID string) (AccountOrgContext, error) {
	return g.ctxByAcc[accountID], nil
}

type govProfilesStub struct {
	cards map[string]ProfileCard
}

func (g govProfilesStub) BatchByAccountIDs(_ context.Context, ids []string) (map[string]ProfileCard, error) {
	out := make(map[string]ProfileCard, len(ids))
	for _, id := range ids {
		if c, ok := g.cards[id]; ok {
			out[id] = c
		}
	}
	return out, nil
}

type govAccountsStub struct {
	accs map[string]AccountSummary
}

func (g govAccountsStub) ByAccountID(_ context.Context, id string) (AccountSummary, bool, error) {
	a, ok := g.accs[id]
	return a, ok, nil
}

type govRuntimeCfgStub struct {
	raw map[string][]byte
}

func (g *govRuntimeCfgStub) GetRaw(_ context.Context, ns string) ([]byte, int64, bool, error) {
	v, ok := g.raw[ns]
	return v, 1, ok, nil
}

type govPermDenyAll struct{}

func (govPermDenyAll) AllowedPermission(context.Context, access.Principal, string) (bool, error) {
	return false, nil
}

type govStoreStub struct {
	wave6HTTPStore
}

func (s *govStoreStub) CreateSpace(_ context.Context, in api.CreateSpaceInput) (api.Space, error) {
	s.lastSpaceInput = in
	return api.Space{
		SpaceID:        "sp-created",
		Slug:           in.Slug,
		Name:           in.Name,
		OwnerAccountID: in.Actor.AccountID,
		OwnerTeamID:    in.OwnerTeamID,
	}, nil
}

type govMux struct{ mux *http.ServeMux }

func (m govMux) AddRoute(rt transport.Route) error {
	m.mux.Handle(rt.Method+" "+rt.Path, rt.Handle)
	return nil
}

func TestSpaceCreatePolicyOwnerTeamGuardAndHydration(t *testing.T) {
	st := &govStoreStub{}
	rcfg := &govRuntimeCfgStub{raw: map[string][]byte{}}
	teams := govTeamsStub{
		summaries: map[string]TeamSummary{
			"t-audit": {TeamID: "t-audit", Name: "监督部", Kind: "department"},
			"t-biz-1": {TeamID: "t-biz-1", Name: "业务部-1部", Kind: "department"},
		},
		ctxByAcc: map[string]AccountOrgContext{
			"acc-allen": {
				DirectTeams:    []TeamMembershipEntry{{TeamID: "t-audit", TeamName: "监督部", Role: "owner"}},
				ManagedTeamIDs: []string{"t-audit"},
			},
			"acc-blocked": {
				DirectTeams:    []TeamMembershipEntry{{TeamID: "t-audit", TeamName: "监督部", Role: "owner"}},
				ManagedTeamIDs: []string{"t-audit"},
				OrgCeilings:    []OrgCeilingEntry{{TeamID: "t-audit", DeniedPermissions: []string{"spaces.create"}}},
			},
			"acc-member": {
				DirectTeams: []TeamMembershipEntry{{TeamID: "t-biz-1", TeamName: "业务部-1部", Role: "member"}},
			},
		},
	}
	profiles := govProfilesStub{
		cards: map[string]ProfileCard{
			"acc-allen": {AccountID: "acc-allen", Username: "allen", Nickname: "Allen"},
		},
	}
	accs := govAccountsStub{
		accs: map[string]AccountSummary{
			"acc-allen": {AccountID: "acc-allen", UID: 23, Email: "allen@example.com"},
		},
	}

	guard := &permCheckingGuard{p: &access.Principal{AccountID: "acc-allen", UID: 23}}
	mux := http.NewServeMux()
	h := Handlers{
		Store:        st,
		PermCheck:    govPermDenyAll{},
		Guard:        guard,
		Responder:    stubResponder{},
		Teams:        teams,
		ProfileCards: profiles,
		Accounts:     accs,
		RuntimeCfg:   rcfg,
	}
	if err := h.Register(govMux{mux: mux}); err != nil {
		t.Fatalf("register: %v", err)
	}

	// 1. Department owner gets canCreateSpace=true + managedTeams=[t-audit] out of the box.
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/spaces/create-policy", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("create-policy status=%d body=%s", w.Code, w.Body.String())
	}
	var env struct {
		Data spaceCreatePolicyDTO `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode create-policy: %v", err)
	}
	if !env.Data.CanCreateSpace || len(env.Data.ManagedTeams) != 1 || env.Data.ManagedTeams[0].TeamID != "t-audit" {
		t.Fatalf("unexpected create-policy for Allen: %+v", env.Data)
	}

	// 2. Allen can create a space assigned to his managed department t-audit, hydrated with names!
	w = httptest.NewRecorder()
	body := `{"slug":"audit-hub","name":"合规审计库","ownerTeamId":"t-audit","ownerTeamMemberPreset":"editor"}`
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/spaces", bytes.NewBufferString(body)))
	if w.Code != http.StatusCreated {
		t.Fatalf("create managed space status=%d body=%s", w.Code, w.Body.String())
	}
	var createdEnv struct {
		Data spaceDTO `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &createdEnv); err != nil {
		t.Fatalf("decode created space: %v", err)
	}
	if createdEnv.Data.OwnerTeamName != "监督部" || createdEnv.Data.OwnerAccountName != "Allen" || createdEnv.Data.OwnerAccountUsername != "allen" {
		t.Fatalf("expected hydrated names, got %+v", createdEnv.Data)
	}
	if st.lastSpaceInput.OwnerTeamMemberPreset != "editor" {
		t.Fatalf("expected OwnerTeamMemberPreset forwarded, got %q", st.lastSpaceInput.OwnerTeamMemberPreset)
	}

	// 3. Allen CANNOT assign ownerTeamId to an unrelated peer team t-biz-1 -> 403!
	w = httptest.NewRecorder()
	hijack := `{"slug":"biz-hijack","name":"越权空间","ownerTeamId":"t-biz-1"}`
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/spaces", bytes.NewBufferString(hijack)))
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on unauthorized ownerTeamId, got %d body=%s", w.Code, w.Body.String())
	}

	// 4. Org SCP ceiling denying spaces.create blocks department owner.
	guard.p = &access.Principal{AccountID: "acc-blocked", UID: 24}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/spaces/create-policy", nil))
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode blocked policy: %v", err)
	}
	if env.Data.CanCreateSpace {
		t.Fatalf("expected Org SCP to block canCreateSpace")
	}

	// 5. Regular team member (not owner) gets canCreateSpace=false.
	guard.p = &access.Principal{AccountID: "acc-member", UID: 25}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/spaces/create-policy", nil))
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode member policy: %v", err)
	}
	if env.Data.CanCreateSpace {
		t.Fatalf("expected regular member to have canCreateSpace=false")
	}

	// 6. Hot-toggling allowTeamOwnersCreateSpaces=false disables owner auto-creation.
	guard.p = &access.Principal{AccountID: "acc-allen", UID: 23}
	rcfg.raw["library.spaces"] = []byte(`{"allowTeamOwnersCreateSpaces":false}`)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/spaces/create-policy", nil))
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode disabled policy: %v", err)
	}
	if env.Data.CanCreateSpace {
		t.Fatalf("expected allowTeamOwnersCreateSpaces=false to disable owner creation")
	}
}
