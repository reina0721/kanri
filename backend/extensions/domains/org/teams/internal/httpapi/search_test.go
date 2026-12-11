package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/api"
	"github.com/reina0721/kanri/backend/extensions/domains/org/teams/internal/store"
	"go.yaml.in/yaml/v3"
)

func TestTeamsRemoteSearchPaginationAndManifestParity(t *testing.T) {
	ctx := t.Context()
	ds := memstore.New("teams")
	st, err := store.New(memstore.NewRouter(ds, nil).For(store.OwnerID), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	eng, err := st.CreateTeam(ctx, api.CreateTeamInput{Slug: "eng-core", Name: "Core Engineering", Description: "Backend platform systems", Kind: api.KindDepartment, ActorID: "admin", Now: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTeam(ctx, api.CreateTeamInput{Slug: "design-ux", Name: "Design Studio", Description: "Product UX research", Kind: api.KindDepartment, ActorID: "admin", Now: 1001}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTeam(ctx, api.CreateTeamInput{Slug: "eng-qa", Name: "Quality Assurance", Description: "Core reliability testing", Kind: api.KindGroup, ActorID: "admin", Now: 1002}); err != nil {
		t.Fatal(err)
	}

	if _, err := st.UpsertMember(ctx, eng.TeamID, "acc-alice-001", api.RoleOwner, "admin", 2000); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertMember(ctx, eng.TeamID, "acc-bob-002", api.RoleManager, "admin", 2001); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertMember(ctx, eng.TeamID, "acc-charlie-003", api.RoleMember, "admin", 2002); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	h := Handlers{
		Store:     st,
		Guard:     fakeGuard{p: access.Principal{AccountID: "admin", UID: 1}},
		Responder: fakeResponder{},
	}
	if err := h.Register(routeMux{mux: mux}); err != nil {
		t.Fatal(err)
	}

	// Search teams by slug substring ("eng") with pageSize=1 pagination.
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/teams?q=ENG&page=1&pageSize=1", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("list teams ?q= failed: %d %s", w.Code, w.Body.String())
	}
	var teamsEnv transport.Envelope[[]teamDTO]
	if err := json.Unmarshal(w.Body.Bytes(), &teamsEnv); err != nil {
		t.Fatal(err)
	}
	if len(teamsEnv.Data) != 1 || teamsEnv.Meta == nil || teamsEnv.Meta.Page == nil || teamsEnv.Meta.Page.Total != 2 || !teamsEnv.Meta.Page.HasMore {
		t.Fatalf("unexpected teams ?q=eng page 1: data=%+v meta=%+v", teamsEnv.Data, teamsEnv.Meta)
	}

	// Search teams by description ("UX") returns only Design Studio.
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/teams?q=ux", nil))
	teamsEnv = transport.Envelope[[]teamDTO]{}
	if err := json.Unmarshal(w.Body.Bytes(), &teamsEnv); err != nil {
		t.Fatal(err)
	}
	if len(teamsEnv.Data) != 1 || teamsEnv.Data[0].Slug != "design-ux" {
		t.Fatalf("expected only design-ux, got %+v", teamsEnv.Data)
	}

	// Search team members by accountId substring ("bob") and by role ("owner").
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/teams/"+eng.TeamID+"/members?q=BOB&page=1&pageSize=10", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("list members ?q= failed: %d %s", w.Code, w.Body.String())
	}
	var membersEnv transport.Envelope[[]memberDTO]
	if err := json.Unmarshal(w.Body.Bytes(), &membersEnv); err != nil {
		t.Fatal(err)
	}
	if len(membersEnv.Data) != 1 || membersEnv.Data[0].AccountID != "acc-bob-002" || membersEnv.Meta.Page.Total != 1 {
		t.Fatalf("unexpected members ?q=bob: data=%+v meta=%+v", membersEnv.Data, membersEnv.Meta)
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/teams/"+eng.TeamID+"/members?q=owner", nil))
	membersEnv = transport.Envelope[[]memberDTO]{}
	if err := json.Unmarshal(w.Body.Bytes(), &membersEnv); err != nil {
		t.Fatal(err)
	}
	if len(membersEnv.Data) != 1 || membersEnv.Data[0].AccountID != "acc-alice-001" {
		t.Fatalf("unexpected members ?q=owner: %+v", membersEnv.Data)
	}

	// Manifest <-> OpenAPI 1:1 route parity check.
	manifestRaw, err := os.ReadFile("../../extension.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Units []struct {
			Contributes []struct {
				Slot string   `json:"slot"`
				IDs  []string `json:"ids"`
			} `json:"contributes"`
		} `json:"units"`
	}
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		t.Fatal(err)
	}
	declared := map[string]bool{}
	for _, u := range manifest.Units {
		for _, c := range u.Contributes {
			if c.Slot == "transport.http.routes" {
				for _, id := range c.IDs {
					declared[id] = true
				}
			}
		}
	}
	openapiRaw, err := os.ReadFile("../../openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(openapiRaw, &doc); err != nil {
		t.Fatal(err)
	}
	documented := map[string]bool{}
	for p, methods := range doc.Paths {
		for method := range methods {
			documented[strings.ToUpper(method)+" "+p] = true
		}
	}
	for id := range declared {
		if !documented[id] {
			t.Errorf("declared route %q missing from teams/openapi.yaml", id)
		}
	}
	for id := range documented {
		if !declared[id] {
			t.Errorf("teams/openapi.yaml route %q missing from teams/extension.json", id)
		}
	}
}
