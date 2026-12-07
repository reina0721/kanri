package compat_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/catalog/serverfull"
	"github.com/reina0721/kanri/backend/tests/compat/fixtures"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
)

// TestModernRouterCoverage starts the real serverfull catalog against MongoDB and
// confirms every declared modern /api/v1 and probe route answers OPTIONS with exact Allow methods.
func TestModernRouterCoverage(t *testing.T) {
	_, db := mongotest.MongoDatabase(t, 0)
	server := fixtures.Start(t, "dev", db)

	type declaredRoute struct {
		method   string
		template string
	}
	var declared []declaredRoute
	samplePaths := make(map[string]struct{})
	catalog := serverfull.Catalog()
	for _, m := range catalog.Manifests {
		for _, u := range m.Units {
			if !slices.Contains(catalog.Profile.Selected, u.ID) {
				continue
			}
			for _, c := range u.Contributes {
				if c.Slot != "transport.http.routes" {
					continue
				}
				for _, id := range c.IDs {
					method, p, ok := strings.Cut(id, " ")
					if !ok {
						t.Fatalf("malformed route id %q", id)
					}
					declared = append(declared, declaredRoute{method: method, template: p})
					samplePaths[samplePath(p)] = struct{}{}
				}
			}
		}
	}
	for p := range samplePaths {
		var methods []string
		for _, r := range declared {
			if routeTemplateMatches(r.template, p) {
				methods = append(methods, r.method)
				if r.method == http.MethodGet {
					methods = append(methods, http.MethodHead)
				}
			}
		}
		slices.Sort(methods)
		methods = slices.Compact(methods)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodOptions, server.URL+p, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		actual := strings.Split(resp.Header.Get("Allow"), ", ")
		slices.Sort(actual)
		if resp.StatusCode != http.StatusOK || !slices.Equal(actual, methods) {
			t.Errorf("%s: status=%d Allow=%v, want 200 %v", p, resp.StatusCode, actual, methods)
		}
	}
}

func routeTemplateMatches(tmpl, concrete string) bool {
	ts := strings.Split(tmpl, "/")
	cs := strings.Split(concrete, "/")
	if len(ts) != len(cs) {
		return false
	}
	for i := range ts {
		if strings.HasPrefix(ts[i], "{") && strings.HasSuffix(ts[i], "}") {
			if cs[i] == "" {
				return false
			}
			continue
		}
		if ts[i] != cs[i] {
			return false
		}
	}
	return true
}

func samplePath(tmpl string) string {
	var out strings.Builder
	for i := 0; i < len(tmpl); {
		if tmpl[i] == '{' {
			end := strings.IndexByte(tmpl[i:], '}')
			if end > 0 {
				out.WriteString("sample")
				i += end + 1
				continue
			}
		}
		out.WriteByte(tmpl[i])
		i++
	}
	return out.String()
}
