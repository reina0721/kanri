package negotiation

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/reina0721/kanri/backend/contracts/transport"
)

func TestMethodsPreserveAllowAndErrorBodies(t *testing.T) {
	r := chi.NewRouter()
	h := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(201) }
	r.Get("/item", h)
	r.Delete("/item", h)
	r.Put("/item", h)
	Install(r, []transport.Route{{Method: "GET"}, {Method: "DELETE"}, {Method: "PUT"}}, nil)
	for _, tc := range []struct {
		method, path string
		code         int
		body, allow  string
	}{
		{"GET", "/item", 201, "", ""},
		{"OPTIONS", "/item", 200, "", "GET, HEAD, DELETE, PUT"},
		{"POST", "/item", 405, "Method Not Allowed\n", "GET, HEAD, DELETE, PUT"},
		{"CONNECT", "/item", 501, "Not Implemented\n", "GET, HEAD, DELETE, PUT"},
		{"CONNECT", "/absent", 404, "404 page not found\n", ""},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.code || w.Body.String() != tc.body || w.Header().Get("Allow") != tc.allow {
			t.Errorf("%s %s: %d %q %q", tc.method, tc.path, w.Code, w.Body.String(), w.Header().Get("Allow"))
		}
	}
}
