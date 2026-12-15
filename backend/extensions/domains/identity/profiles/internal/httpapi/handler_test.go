package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/api"
)

type fakeGuard struct{ p access.Principal }

func (g fakeGuard) Optional(next func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, &g.p) }
}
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

type memStore struct {
	prof api.Profile
	set  api.Settings
}

func (m *memStore) GetMe(_ context.Context, _ string) (api.Profile, api.Settings, error) {
	return m.prof, m.set, nil
}
func (m *memStore) UpdateProfile(_ context.Context, _ string, _ int64, patch api.ProfilePatch) (api.Profile, error) {
	if patch.Nickname != nil {
		m.prof.Nickname = *patch.Nickname
	}
	if patch.Avatar != nil {
		m.prof.Avatar = *patch.Avatar
	}
	if patch.Department != nil {
		m.prof.Department = *patch.Department
	}
	if patch.JobTitle != nil {
		m.prof.JobTitle = *patch.JobTitle
	}
	return m.prof, nil
}
func (m *memStore) GetSettings(_ context.Context, _ string) (api.Settings, error) { return m.set, nil }
func (m *memStore) UpdateSettings(_ context.Context, _ string, _ int64, fields map[string]any, _ int64) (api.Settings, error) {
	if v, ok := fields["themeType"].(string); ok {
		m.set.ThemeType = v
	}
	if v, ok := fields["editorMode"].(string); ok {
		m.set.EditorMode = v
	}
	return m.set, nil
}
func (m *memStore) GetPublicProfile(_ context.Context, uid int64) (api.Profile, error) {
	if uid != m.prof.UID {
		return api.Profile{}, api.ErrNotFound
	}
	return m.prof, nil
}
func (m *memStore) SearchDirectory(_ context.Context, _ api.DirectoryQuery) ([]api.Profile, int64, error) {
	return []api.Profile{m.prof}, 1, nil
}
func (m *memStore) AdminListUsers(_ context.Context, _ api.AdminUsersQuery) ([]api.Profile, int64, error) {
	return []api.Profile{m.prof}, 1, nil
}
func (m *memStore) AdminGetUser(_ context.Context, uid int64) (api.Profile, error) {
	if uid != m.prof.UID {
		return api.Profile{}, api.ErrNotFound
	}
	return m.prof, nil
}
func (m *memStore) CountUsers(_ context.Context) (int64, error) { return 1, nil }
func (m *memStore) AdminUpdateProfile(_ context.Context, uid int64, patch api.ProfilePatch) (api.Profile, error) {
	if uid != m.prof.UID {
		return api.Profile{}, api.ErrNotFound
	}
	return m.UpdateProfile(context.Background(), m.prof.AccountID, uid, patch)
}
func (m *memStore) TouchActiveRegion(_ context.Context, _, _, _ string, _ int64) error { return nil }

type fakeNames struct{}

func (fakeNames) NameAvailable(_ context.Context, name, _ string) (bool, error) {
	return name != "taken", nil
}

type routeMux struct{ mux *http.ServeMux }

func (m routeMux) AddRoute(rt transport.Route) error {
	m.mux.Handle(rt.Method+" "+rt.Path, rt.Handle)
	return nil
}

