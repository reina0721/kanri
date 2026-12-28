package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

type stubGuard struct {
	p *access.Principal
}

func (g *stubGuard) Optional(next func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.p) }
}
func (g *stubGuard) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if g.p == nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next(w, r, *g.p)
	}
}
func (g *stubGuard) RequireActiveSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return g.RequireSession(next)
}
func (g *stubGuard) RequirePermission(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return g.RequireSession(next)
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
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{Error: transport.ErrorBody{Code: spec.Code, Message: spec.Message}})
}
func (stubResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

type stubRouteMux struct{ mux *http.ServeMux }

func (m stubRouteMux) AddRoute(rt transport.Route) error {
	m.mux.Handle(rt.Method+" "+rt.Path, rt.Handle)
	return nil
}

type stubCards struct{}

func (stubCards) BatchByAccountIDs(_ context.Context, ids []string) (map[string]ProfileCard, error) {
	out := map[string]ProfileCard{}
	for _, id := range ids {
		if id == "acc-1" {
			out[id] = ProfileCard{AccountID: id, UID: 10, Username: "alice", Nickname: "Alice Lin"}
		}
	}
	return out, nil
}

type stubStore struct {
	api.Store
	lastActor api.Actor
	publicErr error
}

func (s *stubStore) CreateShare(_ context.Context, in api.CreateShareInput) (api.ShareLink, string, error) {
	s.lastActor = in.Actor
	if s.publicErr != nil && in.AccessScope == api.ShareScopePublic {
		return api.ShareLink{}, "", s.publicErr
	}
	return api.ShareLink{ShareID: "sh-1", SpaceID: in.SpaceID, NodeID: in.NodeID, Mode: in.Mode, AccessScope: in.AccessScope}, "ks_tok", nil
}

func (s *stubStore) PeekShare(_ context.Context, rawToken, authAccountID string, _ int64) (api.ShareInfo, error) {
	if rawToken == "ks_internal" {
		return api.ShareInfo{ShareID: "sh-int", AccessScope: api.ShareScopeInternal, Mode: api.ShareModePreviewOnly, RequiresAuth: authAccountID == "", RequiresPassword: false}, nil
	}
	return api.ShareInfo{ShareID: "sh-1", AccessScope: api.ShareScopePublic, Mode: api.ShareModePreviewOnly, Kind: api.NodeKindFolder, Name: "Shared Docs"}, nil
}

func (s *stubStore) ListShareTree(_ context.Context, _, _, _ string, _ api.Actor, _ int64, _, _ int) ([]api.ShareNodeItem, int64, error) {
	return []api.ShareNodeItem{{NodeID: "n-child", ParentID: "n-root", Name: "Spec.pdf", Kind: api.NodeKindFile, SizeBytes: 1024}}, 1, nil
}

func (s *stubStore) AccessShareNode(_ context.Context, _, _, nodeID string, actor api.Actor, _ int64) (api.ShareAccessResult, error) {
	s.lastActor = actor
	if nodeID == "n-outside" {
		return api.ShareAccessResult{}, api.ErrNotFound
	}
	return api.ShareAccessResult{
		ShareID:          "sh-1",
		NodeID:           nodeID,
		Name:             "Spec.pdf",
		Kind:             api.NodeKindFile,
		Mode:             api.ShareModePreviewOnly,
		PreviewURL:       "/api/v1/storage/preview/tok",
		WatermarkEnabled: true,
		WatermarkText:    "Alice Lin",
	}, nil
}

func (s *stubStore) ListRecentActivity(_ context.Context, actor api.Actor, _ int) ([]api.RecentActivityItem, error) {
	s.lastActor = actor
	return []api.RecentActivityItem{{SpaceID: "sp-1", SpaceName: "Engineering", RevisionNo: 4, ActorAccountID: "acc-1", Source: api.SourceWebEdit, Summary: "Updated README.md"}}, nil
}

func (s *stubStore) GetSpace(_ context.Context, spaceID string, actor api.Actor) (api.Space, error) {
	s.lastActor = actor
	return api.Space{
		SpaceID:     spaceID,
		Slug:        "eng",
		Name:        "Engineering",
		FileCount:   7,
		FolderCount: 3,
	}, nil
}

func (s *stubStore) GetSpaceUsage(_ context.Context, spaceID string, actor api.Actor) (api.SpaceUsage, error) {
	s.lastActor = actor
	return api.SpaceUsage{
		SpaceID:             spaceID,
		Slug:                "eng",
		Name:                "Engineering",
		LogicalUsedBytes:    2048,
		TrashUsedBytes:      512,
		TotalLogicalBytes:   2560,
		EffectiveQuotaBytes: 10240,
		QuotaWarningPercent: 80,
		UsagePercent:        25,
		FileCount:           7,
		FolderCount:         3,
	}, nil
}

func TestPortalEnhancementsHandlers(t *testing.T) {
	st := &stubStore{publicErr: api.ErrPublicSharesDisabled}
	p := access.Principal{AccountID: "acc-1", UID: 10}
	g := &stubGuard{p: &p}
	mux := http.NewServeMux()
	h := Handlers{
		Store:        st,
		Guard:        g,
		Responder:    stubResponder{},
		ProfileCards: stubCards{},
	}
	if err := h.Register(stubRouteMux{mux: mux}); err != nil {
		t.Fatal(err)
	}

	// 1. DeletedBy is preserved in nodeDTO for active (non-traverseOnly) nodes.
	dto := toNodeDTO(api.Node{NodeID: "n-1", Name: "doc.md", DeletedBy: "acc-deleter"})
	if dto.DeletedBy != "acc-deleter" {
		t.Fatalf("expected deletedBy in nodeDTO, got %q", dto.DeletedBy)
	}

	// 2. Public share rejected when policy disables it, and DisplayName resolved via ProfileCards.
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/spaces/sp-1/shares", bytes.NewBufferString(`{"nodeId":"n-1","accessScope":"public"}`)))
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "spaces.public_shares_disabled") {
		t.Fatalf("expected 403 spaces.public_shares_disabled, got %d %s", w.Code, w.Body.String())
	}
	if st.lastActor.DisplayName != "Alice Lin" {
		t.Fatalf("expected ProfileCards DisplayName 'Alice Lin', got %q", st.lastActor.DisplayName)
	}

	// 3. PeekShare distinguishes internal auth requirement without leaking name.
	g.p = nil
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/shares/ks_internal", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"requiresAuth":true`) {
		t.Fatalf("peekShare failed: %d %s", w.Code, w.Body.String())
	}

	// 4. Folder share tree browsing and child file access + negative subtree escape test.
	g.p = &p
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/shares/ks_pub/tree", bytes.NewBufferString(`{}`)))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"Spec.pdf"`) {
		t.Fatalf("listShareTree failed: %d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/shares/ks_pub/nodes/n-child/access", bytes.NewBufferString(`{}`)))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"watermarkText":"Alice Lin"`) {
		t.Fatalf("accessShareNode failed: %d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/shares/ks_pub/nodes/n-outside/access", bytes.NewBufferString(`{}`)))
	if w.Code != http.StatusNotFound {
		t.Fatalf("negative control: outside node must return 404, got %d", w.Code)
	}

	// 5. Recent workbench activity endpoint.
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/me/activity?limit=10", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"spaceName":"Engineering"`) {
		t.Fatalf("listMyActivity failed: %d %s", w.Code, w.Body.String())
	}

	// 6. GetSpace and GetSpaceUsage serialize fileCount and folderCount.
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/spaces/sp-1", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("getSpace failed: %d %s", w.Code, w.Body.String())
	}
	var spaceResp struct {
		Data struct {
			SpaceID     string `json:"spaceId"`
			FileCount   int64  `json:"fileCount"`
			FolderCount int64  `json:"folderCount"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &spaceResp); err != nil {
		t.Fatalf("decode getSpace: %v", err)
	}
	if spaceResp.Data.SpaceID != "sp-1" || spaceResp.Data.FileCount != 7 || spaceResp.Data.FolderCount != 3 {
		t.Fatalf("unexpected getSpace counts: %+v", spaceResp.Data)
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/spaces/sp-1/usage", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("getSpaceUsage failed: %d %s", w.Code, w.Body.String())
	}
	var usageResp struct {
		Data struct {
			SpaceID           string `json:"spaceId"`
			LogicalUsedBytes  int64  `json:"logicalUsedBytes"`
			TotalLogicalBytes int64  `json:"totalLogicalBytes"`
			FileCount         int64  `json:"fileCount"`
			FolderCount       int64  `json:"folderCount"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &usageResp); err != nil {
		t.Fatalf("decode getSpaceUsage: %v", err)
	}
	if usageResp.Data.SpaceID != "sp-1" || usageResp.Data.LogicalUsedBytes != 2048 || usageResp.Data.TotalLogicalBytes != 2560 || usageResp.Data.FileCount != 7 || usageResp.Data.FolderCount != 3 {
		t.Fatalf("unexpected getSpaceUsage payload: %+v", usageResp.Data)
	}
}
