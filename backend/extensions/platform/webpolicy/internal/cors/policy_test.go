package cors

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestCORSMethodNegotiation(t *testing.T) {
	h := CORS(Settings{AllowedOrigins: []string{"https://site.example"}})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	for _, tc := range []struct {
		name, method, requested, origin string
		status                          int
		vary                            []string
	}{
		{"ordinary", "GET", "", "https://site.example", 418, []string{"Origin"}},
		{"extension", "PURGE", "", "https://site.example", 418, []string{"Origin"}},
		{"preflight", "OPTIONS", "POST", "https://site.example", 204, []string{"Origin", "Access-Control-Request-Method", "Access-Control-Request-Headers"}},
		{"preflight extension", "OPTIONS", "PURGE", "https://site.example", 204, []string{"Origin", "Access-Control-Request-Method", "Access-Control-Request-Headers"}},
		{"denied", "OPTIONS", "POST", "https://unknown.example", 403, []string{"Origin", "Accept-Language"}},
		{"missing origin", "OPTIONS", "POST", "", 418, []string{"Origin"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, "/", nil)
			if tc.origin != "" {
				r.Header.Add("Origin", tc.origin)
				r.Header.Add("Origin", "https://unused.example")
			}
			r.Header.Set("Access-Control-Request-Method", tc.requested)
			r.Header.Set("Access-Control-Request-Headers", "x-foo, x-bar")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.status || !slices.Equal(w.Header().Values("Vary"), tc.vary) {
				t.Fatal(w.Code, w.Header())
			}
			origins := w.Header().Values("Access-Control-Allow-Origin")
			if tc.origin == "https://site.example" {
				if !slices.Equal(origins, []string{tc.origin}) || w.Header().Get("Access-Control-Allow-Credentials") != "true" {
					t.Fatal(w.Header())
				}
			} else if len(origins) > 0 {
				t.Fatal(w.Header())
			}
			if tc.status == 204 && (w.Header().Get("Access-Control-Allow-Methods") != "GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS" || w.Header().Get("Access-Control-Allow-Headers") != "x-foo, x-bar") {
				t.Fatal(w.Header())
			}
		})
	}
}

func TestCredentialedPreflight(t *testing.T) {
	handler := CORS(Settings{Environment: "prod", RootDomain: "kanri.example"})(http.NotFoundHandler())
	for _, tc := range []struct {
		origin string
		status int
	}{
		{"https://console.kanri.example", 204}, {"https://unrelated.example", 403}, {"https://fakekanri.example", 403}, {"null", 403},
	} {
		r := httptest.NewRequest("OPTIONS", "/rbac/getRbacRole", nil)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Access-Control-Request-Method", "GET")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.status || (w.Header().Get("Access-Control-Allow-Origin") == tc.origin) != (tc.status == 204) {
			t.Errorf("%s: %d", tc.origin, w.Code)
		}
	}
}
