package accounts

import (
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
)

type passwordSection map[string]string

func (s passwordSection) Lookup(k string) (string, bool) { v, ok := s[k]; return v, ok }

func TestPasswordPolicyConfiguration(t *testing.T) {
	for _, v := range []passwordSection{nil, {"ACCOUNTS_PASSWORD_MEMORY_KIB": "", "ACCOUNTS_PASSWORD_TIME": "", "ACCOUNTS_PASSWORD_THREADS": "", "ACCOUNTS_PASSWORD_MAX_IN_FLIGHT": "0"}} {
		cfg, err := LoadPasswords(t.Context(), v)
		if err != nil || cfg.MemoryKiB != credentials.DefaultArgonMemory || cfg.Time != credentials.DefaultArgonTime || cfg.Threads != credentials.DefaultArgonThreads || cfg.MaxInFlight != 0 {
			t.Fatalf("unexpected defaults: %+v err=%v", cfg, err)
		}
	}
	cfg, err := LoadPasswords(t.Context(), passwordSection{
		"ACCOUNTS_PASSWORD_MEMORY_KIB":    "16384",
		"ACCOUNTS_PASSWORD_TIME":          "2",
		"ACCOUNTS_PASSWORD_THREADS":       "1",
		"ACCOUNTS_PASSWORD_MAX_IN_FLIGHT": "4",
	})
	if err != nil || cfg.MemoryKiB != 16384 || cfg.Time != 2 || cfg.Threads != 1 || cfg.MaxInFlight != 4 {
		t.Fatalf("explicit policy missed: %+v err=%v", cfg, err)
	}
	bad := map[string][]string{
		"ACCOUNTS_PASSWORD_MEMORY_KIB":    {"abc", "0", "512", "2097152"},
		"ACCOUNTS_PASSWORD_TIME":          {"abc", "0", "33"},
		"ACCOUNTS_PASSWORD_THREADS":       {"abc", "0", "17"},
		"ACCOUNTS_PASSWORD_MAX_IN_FLIGHT": {"abc", "-1", "9999999999999999999999999999"},
	}
	for k, values := range bad {
		for _, v := range values {
			_, err := LoadPasswords(t.Context(), passwordSection{k: v})
			var f *config.FieldError
			if !errors.As(err, &f) || f.Field != k {
				t.Fatalf("expected field error for %s=%q, got %v", k, v, err)
			}
		}
	}
	if _, err := RegisterPasswords(PasswordSettings{MemoryKiB: 512}, nil); err == nil {
		t.Fatal("direct embedding accepted invalid memory")
	}
}
