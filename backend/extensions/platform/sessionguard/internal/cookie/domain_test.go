package cookie

import "testing"

type fields map[string]string

func (f fields) Lookup(k string) (string, bool) { v, ok := f[k]; return v, ok }
func TestHostOnlyInDevelopmentAndCanonicalRootInStaging(t *testing.T) {
	for _, tc := range []struct{ env, want string }{{"", ""}, {"dev", ""}, {"stg", "example.test"}} {
		d, err := Domain(t.Context(), fields{"SERVER_ENV": tc.env, "SERVER_ROOT_URL": " .Example.Test "})
		if err != nil || d != tc.want {
			t.Fatalf("environment %q domain %q, error %v", tc.env, d, err)
		}
	}
}
