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
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

type recordingAudit struct {
	events []audit.Event
}

func (a *recordingAudit) Record(_ context.Context, ev audit.Event) error {
	a.events = append(a.events, ev)
	return nil
}

type permCheckingGuard struct {
	p           *access.Principal
	deniedPerms map[string]bool
}

func (g *permCheckingGuard) Optional(next func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.p) }
}
func (g *permCheckingGuard) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if g.p == nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next(w, r, *g.p)
	}
}
func (g *permCheckingGuard) RequireActiveSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return g.RequireSession(next)
}
func (g *permCheckingGuard) RequirePermission(perm string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if g.p == nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if g.deniedPerms[perm] {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next(w, r, *g.p)
	}
}

type wave6HTTPStore struct {
	api.Store
	api.AdvancedStore

	lastAdminSpaceQ string
	lastShareFilter api.AdminShareFilter
	lastRevokedID   string
	lastBulkIDs     []string
	lastImportInput api.CreateImportJobInput
	lastSpaceInput  api.CreateSpaceInput
	lastFileInput   api.CreateFileInput
	shareErr        error
	downloadErr     error
	importErr       error
}

func (s *wave6HTTPStore) AdminListSpacesFiltered(_ context.Context, query string, _ bool, _, _ int) ([]api.Space, int64, error) {
	s.lastAdminSpaceQ = query
	return []api.Space{{SpaceID: "sp-1", Slug: "core", Name: "Platform Core", DefaultSensitivityLabelID: "lbl-internal"}}, 1, nil
}

func (s *wave6HTTPStore) CreateSpace(_ context.Context, in api.CreateSpaceInput) (api.Space, error) {
	s.lastSpaceInput = in
	return api.Space{SpaceID: "sp-new", Slug: in.Slug, Name: in.Name, DefaultSensitivityLabelID: in.DefaultSensitivityLabelID}, nil
}

func (s *wave6HTTPStore) CreateFile(_ context.Context, in api.CreateFileInput) (api.Node, error) {
	s.lastFileInput = in
	return api.Node{NodeID: "n-new", SpaceID: in.SpaceID, Name: in.Name, Kind: api.NodeKindFile, SensitivityLabelID: in.SensitivityLabelID}, nil
}

func (s *wave6HTTPStore) CreateShare(_ context.Context, _ api.CreateShareInput) (api.ShareLink, string, error) {
	if s.shareErr != nil {
		return api.ShareLink{}, "", s.shareErr
	}
	return api.ShareLink{ShareID: "sh-1"}, "ks_tok", nil
}

func (s *wave6HTTPStore) CreateDownloadSession(_ context.Context, _, _ string, _ *int64, _ api.Actor) (api.DownloadSession, error) {
	if s.downloadErr != nil {
		return api.DownloadSession{}, s.downloadErr
	}
	return api.DownloadSession{NodeID: "n-1", DownloadURL: "/dl/1"}, nil
}

func (s *wave6HTTPStore) AdminListShares(_ context.Context, filter api.AdminShareFilter, _, _ int) ([]api.ShareLinkView, int64, error) {
	s.lastShareFilter = filter
	return []api.ShareLinkView{{
		ShareLink: api.ShareLink{ShareID: "sh-1", SpaceID: "sp-1", NodeID: "n-1", Mode: api.ShareModePreviewOnly, AccessScope: api.ShareScopePublic, HasPassword: true, ViewCount: 5, CreatedBy: "acc-1", CreatedAt: 1700000000000},
		SpaceName: "Platform Core",
		NodeName:  "Design.md",
		NodeKind:  api.NodeKindFile,
		Active:    true,
	}}, 1, nil
}

func (s *wave6HTTPStore) AdminRevokeShare(_ context.Context, shareID string, _ int64) error {
	s.lastRevokedID = shareID
	return nil
}

func (s *wave6HTTPStore) AdminRevokeSharesBulk(_ context.Context, shareIDs []string, _ int64) (api.BulkRevokeSharesResult, error) {
	s.lastBulkIDs = append([]string(nil), shareIDs...)
	return api.BulkRevokeSharesResult{RevokedCount: len(shareIDs) - 1, FailedIDs: []string{"missing-1"}}, nil
}

