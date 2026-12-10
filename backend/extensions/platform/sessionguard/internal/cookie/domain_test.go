package cookie

import (
	"errors"
	"testing"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
)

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

func TestLoadSettingsTransportSecurityValidation(t *testing.T) {
	// Default omits AUTH_SESSION_COOKIE_SECURE -> fail-closed SecureOnly.
	s, err := LoadSettings(t.Context(), fields{"SERVER_ENV": "prod", "SERVER_TLS_MODE": "proxy"})
	if err != nil || s.AllowInsecureHTTP {
		t.Fatalf("expected default secure-only settings, got %+v err=%v", s, err)
	}

	// Explicit false under proxy mode opts into plain-HTTP compatibility.
	s, err = LoadSettings(t.Context(), fields{"SERVER_ENV": "prod", "SERVER_TLS_MODE": "proxy", "AUTH_SESSION_COOKIE_SECURE": "false"})
	if err != nil || !s.AllowInsecureHTTP {
		t.Fatalf("expected allowInsecureHTTP under proxy, got %+v err=%v", s, err)
	}

	// Explicit false under direct TLS must fail closed at startup.
	_, err = LoadSettings(t.Context(), fields{"SERVER_ENV": "prod", "SERVER_TLS_MODE": "direct", "AUTH_SESSION_COOKIE_SECURE": "false"})
	var fieldErr *configport.FieldError
	if !errors.As(err, &fieldErr) || fieldErr.Field != "AUTH_SESSION_COOKIE_SECURE" {
		t.Fatalf("expected AUTH_SESSION_COOKIE_SECURE field error under direct TLS, got %v", err)
	}

	// Invalid value must fail closed.
	_, err = LoadSettings(t.Context(), fields{"AUTH_SESSION_COOKIE_SECURE": "maybe"})
	if !errors.As(err, &fieldErr) || fieldErr.Field != "AUTH_SESSION_COOKIE_SECURE" {
		t.Fatalf("expected AUTH_SESSION_COOKIE_SECURE field error for invalid bool, got %v", err)
	}
}
