package compat_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/tests/compat/fixtures"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
)

type apiClient struct {
	t       *testing.T
	baseURL string
	http    *http.Client
	bearer  string
}

func newAPIClient(t *testing.T, srv *fixtures.Server) *apiClient {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	baseTransport := srv.Client().Transport
	return &apiClient{
		t:       t,
		baseURL: srv.URL,
		http:    &http.Client{Transport: baseTransport, Jar: jar, Timeout: srv.Client().Timeout},
	}
}

func newPATClient(t *testing.T, srv *fixtures.Server, token string) *apiClient {
	t.Helper()
	return &apiClient{
		t:       t,
		baseURL: srv.URL,
		http:    &http.Client{Transport: srv.Client().Transport, Timeout: srv.Client().Timeout},
		bearer:  token,
	}
}

func (c *apiClient) doJSON(method, path string, body any, headers map[string]string) (int, []byte, http.Header) {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(c.t.Context(), method, c.baseURL+path, r)
	if err != nil {
		c.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	// Mutating cookie requests require matching Origin header (CSRF guard).
	if method != http.MethodGet && method != http.MethodHead && c.bearer == "" {
		req.Header.Set("Origin", c.baseURL)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s failed: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	return resp.StatusCode, data, resp.Header
}

func (c *apiClient) mustJSON(wantStatus int, method, path string, body any, headers map[string]string) map[string]any {
	c.t.Helper()
	status, raw, _ := c.doJSON(method, path, body, headers)
	if status != wantStatus {
		c.t.Fatalf("%s %s: status=%d, want=%d, body=%s", method, path, status, wantStatus, string(raw))
	}
	var out map[string]any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			c.t.Fatalf("%s %s: decode JSON failed (%v): %s", method, path, err, string(raw))
		}
	}
	return out
}

func mustDataMap(t *testing.T, env map[string]any) map[string]any {
	t.Helper()
	m, ok := env["data"].(map[string]any)
	if !ok {
		t.Fatalf("expected object in data, got %T (%v)", env["data"], env)
	}
	return m
}

