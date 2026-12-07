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
func (m *memStore) AdminListUsers(_ context.Context, _ api.AdminUsersQuery) ([]api.Profile, int64, error) {
	return []api.Profile{m.prof}, 1, nil
}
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
}
