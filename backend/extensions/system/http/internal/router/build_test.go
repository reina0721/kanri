package router_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/reina0721/kanri/backend/contracts/transport"
	systemhttp "github.com/reina0721/kanri/backend/extensions/system/http"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

func TestRouterDetectsEquivalentChiPatterns(t *testing.T) {
	for _, pair := range [][2]string{
		{"/foo/{id}", "/foo/{name}"},
		{"/foo/{id:[0-9]{2}}/item", "/foo/{name:^[0-9]{2}$}/item"},
	} {
		first := Route{Method: "GET", Path: pair[0], Handler: http.NotFoundHandler()}
		second := Route{Method: "GET", Path: pair[1], Handler: http.NotFoundHandler()}
		sets := []RouteSet{{Owner: "first", Routes: []Route{first}}, {Owner: "second", Routes: []Route{second}}}
		r, err := NewRouter(sets, nil)
		if r != nil || err == nil {
			t.Fatalf("accepted colliding patterns %v", pair)
		}
		for _, want := range []string{pair[0], pair[1], "first", "second"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("collision did not identify %q: %v", want, err)
			}
		}
	}
}

func TestLayersRejectSharedOrderAndID(t *testing.T) {
	layers := systemhttp.NewLayers()
	wrap := func(h http.Handler) http.Handler { return h }
	if err := layers.AddOwnedLayer("platform.initial", transport.Layer{ID: "first", Order: 10, Wrap: wrap}); err != nil {
		t.Fatal(err)
	}
	for _, input := range []transport.Layer{{ID: "second", Order: 10, Wrap: wrap}, {ID: "first", Order: 20, Wrap: wrap}} {
		err := layers.AddOwnedLayer("platform.conflict", input)
		if err == nil || !strings.Contains(err.Error(), input.ID) || !strings.Contains(err.Error(), "first") || !strings.Contains(err.Error(), "platform.conflict") || !strings.Contains(err.Error(), "platform.initial") {
			t.Fatal(input.ID, err)
		}
	}
}

func TestEquivalentPathsReportContributingUnitsAndPreserveWireOwner(t *testing.T) {
	routes := systemhttp.NewRoutes()
	for _, p := range []struct{ owner, path string }{{"domains.first", "/same/{id}"}, {"domains.second", "/same/{label}"}} {
		err := routes.AddOwnedRoute(p.owner, transport.Route{ID: p.path, Method: "GET", Path: p.path, OperationOwner: "historic", OperationName: "read", Handle: http.NotFoundHandler()})
		if err != nil {
			t.Fatal(err)
		}
	}
	mux, err := routes.Build(systemhttp.NewLayers())
	if mux != nil || err == nil || !strings.Contains(err.Error(), "domains.first") || !strings.Contains(err.Error(), "domains.second") {
		t.Fatal(err)
	}
}

func TestRouterPreservesDistinctChiPatterns(t *testing.T) {
	sets := []RouteSet{{Owner: "read", Routes: []Route{
		{Method: "get", Path: "/items/{id}", Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if info, ok := operation.From(r.Context()); !ok || info.Name != "GET /items/{id}" {
				t.Errorf("uncanonicalized operation: %+v", info)
			}
			w.WriteHeader(201)
		})},
		{Method: "GET", Path: "/items/all", Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(202) })},
	}}, {Owner: "write", Routes: []Route{
		{Method: "POST", Path: "/items/{name}", Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(203) })},
	}}}
	router, err := NewRouter(sets, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, path string
		want         int
	}{{"GET", "/items/3", 201}, {"GET", "/items/all", 202}, {"POST", "/items/3", 203}} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.want {
			t.Fatalf("%s %s returned %d, want %d", tc.method, tc.path, w.Code, tc.want)
		}
	}
}

type Route struct {
	Method, Path string
	Handler      http.Handler
}
type RouteSet struct {
	Owner  string
	Routes []Route
}

func NewRouter(sets []RouteSet, _ []func(http.Handler) http.Handler) (*chi.Mux, error) {
	routes := systemhttp.NewRoutes()
	for _, s := range sets {
		for _, r := range s.Routes {
			method := strings.ToUpper(r.Method)
			name := method + " " + r.Path
			err := routes.AddRoute(transport.Route{ID: name, Method: method, Path: r.Path, OperationOwner: s.Owner, OperationName: name, Handle: r.Handler})
			if err != nil {
				return nil, err
			}
		}
	}
	return routes.Build(systemhttp.NewLayers())
}
