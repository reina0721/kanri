package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/api"
)

type stubRuntimeCfg struct {
	vals map[string]any
}

func (s stubRuntimeCfg) GetRaw(_ context.Context, _ string) ([]byte, int64, bool, error) {
	raw, err := json.Marshal(s.vals)
	return raw, 1, true, err
}

type stubRelayBlobs struct{}

func (stubRelayBlobs) CreateUploadSession(_ context.Context, in api.CreateUploadInput) (api.UploadSessionOut, error) {
	return api.UploadSessionOut{
		UploadID: "upl_relay_" + in.ExpectedSHA256[:8],
		Mode:     "single",
		UploadGrant: &api.PresignedGrant{
			URL:       "https://s3.example.com/bucket/key?sig=1",
			Method:    http.MethodPut,
			Headers:   map[string]string{"Content-Type": in.MIMEType},
			ExpiresAt: in.Now + 60000,
		},
		ExpiresAt: in.Now + 60000,
	}, nil
}

func (stubRelayBlobs) EffectiveUploadTransportMode(context.Context) string {
	return "auto"
}

func (stubRelayBlobs) IssueRelayUploadGrant(_ context.Context, _, uploadID string, _ int32, now int64) (api.PresignedGrant, error) {
	return api.PresignedGrant{
		URL:       "/api/v1/storage/direct/relay1.tok_" + uploadID,
		Method:    http.MethodPut,
		ExpiresAt: now + 60000,
	}, nil
}

type stubProfileCards map[string]api.ProfileCard

func (s stubProfileCards) BatchByAccountIDs(_ context.Context, ids []string) (map[string]api.ProfileCard, error) {
	out := make(map[string]api.ProfileCard, len(ids))
	for _, id := range ids {
		if card, ok := s[id]; ok {
			out[id] = card
		}
	}
	return out, nil
}

type stubSpaceLookup map[string]string

func (s stubSpaceLookup) LookupSpace(_ context.Context, spaceID string) (bool, error) {
	_, ok := s[spaceID]
	return ok, nil
}