func TestProfileHandlers(t *testing.T) {
	st := &memStore{
		prof: api.Profile{AccountID: "acct-1", UID: 1001, Username: "alice", Email: "alice@kanri.test", Roles: []string{"user"}},
		set:  api.Settings{Locale: "zh-Hans", Timezone: "Asia/Shanghai", ThemeType: "light", DefaultViewMode: "list", EditorMode: "split"},
	}
	mux := http.NewServeMux()
	h := Handlers{
		Store:     st,
		Names:     fakeNames{},
		Guard:     fakeGuard{p: access.Principal{AccountID: "acct-1", UID: 1001}},
		Responder: fakeResponder{},
	}
	if err := h.Register(routeMux{mux: mux}); err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/me", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"username":"alice"`) {
		t.Fatalf("GET /api/v1/me: %d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPatch, "/api/v1/me/profile", bytes.NewBufferString(`{"nickname":"Alice Lin","department":"Engineering","jobTitle":"Staff Engineer"}`)))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"department":"Engineering"`) {
		t.Fatalf("PATCH /api/v1/me/profile: %d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPatch, "/api/v1/me/settings", bytes.NewBufferString(`{"themeType":"dark","editorMode":"wysiwyg"}`)))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"editorMode":"wysiwyg"`) {
		t.Fatalf("PATCH /api/v1/me/settings: %d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/users/availability?username=taken", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"available":false`) {
		t.Fatalf("GET availability: %d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/users?sortBy=createdAt&sortOrder=desc&status=soft_deleted", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"username":"alice"`) {
		t.Fatalf("GET /api/v1/admin/users: %d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/users/1001", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"uid":1001`) {
		t.Fatalf("GET /api/v1/admin/users/1001: %d %s", w.Code, w.Body.String())
	}
}

type fakeCards struct {
	cards map[string]api.ProfileCard
}

func (f fakeCards) BatchByAccountIDs(_ context.Context, ids []string) (map[string]api.ProfileCard, error) {
	out := make(map[string]api.ProfileCard, len(ids))
	for _, id := range ids {
		if c, ok := f.cards[id]; ok {
			out[id] = c
		}
	}
	return out, nil
}
func (f fakeCards) BatchByUIDs(_ context.Context, _ []int64) (map[int64]api.ProfileCard, error) {
	return nil, nil
}

type fakeRuntimeCfg struct {
	raw map[string][]byte
}

func (f fakeRuntimeCfg) GetRaw(_ context.Context, ns string) ([]byte, int64, bool, error) {
	b, ok := f.raw[ns]
	return b, 1, ok, nil
}

type memObjStore struct {
	data map[string][]byte
}

func (m *memObjStore) DriverName() string { return "mem" }
func (m *memObjStore) PutObject(_ context.Context, in objectstore.PutInput) (objectstore.ObjectInfo, error) {
	b, err := io.ReadAll(in.Body)
	if err != nil {
		return objectstore.ObjectInfo{}, err
	}
	m.data[in.Key] = b
	return objectstore.ObjectInfo{Key: in.Key, Size: int64(len(b)), ContentType: in.ContentType}, nil
}
func (m *memObjStore) GetObject(_ context.Context, in objectstore.GetInput) (objectstore.GetOutput, error) {
	b, ok := m.data[in.Key]
	if !ok {
		return objectstore.GetOutput{}, objectstore.ErrNotFound
	}
	return objectstore.GetOutput{
		Body:          io.NopCloser(bytes.NewReader(b)),
		Info:          objectstore.ObjectInfo{Key: in.Key, Size: int64(len(b))},
		ContentLength: int64(len(b)),
	}, nil
}
func (m *memObjStore) HeadObject(_ context.Context, _ string) (objectstore.ObjectInfo, error) {
	return objectstore.ObjectInfo{}, objectstore.ErrNotFound
}
func (m *memObjStore) DeleteObject(_ context.Context, _ string) error { return nil }
func (m *memObjStore) ListPrefix(_ context.Context, _ string, _ int, _ string) (objectstore.ListOutput, error) {
	return objectstore.ListOutput{}, nil
}
func (m *memObjStore) PresignPut(_ context.Context, _ objectstore.PresignInput) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{}, nil
}
func (m *memObjStore) PresignGet(_ context.Context, _ objectstore.PresignInput) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{}, nil
}
func (m *memObjStore) InitMultipart(_ context.Context, _, _ string) (objectstore.MultipartInit, error) {
	return objectstore.MultipartInit{}, nil
}
func (m *memObjStore) PresignUploadPart(_ context.Context, _, _ string, _ int32, _ time.Duration) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{}, nil
}
func (m *memObjStore) CompleteMultipart(_ context.Context, _, _ string, _ []objectstore.CompletedPart) (objectstore.ObjectInfo, error) {
	return objectstore.ObjectInfo{}, nil
}
func (m *memObjStore) AbortMultipart(_ context.Context, _, _ string) error { return nil }

type memBlobRouter struct{ st objectstore.Store }

func (r memBlobRouter) For(_ string) (objectstore.Store, error)                { return r.st, nil }
func (r memBlobRouter) LocalTokensFor(_ string) objectstore.LocalTokenHandler  { return nil }
func (r memBlobRouter) StoreByID(_ string) (objectstore.Store, bool)           { return r.st, true }

func TestDirectoryResolveAndAvatarUpload(t *testing.T) {
	st := &memStore{
		prof: api.Profile{
			AccountID:  "acct-1",
			UID:        1001,
			Username:   "alice",
			Nickname:   "Alice Lin",
			Email:      "alice@kanri.test",
			Department: "Engineering",
			Roles:      []string{"super_admin"},
		},
	}
	obj := &memObjStore{data: map[string][]byte{}}
	rc := &fakeRuntimeCfg{raw: map[string][]byte{}}
	mux := http.NewServeMux()
	h := Handlers{
		Store: st,
		Names: fakeNames{},
		Cards: fakeCards{cards: map[string]api.ProfileCard{
			"acct-1": {AccountID: "acct-1", UID: 1001, Username: "alice", Nickname: "Alice Lin", Department: "Engineering"},
		}},
		BlobRouter: memBlobRouter{st: obj},
		RuntimeCfg: rc,
		Guard:      fakeGuard{p: access.Principal{AccountID: "acct-1", UID: 1001}},
		Responder:  fakeResponder{},
	}
	if err := h.Register(routeMux{mux: mux}); err != nil {
		t.Fatal(err)
	}

	// 1. Directory returns email by default, never leaks roles.
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/users/directory?q=alice", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("directory failed: %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"email":"alice@kanri.test"`) {
		t.Fatalf("expected email in directory response: %s", w.Body.String())
	}
	if strings.Contains(w.Body.String(), "super_admin") {
		t.Fatalf("negative control: roles leaked in directory response: %s", w.Body.String())
	}

	// 2. Directory hides email when site.portal.directoryShowEmail=false.
	rc.raw["site.portal"] = []byte(`{"directorySearchEnabled":true,"directoryShowEmail":false}`)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/users/directory", nil))
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "alice@kanri.test") {
		t.Fatalf("expected hidden email: %d %s", w.Code, w.Body.String())
	}

	// 3. Directory returns 403 when disabled in console policy.
	rc.raw["site.portal"] = []byte(`{"directorySearchEnabled":false}`)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/users/directory", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when directory disabled, got %d %s", w.Code, w.Body.String())
	}
	delete(rc.raw, "site.portal")

	// 4. Batch resolve returns cached display card.
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/users/resolve", bytes.NewBufferString(`{"accountIds":["acct-1","missing"]}`)))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"nickname":"Alice Lin"`) {
		t.Fatalf("resolve failed: %d %s", w.Code, w.Body.String())
	}

	// 5. Negative control: reject non-image payload uploaded as avatar.
	var badBody bytes.Buffer
	badMW := multipart.NewWriter(&badBody)
	part, _ := badMW.CreateFormFile("file", "evil.png")
	_, _ = part.Write([]byte("<script>alert(1)</script>"))
	_ = badMW.Close()
	badReq := httptest.NewRequest(http.MethodPost, "/api/v1/me/avatar", &badBody)
	badReq.Header.Set("Content-Type", badMW.FormDataContentType())
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, badReq)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for non-image avatar, got %d %s", w.Code, w.Body.String())
	}

	// 6. Upload valid PNG avatar, then fetch served immutable image.
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	img.Set(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	var goodBody bytes.Buffer
	goodMW := multipart.NewWriter(&goodBody)
	gPart, _ := goodMW.CreateFormFile("file", "me.png")
	_, _ = gPart.Write(pngBuf.Bytes())
	_ = goodMW.Close()
	goodReq := httptest.NewRequest(http.MethodPost, "/api/v1/me/avatar", &goodBody)
	goodReq.Header.Set("Content-Type", goodMW.FormDataContentType())
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, goodReq)
	if w.Code != http.StatusOK || !strings.HasPrefix(st.prof.Avatar, "/api/v1/avatars/acct-1/") {
		t.Fatalf("avatar upload failed: %d %s (avatar=%q)", w.Code, w.Body.String(), st.prof.Avatar)
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, st.prof.Avatar, nil))
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("serve avatar failed: %d ct=%q", w.Code, w.Header().Get("Content-Type"))
	}

	// 7. Negative control: reject invalid avatar file name and accountId.
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/avatars/acct-1/secret.svg", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for invalid avatar filename, got %d %s", w.Code, w.Body.String())
	}
}