func (s *wave6HTTPStore) ListMyShares(_ context.Context, _ api.Actor, _ string, _, _ int) ([]api.ShareLinkView, int64, error) {
	return []api.ShareLinkView{{
		ShareLink: api.ShareLink{ShareID: "sh-mine", SpaceID: "sp-1", NodeID: "n-1", Mode: api.ShareModePreviewOnly, AccessScope: api.ShareScopeInternal, HasPassword: false, CreatedBy: "acc-1", CreatedAt: 1700000000000},
		SpaceName: "Platform Core",
		NodeName:  "Spec.md",
		NodeKind:  api.NodeKindFile,
		Active:    true,
	}}, 1, nil
}

func (s *wave6HTTPStore) ListSharedWithMe(_ context.Context, _ api.Actor, _, _ int) ([]api.SharedWithMeItem, int64, error) {
	return []api.SharedWithMeItem{{
		ShareID: "sh-in", SpaceID: "sp-2", SpaceName: "Design", NodeID: "n-2", NodeName: "Mockup.png", NodeKind: api.NodeKindFile,
		Mode: api.ShareModePreviewOnly, AccessScope: api.ShareScopeInternal, CreatedBy: "acc-2", LastAccessedAt: 1700000001000,
	}}, 1, nil
}

func (s *wave6HTTPStore) ListTags(_ context.Context, spaceID, _ string, _ api.Actor, _ int) ([]api.TagCount, error) {
	if spaceID != "" {
		return []api.TagCount{{Tag: "space-tag", Count: 3}}, nil
	}
	return []api.TagCount{{Tag: "global-tag", Count: 7}, {Tag: "alpha", Count: 2}}, nil
}

func (s *wave6HTTPStore) ListUserRecentNodes(_ context.Context, _ api.Actor, _ string, _ int) ([]api.UserRecentNode, error) {
	return []api.UserRecentNode{{
		SpaceID: "sp-1", SpaceName: "Platform Core", NodeID: "n-1", NodeName: "README.md", NodeKind: api.NodeKindFile,
		MIMEType: "text/markdown", Path: "/README.md", Action: api.RecentActionView, AccessedAt: 1700000002000, UpdatedAt: 1700000001000,
	}}, nil
}

func (s *wave6HTTPStore) RecordUserRecentNode(_ context.Context, spaceID, nodeID, action string, _ api.Actor, now int64) (api.UserRecentNode, error) {
	return api.UserRecentNode{
		SpaceID: spaceID, SpaceName: "Platform Core", NodeID: nodeID, NodeName: "README.md", NodeKind: api.NodeKindFile,
		MIMEType: "text/markdown", Path: "/README.md", Action: action, AccessedAt: now, UpdatedAt: now,
	}, nil
}

func (s *wave6HTTPStore) ListRecentActivity(_ context.Context, _ api.Actor, _ int) ([]api.RecentActivityItem, error) {
	return []api.RecentActivityItem{{
		SpaceID: "sp-1", SpaceName: "Platform Core", RevisionNo: 9, ActorAccountID: "acc-1",
		Source: api.SourceWebEdit, Summary: "Edited doc", NodeID: "n-1", NodeName: "Spec.md", Op: "edit",
	}}, nil
}

func (s *wave6HTTPStore) CreateImportJob(_ context.Context, in api.CreateImportJobInput) (api.ImportJob, error) {
	if s.importErr != nil {
		return api.ImportJob{}, s.importErr
	}
	s.lastImportInput = in
	return api.ImportJob{
		ImportID: "imp-1", SpaceID: in.SpaceID, ParentID: in.ParentID, Format: in.Format,
		SourceBlobHash: in.BlobHash, SourceFilename: in.Filename, ConflictPolicy: api.ImportConflictRename,
		ActorAccountID: in.Actor.AccountID, Status: api.ImportStatusQueued, Stage: "queued", JobID: "job-1", CreatedAt: in.Now, UpdatedAt: in.Now,
	}, nil
}