func (s stubSpaceLookup) BatchSpaceNames(_ context.Context, spaceIDs []string) (map[string]string, error) {
	out := make(map[string]string, len(spaceIDs))
	for _, id := range spaceIDs {
		if name, ok := s[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}

func TestDefaultDesktopAuthScopesIncludesFilesPreview(t *testing.T) {
	if !slices.Contains(defaultDesktopAuthScopes, "files:preview") {
		t.Fatalf("expected files:preview in defaultDesktopAuthScopes, got %v", defaultDesktopAuthScopes)
	}
}

func TestMinAppVersionGuardRejectsOutdatedClients(t *testing.T) {
	st := newStubStore()
	h := Handlers{
		Store:      st,
		Engine:     stubEngine{},
		Blobs:      stubBlobs{},
		Guard:      stubGuard{p: access.Principal{AccountID: "acc_1", AuthMethod: access.AuthPAT, ScopeList: "sync:pull sync:push"}},
		Responder:  stubResponder{},
		Clock:      fixedClock{t: time.Unix(1700000000, 0)},
		RuntimeCfg: stubRuntimeCfg{vals: map[string]any{"desktopSyncEnabled": true, "desktopMinAppVersion": "0.1.0-rc.18", "desktopDownloadUrl": "https://dl.example.com/KanriDesktop-Setup.exe"}},
	}
	var rr routeRecorder
	if err := h.Register(&rr); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	for _, r := range rr.routes {
		mux.Handle(r.Method+" "+r.Path, r.Handle)
	}

	// Outdated prerelease 0.1.0-rc.16 must be rejected with 426 Upgrade Required.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sync/clients/register", bytes.NewBufferString(`{"deviceName":"PC","appVersion":"0.1.0-rc.16"}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUpgradeRequired {
		t.Fatalf("expected 426 for outdated client 0.1.0-rc.16, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Matching version 0.1.0-rc.18 must pass.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sync/clients/register", bytes.NewBufferString(`{"deviceName":"PC","appVersion":"0.1.0-rc.18"}`))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for 0.1.0-rc.18, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Sync manifest with outdated X-Kanri-App-Version header must also return 426.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/spaces/sp_1/sync/manifest", nil)
	req.Header.Set("X-Kanri-App-Version", "0.1.0-rc.12")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUpgradeRequired {
		t.Fatalf("expected 426 for outdated manifest header, got %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestPlanPushSupportsZeroByteFilesAndRelayFallbackGrant(t *testing.T) {
	st := newStubStore()
	emptyHash := "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	h := Handlers{
		Store:     st,
		Engine:    stubEngine{},
		Blobs:     stubRelayBlobs{},
		Guard:     stubGuard{p: access.Principal{AccountID: "acc_1", AuthMethod: access.AuthPAT, ScopeList: "sync:push"}},
		Responder: stubResponder{},
		Clock:     fixedClock{t: time.Unix(1700000000, 0)},
	}
	var rr routeRecorder
	if err := h.Register(&rr); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	for _, r := range rr.routes {
		mux.Handle(r.Method+" "+r.Path, r.Handle)
	}

	// Note: stubEngine returns missing hash "aaaa...aaaa" for any plan; send both 0-byte op matching that hash.
	zeroHash := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	body := `{"operations":[{"op":"create_file","path":".gitkeep","blobHash":"` + zeroHash + `","sizeBytes":0,"mimeType":"text/plain"}]}`
	_ = emptyHash
	req := httptest.NewRequest(http.MethodPost, "/api/v1/spaces/sp_1/sync/plan", bytes.NewBufferString(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("plan status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			UploadGrants []struct {
				SHA256        string `json:"sha256"`
				URL           string `json:"url"`
				FallbackGrant *struct {
					URL    string `json:"url"`
					Method string `json:"method"`
				} `json:"fallbackGrant"`
			} `json:"uploadGrants"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Data.UploadGrants) != 1 {
		t.Fatalf("expected 1 upload grant for 0-byte file, got %d", len(resp.Data.UploadGrants))
	}
	if resp.Data.UploadGrants[0].FallbackGrant == nil || resp.Data.UploadGrants[0].FallbackGrant.URL == "" {
		t.Fatalf("expected fallbackGrant for S3 auto mode, got %+v", resp.Data.UploadGrants[0])
	}
}

func TestAdminListClientsHydratesAccountAndSpaceNames(t *testing.T) {
	st := newStubStore()
	st.clients["cli_1"] = api.SyncClient{
		ClientID:   "cli_1",
		AccountID:  "acc_1",
		DeviceName: "Win11-Dev",
		Platform:   "windows",
		AppVersion: "0.1.0-rc.19",
		SpaceIDs:   []string{"sp_1", "sp_2"},
	}
	h := Handlers{
		Store:        st,
		Engine:       stubEngine{},
		Blobs:        stubBlobs{},
		ProfileCards: stubProfileCards{"acc_1": {AccountID: "acc_1", Username: "xiaolin", Nickname: "小林"}},
		SpaceLookup:  stubSpaceLookup{"sp_1": "业务部", "sp_2": "产品设计"},
		Guard:        stubGuard{p: access.Principal{AccountID: "admin_1", AuthMethod: access.AuthCookie}},
		Responder:    stubResponder{},
		Clock:        fixedClock{t: time.Unix(1700000000, 0)},
	}
	var rr routeRecorder
	if err := h.Register(&rr); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	for _, r := range rr.routes {
		mux.Handle(r.Method+" "+r.Path, r.Handle)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/sync/clients", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("adminListClients status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			Items []struct {
				AccountName     string            `json:"accountName"`
				AccountUsername string            `json:"accountUsername"`
				SpaceNames      map[string]string `json:"spaceNames"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Data.Items) != 1 {
		t.Fatalf("expected 1 client, got %d", len(resp.Data.Items))
	}
	it := resp.Data.Items[0]
	if it.AccountName != "小林" || it.AccountUsername != "xiaolin" {
		t.Fatalf("unexpected account hydration: %+v", it)
	}
	if it.SpaceNames["sp_1"] != "业务部" || it.SpaceNames["sp_2"] != "产品设计" {
		t.Fatalf("unexpected spaceNames hydration: %+v", it.SpaceNames)
	}
}

func TestToPushOpsNormalizesLegacyAliases(t *testing.T) {
	ops := toPushOps([]pushOpDTO{
		{Op: "create_folder", Path: "docs"},
		{Op: "create_file", Path: "docs/a.txt"},
		{Op: "update_file", Path: "docs/b.txt"},
		{Op: "mkdir", Path: "sub"},
		{Op: "upsert_file", Path: "sub/c.txt"},
		{Op: "move", Path: "sub/d.txt", OldPath: "sub/c.txt"},
		{Op: "delete", Path: "sub/d.txt"},
	})
	want := []string{"mkdir", "upsert_file", "upsert_file", "mkdir", "upsert_file", "move", "delete"}
	for i, w := range want {
		if ops[i].Op != w {
			t.Fatalf("ops[%d].Op = %q, want %q", i, ops[i].Op, w)
		}
	}
}
