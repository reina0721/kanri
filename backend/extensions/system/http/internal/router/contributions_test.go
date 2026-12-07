package router_test

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/transport"
	systemhttp "github.com/reina0721/kanri/backend/extensions/system/http"
)

func TestComposeRejectsConflictingRoutes(t *testing.T) {
	for _, tc := range []struct{ name, first, second, method, want string }{
		{"same owner", "first", "first", "get", "GET /example"},
		{"different owners", "first", "second", "get", `both "first" and "second"`},
		{"unsupported method", "", "first", "BAD-METHOD", "first"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			routes := systemhttp.NewRoutes()
			add := func(owner, method string) error {
				return routes.AddOwnedRoute(owner, transport.Route{ID: method + " /example", Method: method, Path: "/example", OperationOwner: owner, OperationName: strings.ToUpper(method) + " /example", Handle: http.NotFoundHandler()})
			}
			if tc.first != "" {
				if err := add(tc.first, "GET"); err != nil {
					t.Fatal(err)
				}
			}
			err := add(tc.second, tc.method)
			if err == nil {
				mux, e := routes.Build(systemhttp.NewLayers())
				if mux != nil {
					t.Fatal("published conflicting router")
				}
				err = e
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
}

func TestComposePreservesMiddlewareOrder(t *testing.T) {
	var seen []string
	mark := func(name string) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { seen = append(seen, name); next.ServeHTTP(w, r) })
		}
	}
	routes := systemhttp.NewRoutes()
	if err := routes.AddRoute(transport.Route{ID: "test", Method: "GET", Path: "/example", OperationOwner: "test", OperationName: "GET /example", Handle: mark("domain")(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { seen = append(seen, "endpoint") }))}); err != nil {
		t.Fatal(err)
	}
	layers := systemhttp.NewLayers()
	if err := layers.AddLayer(transport.Layer{ID: "global", Order: 1, Wrap: mark("global")}); err != nil {
		t.Fatal(err)
	}
	mux, err := routes.Build(layers)
	if err != nil {
		t.Fatal(err)
	}
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/example", nil))
	if !slices.Equal(seen, []string{"global", "domain", "endpoint"}) {
		t.Fatal(seen)
	}
}