func (s *wave6HTTPStore) ListImportJobs(_ context.Context, spaceID string, _ api.Actor, _, _ int) ([]api.ImportJob, int64, error) {
	return []api.ImportJob{{ImportID: "imp-1", SpaceID: spaceID, Format: api.ImportFormatNotion, Status: api.ImportStatusRunning, ProgressPct: 45, Stage: "creating_docs"}}, 1, nil
}

func (s *wave6HTTPStore) GetImportJob(_ context.Context, spaceID, importID string, _ api.Actor) (api.ImportJob, error) {
	return api.ImportJob{
		ImportID: importID, SpaceID: spaceID, Format: api.ImportFormatConfluence, Status: api.ImportStatusSucceeded,
		ProgressPct: 100, Stage: "completed", Report: api.ImportJobReport{TotalFiles: 5, CreatedDocs: 4, CreatedAssets: 1, RewrittenLinks: 3},
	}, nil
}

func (s *wave6HTTPStore) CancelImportJob(_ context.Context, spaceID, importID string, _ api.Actor, _ int64) (api.ImportJob, error) {
	return api.ImportJob{ImportID: importID, SpaceID: spaceID, Status: api.ImportStatusCanceled, Stage: "canceled"}, nil
}

func TestWave6HTTPHandlersGovernanceViewsSensitivityAndImports(t *testing.T) {
	st := &wave6HTTPStore{}
	p := access.Principal{AccountID: "acc-1", UID: 10}
	g := &permCheckingGuard{p: &p, deniedPerms: map[string]bool{}}
	aud := &recordingAudit{}
	mux := http.NewServeMux()
	h := Handlers{
		Store:        st,
		PermCheck:    stubPermCheck{allowed: map[string]bool{"spaces.create": true}},
		Guard:        g,
		Responder:    stubResponder{},
		Audit:        aud,
		ProfileCards: stubCards{},
	}
	if err := h.Register(stubRouteMux{mux: mux}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	// 1. GET /api/v1/admin/spaces?q=platform&page=1&pageSize=20
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/spaces?q=platform&page=1&pageSize=20", nil))
	if w.Code != http.StatusOK || st.lastAdminSpaceQ != "platform" || !strings.Contains(w.Body.String(), `"defaultSensitivityLabelId":"lbl-internal"`) {
		t.Fatalf("adminListSpaces failed: code=%d q=%q body=%s", w.Code, st.lastAdminSpaceQ, w.Body.String())
	}

	// 2. GET /api/v1/admin/shares with full governance query params + permission check
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/shares?spaceId=sp-1&createdBy=acc-1&accessScope=public&status=active&hasPassword=true&expiresBefore=2026-12-31T00:00:00Z&minViews=3&q=design&page=1&pageSize=20", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"spaceName":"Platform Core"`) || !strings.Contains(w.Body.String(), `"active":true`) {
		t.Fatalf("adminListShares failed: code=%d body=%s", w.Code, w.Body.String())
	}
	if st.lastShareFilter.HasPassword == nil || !*st.lastShareFilter.HasPassword || st.lastShareFilter.MinViews != 3 || st.lastShareFilter.ExpiresBefore == 0 {
		t.Fatalf("adminListShares filter parse mismatch: %+v", st.lastShareFilter)
	}
	g.deniedPerms["admin.spaces.read"] = true
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/shares", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without admin.spaces.read, got %d", w.Code)
	}
	g.deniedPerms["admin.spaces.read"] = false

	// 3. DELETE /api/v1/admin/shares/{shareId} & POST /api/v1/admin/shares/revoke-bulk + audit events
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/api/v1/admin/shares/sh-99", nil))
	if w.Code != http.StatusNoContent || st.lastRevokedID != "sh-99" {
		t.Fatalf("adminRevokeShare failed: code=%d id=%q", w.Code, st.lastRevokedID)
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/admin/shares/revoke-bulk", bytes.NewBufferString(`{"shareIds":["sh-1","sh-2","missing-1"]}`)))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"revokedCount":2`) || !strings.Contains(w.Body.String(), `"missing-1"`) {
		t.Fatalf("adminRevokeSharesBulk failed: code=%d body=%s", w.Code, w.Body.String())
	}

	// 4. Personal views: /me/shares, /me/shared-with-me, /spaces/{id}/tags, /tags, /me/recent, /me/activity
	for _, tc := range []struct {
		method, url, body, want string
	}{
		{http.MethodGet, "/api/v1/me/shares?page=1&pageSize=10", "", `"sh-mine"`},
		{http.MethodGet, "/api/v1/me/shared-with-me?page=1&pageSize=10", "", `"Mockup.png"`},
		{http.MethodGet, "/api/v1/spaces/sp-1/tags?q=sp", "", `"space-tag"`},
		{http.MethodGet, "/api/v1/tags?q=gl", "", `"global-tag"`},
		{http.MethodGet, "/api/v1/me/recent?limit=10", "", `"README.md"`},
		{http.MethodPost, "/api/v1/me/recent", `{"spaceId":"sp-1","nodeId":"n-1","action":"edit"}`, `"action":"edit"`},
		{http.MethodGet, "/api/v1/me/activity?limit=5", "", `"nodeName":"Spec.md"`},
	} {
		w = httptest.NewRecorder()
		var reqBody *bytes.Buffer
		if tc.body != "" {
			reqBody = bytes.NewBufferString(tc.body)
		} else {
			reqBody = bytes.NewBuffer(nil)
		}
		mux.ServeHTTP(w, httptest.NewRequest(tc.method, tc.url, reqBody))
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), tc.want) {
			t.Fatalf("%s %s failed: code=%d want=%q body=%s", tc.method, tc.url, w.Code, tc.want, w.Body.String())
		}
	}

	// 5. Sensitivity label fields on CreateSpace & CreateFile + 403 error code mappings
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/spaces", bytes.NewBufferString(`{"name":"Sec","slug":"sec","defaultSensitivityLabelId":"lbl-top"}`)))
	if w.Code != http.StatusCreated || st.lastSpaceInput.DefaultSensitivityLabelID != "lbl-top" {
		t.Fatalf("createSpace sensitivity failed: code=%d in=%+v body=%s", w.Code, st.lastSpaceInput, w.Body.String())
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/spaces/sp-1/files", bytes.NewBufferString(`{"name":"a.md","blobHash":"abc","sensitivityLabelId":"lbl-secret"}`)))
	if w.Code != http.StatusCreated || st.lastFileInput.SensitivityLabelID != "lbl-secret" || !strings.Contains(w.Body.String(), `"sensitivityLabelId":"lbl-secret"`) {
		t.Fatalf("createFile sensitivity failed: code=%d in=%+v body=%s", w.Code, st.lastFileInput, w.Body.String())
	}
	for _, errCase := range []struct {
		err  error
		code string
	}{
		{api.ErrSensitivityShareForbidden, "spaces.sensitivity_share_forbidden"},
		{api.ErrSensitivityPublicShareForbidden, "spaces.sensitivity_public_share_forbidden"},
	} {
		st.shareErr = errCase.err
		w = httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/spaces/sp-1/shares", bytes.NewBufferString(`{"nodeId":"n-1","accessScope":"public"}`)))
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), errCase.code) {
			t.Fatalf("expected 403 %s, got %d %s", errCase.code, w.Code, w.Body.String())
		}
	}
	st.shareErr = nil
	st.downloadErr = api.ErrSensitivityDownloadDisabled
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/spaces/sp-1/nodes/n-1/download-session", bytes.NewBufferString(`{}`)))
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "spaces.sensitivity_download_disabled") {
		t.Fatalf("expected 403 spaces.sensitivity_download_disabled, got %d %s", w.Code, w.Body.String())
	}
	st.downloadErr = nil

	// 6. Async KB Import endpoints (202 Accepted, list, get, cancel, import_disabled 403)
	st.importErr = api.ErrImportDisabled
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/spaces/sp-1/imports", bytes.NewBufferString(`{"format":"notion","blobHash":"deadbeef","filename":"export.zip"}`)))
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "spaces.import_disabled") {
		t.Fatalf("expected 403 spaces.import_disabled, got %d %s", w.Code, w.Body.String())
	}
	st.importErr = nil

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/spaces/sp-1/imports", bytes.NewBufferString(`{"format":"notion","blobHash":"deadbeef","filename":"export.zip","conflictPolicy":"rename"}`)))
	if w.Code != http.StatusAccepted || st.lastImportInput.Format != "notion" || !strings.Contains(w.Body.String(), `"importId":"imp-1"`) {
		t.Fatalf("createSpaceImport expected 202 Accepted, got %d %s", w.Code, w.Body.String())
	}
	var env map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil || env["data"] == nil {
		t.Fatalf("expected valid JSON envelope on 202 Accepted, got %s err=%v", w.Body.String(), err)
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/spaces/sp-1/imports?page=1&pageSize=20", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"progressPct":45`) {
		t.Fatalf("listSpaceImports failed: code=%d body=%s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/spaces/sp-1/imports/imp-1", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"rewrittenLinks":3`) {
		t.Fatalf("getSpaceImport failed: code=%d body=%s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/spaces/sp-1/imports/imp-1/cancel", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"canceled"`) {
		t.Fatalf("cancelSpaceImport failed: code=%d body=%s", w.Code, w.Body.String())
	}

	// Verify all 4 new audit actions were emitted!
	actions := make(map[string]bool)
	for _, ev := range aud.events {
		actions[ev.Action.String()] = true
	}
	for _, want := range []string{"spaces.admin.share.revoke", "spaces.admin.share.revoke_bulk", "spaces.import.create", "spaces.import.cancel"} {
		if !actions[want] {
			t.Fatalf("expected audit action %q emitted, got %+v", want, actions)
		}
	}
}