func mustDataSlice(t *testing.T, env map[string]any) []any {
	t.Helper()
	s, ok := env["data"].([]any)
	if !ok {
		t.Fatalf("expected array in data, got %T (%v)", env["data"], env)
	}
	return s
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// TestKanriEndToEndKnowledgeSpaceACLAndDesktopSync exercises the complete Kanri backend
// end-to-end against a real MongoDB 8.0 replica set over HTTPS:
//   - First-run admin bootstrap & employee provisioning
//   - Hierarchical departments & teams
//   - Spaces, folders, files, Windows filename safety, case-insensitive collision protection
//   - Fine-grained ACL matrix (hidden 404, online_viewer preview-only vs download isolation,
//     contributor_append upload-only without overwrite/edit/delete, break inheritance + implicit
//     path traverse with zero sibling leakage, Explain diagnostics)
//   - Optimistic concurrency online editing, version history, line diff, non-destructive restore,
//     soft-delete Trash & one-click restore
//   - Full Windows Desktop Folder Sync protocol (PAT auth, client registration, ACL-filtered
//     manifest excluding preview-only confidential files, dry-run plan + CAS upload grants,
//     direct blob upload + SHA-256 verification, atomic single-revision commit, incremental
//     changes + ACL epoch invalidation, batch rollback, remote device revocation).
func TestKanriEndToEndKnowledgeSpaceACLAndDesktopSync(t *testing.T) {
	t.Chdir(t.TempDir())
	_, db := mongotest.MongoDatabase(t, 0)
	blobDir := t.TempDir()
	srv := fixtures.StartWithConfig(t, "dev", db, map[string]string{
		"OBJECT_STORAGE_LOCAL_ROOT": blobDir,
		"STORAGE_SIGNING_SECRET":    "kanri-e2e-test-signing-secret-0123456789abcdef",
	})
	runKanriEndToEndKnowledgeSpaceACLAndDesktopSync(t, srv)
}

func TestKanriEndToEndEmbeddedStandalone(t *testing.T) {
	t.Chdir(t.TempDir())
	blobDir := t.TempDir()
	embeddedPath := t.TempDir() + "/kanri.embedded.db"
	srv := fixtures.StartEmbedded(t, "dev", embeddedPath, map[string]string{
		"OBJECT_STORAGE_LOCAL_ROOT": blobDir,
		"STORAGE_SIGNING_SECRET":    "kanri-e2e-test-signing-secret-0123456789abcdef",
	})
	runKanriEndToEndKnowledgeSpaceACLAndDesktopSync(t, srv)
}

func runKanriEndToEndKnowledgeSpaceACLAndDesktopSync(t *testing.T, srv *fixtures.Server) {

	// -------------------------------------------------------------------------
	// 1. First-run Bootstrap & Employee Provisioning
	// -------------------------------------------------------------------------
	admin := newAPIClient(t, srv)
	bootResp := admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/auth/bootstrap", map[string]any{
		"email":    "admin@kanri.local",
		"password": "AdminPassword#2026",
		"username": "sysadmin",
	}, nil)
	_ = mustDataMap(t, bootResp)

	// Second bootstrap attempt MUST fail with 409 Conflict.
	status, raw, _ := admin.doJSON(http.MethodPost, "/api/v1/auth/bootstrap", map[string]any{
		"email":    "second@kanri.local",
		"password": "AdminPassword#2026",
		"username": "secondadmin",
	}, nil)
	if status != http.StatusConflict {
		t.Fatalf("second bootstrap expected 409, got %d (%s)", status, raw)
	}

	provisionUser := func(email, username, password string) (string, *apiClient) {
		t.Helper()
		created := admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/admin/users", map[string]any{
			"email":    email,
			"username": username,
			"password": password,
		}, nil)
		d := mustDataMap(t, created)
		accountID, _ := d["accountId"].(string)
		if accountID == "" {
			// Fall back to uuid field if returned under uuid.
			accountID, _ = d["uuid"].(string)
		}
		if accountID == "" {
			t.Fatalf("admin/users did not return accountId/uuid: %v", d)
		}
		cli := newAPIClient(t, srv)
		cli.mustJSON(http.StatusOK, http.MethodPost, "/api/v1/auth/login", map[string]any{
			"email":    email,
			"password": password,
		}, nil)
		return accountID, cli
	}

	aliceID, alice := provisionUser("alice@kanri.local", "alice", "AlicePass#2026")
	bobID, bob := provisionUser("bob@kanri.local", "bob", "BobPass#2026")
	viewerID, viewer := provisionUser("viewer@kanri.local", "viewer", "ViewerPass#2026")
	uploaderID, uploader := provisionUser("uploader@kanri.local", "uploader", "UploaderPass#2026")
	_, outsider := provisionUser("outsider@kanri.local", "outsider", "OutsiderPass#2026")

	// Alice mints a Desktop Sync Personal Access Token (kr_pat_...).
	patResp := alice.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/me/tokens", map[string]any{
		"name":   "Alice-Win11-Desktop",
		"scopes": []string{"spaces:read", "files:preview", "files:download", "files:write", "files:delete", "history:restore", "sync:pull", "sync:push"},
	}, nil)
	patData := mustDataMap(t, patResp)
	alicePAT, _ := patData["token"].(string)
	if !strings.HasPrefix(alicePAT, "kr_pat_") {
		t.Fatalf("expected kr_pat_ token prefix, got %q", alicePAT)
	}
	aliceSync := newPATClient(t, srv, alicePAT)

	// -------------------------------------------------------------------------
	// 2. Hierarchical Org Teams (Engineering -> Backend)
	// -------------------------------------------------------------------------
	engResp := admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/admin/teams", map[string]any{
		"slug": "engineering",
		"name": "Engineering",
		"kind": "department",
	}, nil)
	engID := mustDataMap(t, engResp)["teamId"].(string)

	beResp := admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/admin/teams", map[string]any{
		"slug":         "backend",
		"name":         "Backend Team",
		"kind":         "group",
		"parentTeamId": engID,
	}, nil)
	beID := mustDataMap(t, beResp)["teamId"].(string)

	admin.mustJSON(http.StatusOK, http.MethodPut, "/api/v1/admin/teams/"+beID+"/members/"+aliceID, map[string]any{
		"role": "member",
	}, nil)
	admin.mustJSON(http.StatusOK, http.MethodPut, "/api/v1/admin/teams/"+beID+"/members/"+bobID, map[string]any{
		"role": "member",
	}, nil)

	// -------------------------------------------------------------------------
	// 3. Space, Folders, Files, Windows Naming & Case-Insensitive Collision Guards
	// -------------------------------------------------------------------------
	spResp := admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/spaces", map[string]any{
		"slug":             "company-handbook",
		"name":             "Company Handbook",
		"description":      "Central team knowledge base",
		"watermarkEnabled": true,
	}, nil)
	spaceID := mustDataMap(t, spResp)["spaceId"].(string)

	mkFolder := func(parentID, name string) string {
		t.Helper()
		resp := admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/spaces/"+spaceID+"/folders", map[string]any{
			"parentId": parentID,
			"name":     name,
		}, nil)
		return mustDataMap(t, resp)["nodeId"].(string)
	}

	publicDirID := mkFolder("", "Public")
	confDirID := mkFolder("", "Confidential")
	dropboxDirID := mkFolder("", "Dropbox")

	// Windows reserved device name & illegal character must be rejected (422).
	for _, badName := range []string{"CON.txt", "plan:2026.md", "trailing."} {
		st, _, _ := admin.doJSON(http.MethodPost, "/api/v1/spaces/"+spaceID+"/files", map[string]any{
			"parentId": publicDirID,
			"name":     badName,
			"content":  "bad",
		}, nil)
		if st != http.StatusUnprocessableEntity {
			t.Fatalf("illegal Windows filename %q expected 422, got %d", badName, st)
		}
	}

	// Create valid files.
	guideResp := admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/spaces/"+spaceID+"/files", map[string]any{
		"parentId":   publicDirID,
		"name":       "Guide.md",
		"content":    "# Handbook\nLine 1\nLine 2\n",
		"changeNote": "Initial guide",
	}, nil)
	guideID := mustDataMap(t, guideResp)["nodeId"].(string)

	// Case-insensitive sibling collision ("guide.md" vs "Guide.md") must return 409!
	st, _, _ := admin.doJSON(http.MethodPost, "/api/v1/spaces/"+spaceID+"/files", map[string]any{
		"parentId": publicDirID,
		"name":     "guide.md",
		"content":  "duplicate",
	}, nil)
	if st != http.StatusConflict {
		t.Fatalf("case-insensitive duplicate expected 409, got %d", st)
	}

	secretResp := admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/spaces/"+spaceID+"/files", map[string]any{
		"parentId": confDirID,
		"name":     "SalaryPolicy.md",
		"content":  "Confidential salary policy",
	}, nil)
	secretID := mustDataMap(t, secretResp)["nodeId"].(string)

	otherSecretResp := admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/spaces/"+spaceID+"/files", map[string]any{
		"parentId": confDirID,
		"name":     "BoardMinutes.md",
		"content":  "Top secret board minutes",
	}, nil)
	_ = mustDataMap(t, otherSecretResp)["nodeId"].(string)

	// -------------------------------------------------------------------------
	// 4. Fine-Grained ACL Matrix
	// -------------------------------------------------------------------------
	// (a) Unauthorized outsider gets 404 (hidden, zero existence leak).
	if st, _, _ := outsider.doJSON(http.MethodGet, "/api/v1/spaces/"+spaceID, nil, nil); st != http.StatusNotFound {
		t.Fatalf("outsider GET space expected 404, got %d", st)
	}
	if st, _, _ := outsider.doJSON(http.MethodGet, "/api/v1/spaces/"+spaceID+"/nodes/"+guideID, nil, nil); st != http.StatusNotFound {
		t.Fatalf("outsider GET node expected 404, got %d", st)
	}

	// (b) Online View Only (No Download): grant viewer `online_viewer` on /Public.
	admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/spaces/"+spaceID+"/nodes/"+publicDirID+"/acl/rules", map[string]any{
		"principalKind": "user",
		"principalId":   viewerID,
		"presetKey":     "online_viewer",
	}, nil)

	// Viewer CAN open a preview session & stream via /preview/{token} with inline + no-store!
	admin.mustJSON(http.StatusOK, http.MethodPut, "/api/v1/admin/runtime-config/site.branding", map[string]any{
		"values": map[string]any{"publicBaseUrl": "https://public.example.test/outside"},
	}, nil)
	prevSess := viewer.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/spaces/"+spaceID+"/nodes/"+guideID+"/preview-session", nil, nil)
	prevData := mustDataMap(t, prevSess)
	streamURL, _ := prevData["streamUrl"].(string)
	if !strings.HasPrefix(streamURL, "/api/v1/storage/preview/") {
		t.Fatalf("unexpected preview streamUrl: %q", streamURL)
	}
	prevStatus, prevBytes, prevHeaders := viewer.doJSON(http.MethodGet, streamURL, nil, nil)
	if prevStatus != http.StatusOK || !strings.Contains(string(prevBytes), "# Handbook") {
		t.Fatalf("preview stream failed: status=%d body=%q", prevStatus, prevBytes)
	}
	if !strings.Contains(prevHeaders.Get("Content-Disposition"), "inline") || !strings.Contains(prevHeaders.Get("Cache-Control"), "no-store") {
		t.Fatalf("preview headers not locked down: disp=%q cc=%q", prevHeaders.Get("Content-Disposition"), prevHeaders.Get("Cache-Control"))
	}

	// Replaying preview token on /download/{token} MUST FAIL with 403!
	tamperedDL := strings.Replace(streamURL, "/api/v1/storage/preview/", "/api/v1/storage/download/", 1)
	if st, _, _ := viewer.doJSON(http.MethodGet, tamperedDL, nil, nil); st != http.StatusForbidden {
		t.Fatalf("replaying preview token on download gate expected 403, got %d", st)
	}

	download := mustDataMap(t, admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/spaces/"+spaceID+"/nodes/"+guideID+"/download-session", nil, nil))
	downloadURL, _ := download["downloadUrl"].(string)
	if !strings.HasPrefix(downloadURL, "/api/v1/storage/download/") {
		t.Fatal("download did not use the API entry point")
	}
	status, downloaded, headers := admin.doJSON(http.MethodGet, downloadURL, nil, nil)
	if status != http.StatusOK || !bytes.Equal(downloaded, prevBytes) || !strings.Contains(headers.Get("Content-Disposition"), "attachment") {
		t.Fatalf("download bytes or disposition differ from the source: status=%d", status)
	}

	// Viewer CANNOT open a download session (403)!
	if st, _, _ := viewer.doJSON(http.MethodPost, "/api/v1/spaces/"+spaceID+"/nodes/"+guideID+"/download-session", nil, nil); st != http.StatusForbidden {
		t.Fatalf("online_viewer download-session expected 403, got %d", st)
	}

	// (c) Upload-Only (No Edit / No Delete): grant uploader `contributor_append` on /Dropbox.
	admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/spaces/"+spaceID+"/nodes/"+dropboxDirID+"/acl/rules", map[string]any{
		"principalKind": "user",
		"principalId":   uploaderID,
		"presetKey":     "contributor_append",
	}, nil)

	subResp := uploader.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/spaces/"+spaceID+"/files", map[string]any{
		"parentId": dropboxDirID,
		"name":     "report-q1.md",
		"content":  "Q1 report submitted",
	}, nil)
	subID := mustDataMap(t, subResp)["nodeId"].(string)

	// Uploader CANNOT overwrite same filename via POST /files (409).
	if st, _, _ := uploader.doJSON(http.MethodPost, "/api/v1/spaces/"+spaceID+"/files", map[string]any{
		"parentId": dropboxDirID,
		"name":     "report-q1.md",
		"content":  "overwrite attempt",
	}, nil); st != http.StatusConflict {
		t.Fatalf("contributor_append duplicate upload expected 409, got %d", st)
	}
	// Uploader CANNOT edit existing file (403) or delete it (403)!
	if st, _, _ := uploader.doJSON(http.MethodPut, "/api/v1/spaces/"+spaceID+"/nodes/"+subID+"/content", map[string]any{
		"baseVersionNo": 1,
		"content":       "tampered",
	}, nil); st != http.StatusForbidden {
		t.Fatalf("contributor_append edit expected 403, got %d", st)
	}
	if st, _, _ := uploader.doJSON(http.MethodDelete, "/api/v1/spaces/"+spaceID+"/nodes/"+subID, nil, nil); st != http.StatusForbidden {
		t.Fatalf("contributor_append delete expected 403, got %d", st)
	}

	// (d) Team Inheritance + Break Inheritance + Implicit Path Traverse (Zero Sibling Leak)!
	// Grant parent department `Engineering` reader on Space root (Alice & Bob are in child `Backend`).
	admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/spaces/"+spaceID+"/acl/rules", map[string]any{
		"principalKind": "team",
		"principalId":   engID,
		"presetKey":     "reader",
	}, nil)

	// Bob inherits Engineering's reader permission and sees /Confidential before inheritance is broken.
	bob.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/spaces/"+spaceID+"/nodes/"+confDirID, nil, nil)

	// Break inheritance on /Confidential!
	admin.mustJSON(http.StatusOK, http.MethodPut, "/api/v1/spaces/"+spaceID+"/nodes/"+confDirID+"/acl/inheritance", map[string]any{
		"inheritParent": false,
	}, nil)

	// Bob immediately loses access to /Confidential (404 hidden!).
	if st, _, _ := bob.doJSON(http.MethodGet, "/api/v1/spaces/"+spaceID+"/nodes/"+confDirID, nil, nil); st != http.StatusNotFound {
		t.Fatalf("bob expected 404 after break inheritance on Confidential, got %d", st)
	}

	// Grant Alice single-file `online_viewer` ONLY on /Confidential/SalaryPolicy.md!
	admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/spaces/"+spaceID+"/nodes/"+secretID+"/acl/rules", map[string]any{
		"principalKind": "user",
		"principalId":   aliceID,
		"presetKey":     "online_viewer",
	}, nil)

	// Alice lists Space root -> sees Confidential marked traverseOnly: true!
	rootTree := mustDataSlice(t, alice.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/spaces/"+spaceID+"/tree", nil, nil))
	foundTraverseConf := false
	for _, item := range rootTree {
		m := item.(map[string]any)
		if m["nodeId"] == confDirID && m["traverseOnly"] == true {
			foundTraverseConf = true
		}
	}
	if !foundTraverseConf {
		t.Fatalf("expected Confidential folder to appear as traverseOnly=true for Alice, got %v", rootTree)
	}

	// Alice lists /Confidential -> sees ONLY SalaryPolicy.md, ZERO leakage of BoardMinutes.md!
	confTree := mustDataSlice(t, alice.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/spaces/"+spaceID+"/tree?parentId="+confDirID, nil, nil))
	if len(confTree) != 1 || confTree[0].(map[string]any)["nodeId"] != secretID {
		t.Fatalf("expected Alice to see ONLY SalaryPolicy.md in Confidential, got %v", confTree)
	}

	// ACL Explain diagnostics for Alice on SalaryPolicy.md confirms blocked ancestor + direct allow.
	explain := mustDataMap(t, admin.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/spaces/"+spaceID+"/nodes/"+secretID+"/acl/effective?accountId="+aliceID, nil, nil))
	if explain["inheritanceBrokenAt"] != confDirID || len(explain["blockedAncestorRules"].([]any)) == 0 {
		t.Fatalf("expected inheritanceBrokenAt=%s & blockedAncestorRules in ACL explain, got %v", confDirID, explain)
	}

	// -------------------------------------------------------------------------
	// 5. Online Edit Optimistic Concurrency, Diff, Version Restore & Soft-Delete Trash
	// -------------------------------------------------------------------------
	admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/spaces/"+spaceID+"/nodes/"+publicDirID+"/acl/rules", map[string]any{
		"principalKind": "user",
		"principalId":   aliceID,
		"presetKey":     "sync_editor",
	}, nil)

	// Stale baseVersionNo (99) -> 409 Conflict!
	if st, _, _ := alice.doJSON(http.MethodPut, "/api/v1/spaces/"+spaceID+"/nodes/"+guideID+"/content", map[string]any{
		"baseVersionNo": 99,
		"content":       "stale write",
	}, nil); st != http.StatusConflict {
		t.Fatalf("stale baseVersionNo expected 409, got %d", st)
	}

	// Valid edit -> v2.
	v2 := mustDataMap(t, alice.mustJSON(http.StatusOK, http.MethodPut, "/api/v1/spaces/"+spaceID+"/nodes/"+guideID+"/content", map[string]any{
		"baseVersionNo": 1,
		"content":       "# Handbook\nLine 1\nLine 2 updated\nLine 3\n",
		"changeNote":    "Add line 3",
	}, nil))
	if int(v2["currentVersionNo"].(float64)) != 2 {
		t.Fatalf("expected version 2, got %v", v2["currentVersionNo"])
	}

	// Line diff v1 -> v2.
	diff := mustDataMap(t, alice.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/spaces/"+spaceID+"/nodes/"+guideID+"/versions/diff?from=1&to=2", nil, nil))
	if len(diff["lines"].([]any)) == 0 {
		t.Fatalf("expected non-empty diff lines, got %v", diff)
	}

	// Non-destructive restore of v1 -> creates v3 with v1 content!
	v3 := mustDataMap(t, alice.mustJSON(http.StatusOK, http.MethodPost, "/api/v1/spaces/"+spaceID+"/nodes/"+guideID+"/versions/1/restore", nil, nil))
	if int(v3["currentVersionNo"].(float64)) != 3 {
		t.Fatalf("expected non-destructive restore to create version 3, got %v", v3["currentVersionNo"])
	}

	// Soft-delete -> Trash -> Restore!
	alice.mustJSON(http.StatusNoContent, http.MethodDelete, "/api/v1/spaces/"+spaceID+"/nodes/"+guideID, nil, nil)
	trashItems := mustDataSlice(t, alice.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/spaces/"+spaceID+"/trash", nil, nil))
	if len(trashItems) != 1 || trashItems[0].(map[string]any)["nodeId"] != guideID {
		t.Fatalf("expected Guide.md in trash, got %v", trashItems)
	}
	alice.mustJSON(http.StatusOK, http.MethodPost, "/api/v1/spaces/"+spaceID+"/trash/"+guideID+"/restore", map[string]any{}, nil)
	alice.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/spaces/"+spaceID+"/nodes/"+guideID, nil, nil)

	// -------------------------------------------------------------------------
	// 6. Full Windows Desktop Folder Sync Lifecycle (PAT Auth + CAS + Atomic Commit + Rollback)
	// -------------------------------------------------------------------------
	reg := mustDataMap(t, aliceSync.mustJSON(http.StatusOK, http.MethodPost, "/api/v1/sync/clients/register", map[string]any{
		"deviceName":   "Alice-Surface-Win11",
		"platform":     "windows",
		"appVersion":   "1.0.0",
		"rootPathHint": `C:\Users\Alice\Kanri`,
		"spaceIds":     []string{spaceID},
	}, nil))
	clientID := reg["clientId"].(string)

	// Fetch manifest: MUST include Public/Guide.md AND MUST EXCLUDE Confidential/SalaryPolicy.md (preview-only)!
	manifest := mustDataMap(t, aliceSync.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/spaces/"+spaceID+"/sync/manifest", nil, map[string]string{
		"X-Kanri-Client-ID": clientID,
	}))
	headRev := int64(manifest["headRevision"].(float64))
	aclEpoch := int64(manifest["aclEpoch"].(float64))
	manifestItems := manifest["items"].([]any)
	sawGuide := false
	for _, it := range manifestItems {
		m := it.(map[string]any)
		if m["nodeId"] == secretID {
			t.Fatalf("SECURITY VIOLATION: preview-only file SalaryPolicy.md leaked into desktop sync manifest!")
		}
		if m["nodeId"] == guideID {
			sawGuide = true
		}
	}
	if !sawGuide {
		t.Fatalf("expected downloadable Guide.md in sync manifest, got %v", manifestItems)
	}

	// The desktop uploads a real PNG through the same public-base-independent local URL.
	var pngFile bytes.Buffer
	if err := png.Encode(&pngFile, image.NewNRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	localContent := pngFile.Bytes()
	localHash := sha256Hex(localContent)
	planData := mustDataMap(t, aliceSync.mustJSON(http.StatusOK, http.MethodPost, "/api/v1/spaces/"+spaceID+"/sync/plan", map[string]any{
		"clientId":     clientID,
		"baseRevision": headRev,
		"operations": []map[string]any{
			{"op": "mkdir", "path": "Public/Specs"},
			{
				"op":        "upsert_file",
				"path":      "Public/Specs/map.png",
				"blobHash":  localHash,
				"sizeBytes": len(localContent),
				"mimeType":  "image/png",
			},
		},
	}, nil))
	planID := planData["planId"].(string)
	grants := planData["uploadGrants"].([]any)
	if len(grants) != 1 {
		t.Fatalf("expected 1 missing blob upload grant, got %v", planData)
	}
	grant := grants[0].(map[string]any)
	uploadID := grant["uploadId"].(string)
	uploadURL := grant["url"].(string)

	// Direct PUT blob bytes to local signed URL + Complete upload session (SHA-256 verified!).
	putReq, err := http.NewRequestWithContext(t.Context(), http.MethodPut, srv.URL+uploadURL, bytes.NewReader(localContent))
	if err != nil {
		t.Fatal(err)
	}
	putResp, err := srv.Client().Do(putReq)
	if err != nil {
		t.Fatal(err)
	}
	putResp.Body.Close()
	if putResp.StatusCode != http.StatusOK && putResp.StatusCode != http.StatusCreated {
		t.Fatalf("direct blob PUT expected 200/201, got %d", putResp.StatusCode)
	}
	aliceSync.mustJSON(http.StatusOK, http.MethodPost, "/api/v1/storage/uploads/"+uploadID+"/complete", map[string]any{}, nil)

	// Atomic Commit using planId -> single clean space revision + sync batch record!
	commitData := mustDataMap(t, aliceSync.mustJSON(http.StatusOK, http.MethodPost, "/api/v1/spaces/"+spaceID+"/sync/commit", map[string]any{
		"planId":  planID,
		"summary": "Sync Public/Specs from Alice-Win11",
	}, nil))
	batchID := commitData["batchId"].(string)
	commitRev := int64(commitData["revisionNo"].(float64))
	if batchID == "" || commitRev <= headRev || int(commitData["addedCount"].(float64)) != 2 {
		t.Fatalf("unexpected sync commit result: %v", commitData)
	}

	// Incremental changes returns the newly synced files, and ACL mutation triggers aclChanged=true!
	changesBefore := mustDataMap(t, aliceSync.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/spaces/"+spaceID+"/sync/changes?sinceRevision="+itoa(headRev)+"&aclEpoch="+itoa(aclEpoch), nil, nil))
	if len(changesBefore["changes"].([]any)) < 2 || changesBefore["aclChanged"] != false {
		t.Fatalf("unexpected incremental changes: %v", changesBefore)
	}

	var imageID string
	for _, entry := range changesBefore["changes"].([]any) {
		file := entry.(map[string]any)
		if file["path"] == "Public/Specs/map.png" {
			imageID, _ = file["nodeId"].(string)
		}
	}
	if imageID == "" {
		t.Fatal("committed desktop image missing from change feed")
	}
	imageSession := mustDataMap(t, viewer.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/spaces/"+spaceID+"/nodes/"+imageID+"/preview-session", nil, nil))
	imageURL, _ := imageSession["streamUrl"].(string)
	if !strings.HasPrefix(imageURL, "/api/v1/storage/preview/") {
		t.Fatal("image preview did not use the local API")
	}
	imageStatus, imageBytes, imageHeaders := viewer.doJSON(http.MethodGet, imageURL, nil, nil)
	imageCfg, imageCfgErr := png.DecodeConfig(bytes.NewReader(imageBytes))
	imageMatches := bytes.Equal(imageBytes, localContent) ||
		(imageHeaders.Get("X-Kanri-Watermarked") == "true" && imageCfgErr == nil && imageCfg.Width == 2 && imageCfg.Height == 3)
	if imageStatus != http.StatusOK || imageHeaders.Get("Content-Type") != "image/png" || !imageMatches {
		t.Fatalf("PNG stream status=%d type=%q watermarked=%q bytes=%d cfgErr=%v", imageStatus, imageHeaders.Get("Content-Type"), imageHeaders.Get("X-Kanri-Watermarked"), len(imageBytes), imageCfgErr)
	}

	// Mutate an ACL rule -> ACLEpoch bumps -> sync/changes alerts client fullResyncRequired=true!
	admin.mustJSON(http.StatusCreated, http.MethodPost, "/api/v1/spaces/"+spaceID+"/nodes/"+dropboxDirID+"/acl/rules", map[string]any{
		"principalKind": "user",
		"principalId":   bobID,
		"presetKey":     "reader",
	}, nil)
	changesAfterACL := mustDataMap(t, aliceSync.mustJSON(http.StatusOK, http.MethodGet, "/api/v1/spaces/"+spaceID+"/sync/changes?sinceRevision="+itoa(commitRev)+"&aclEpoch="+itoa(aclEpoch), nil, nil))
	if changesAfterACL["aclChanged"] != true || changesAfterACL["fullResyncRequired"] != true {
		t.Fatalf("expected aclChanged=true & fullResyncRequired=true after ACL change, got %v", changesAfterACL)
	}

	// One-click rollback of the desktop sync batch!
	rb := mustDataMap(t, aliceSync.mustJSON(http.StatusOK, http.MethodPost, "/api/v1/spaces/"+spaceID+"/sync/batches/"+batchID+"/rollback", nil, nil))
	if int64(rb["rollbackRevisionNo"].(float64)) <= commitRev {
		t.Fatalf("expected rollback revision > commitRev, got %v", rb)
	}

	// Remote device unlink/revoke blocks subsequent desktop sync calls with 401!
	aliceSync.mustJSON(http.StatusOK, http.MethodDelete, "/api/v1/sync/clients/"+clientID, nil, nil)
	if st, _, _ := aliceSync.doJSON(http.MethodGet, "/api/v1/spaces/"+spaceID+"/sync/manifest", nil, map[string]string{
		"X-Kanri-Client-ID": clientID,
	}); st != http.StatusUnauthorized {
		t.Fatalf("revoked sync client expected 401, got %d", st)
	}
}

func itoa(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