type stubPermCheck struct {
	allowed map[string]bool
}

func (s stubPermCheck) AllowedPermission(_ context.Context, _ access.Principal, permission string) (bool, error) {
	return s.allowed[permission], nil
}

func TestCreateSpaceRBACGating(t *testing.T) {
	p := access.Principal{AccountID: "acc-regular", UID: 42}
	newMux := func(perms map[string]bool) (*http.ServeMux, *wave6HTTPStore) {
		st := &wave6HTTPStore{}
		g := &permCheckingGuard{p: &p, deniedPerms: map[string]bool{}}
		mux := http.NewServeMux()
		h := Handlers{
			Store:        st,
			PermCheck:    stubPermCheck{allowed: perms},
			Guard:        g,
			Responder:    stubResponder{},
			Audit:        &recordingAudit{},
			ProfileCards: stubCards{},
		}
		if err := h.Register(stubRouteMux{mux: mux}); err != nil {
			t.Fatalf("Register: %v", err)
		}
		return mux, st
	}

	// 1. Regular user without spaces.create or admin.spaces.write is rejected with 403 spaces.create_forbidden.
	muxDenied, _ := newMux(map[string]bool{})
	w := httptest.NewRecorder()
	muxDenied.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/spaces", bytes.NewBufferString(`{"name":"Team","slug":"team"}`)))
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "spaces.create_forbidden") {
		t.Fatalf("expected 403 spaces.create_forbidden for regular user, got %d %s", w.Code, w.Body.String())
	}

	// 2. User with spaces.create succeeds without bypassing per-user quota.
	muxCreator, stCreator := newMux(map[string]bool{"spaces.create": true})
	w = httptest.NewRecorder()
	muxCreator.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/spaces", bytes.NewBufferString(`{"name":"Team","slug":"team"}`)))
	if w.Code != http.StatusCreated || stCreator.lastSpaceInput.BypassUserQuota {
		t.Fatalf("expected 201 with BypassUserQuota=false, got %d bypass=%v body=%s", w.Code, stCreator.lastSpaceInput.BypassUserQuota, w.Body.String())
	}

	// 3. Admin with admin.spaces.write succeeds and bypasses per-user quota.
	muxAdmin, stAdmin := newMux(map[string]bool{"admin.spaces.write": true})
	w = httptest.NewRecorder()
	muxAdmin.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/spaces", bytes.NewBufferString(`{"name":"AdminSp","slug":"admin-sp"}`)))
	if w.Code != http.StatusCreated || !stAdmin.lastSpaceInput.BypassUserQuota {
		t.Fatalf("expected 201 with BypassUserQuota=true for admin.spaces.write, got %d bypass=%v", w.Code, stAdmin.lastSpaceInput.BypassUserQuota)
	}
}
