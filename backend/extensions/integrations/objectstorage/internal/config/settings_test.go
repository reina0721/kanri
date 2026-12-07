package config

import (
	"context"
	"errors"
	"testing"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
)

func TestLoadDefaultsAndValidation(t *testing.T) {
	t.Run("defaults to local driver on empty section", func(t *testing.T) {
		got, err := Load(t.Context(), configport.Values{})
		if err != nil {
			t.Fatalf("Load empty: %v", err)
		}
		if got.Driver != DriverLocal {
			t.Fatalf("Driver = %q, want %q", got.Driver, DriverLocal)
		}
	})

	t.Run("parses complete remote configuration", func(t *testing.T) {
		got, err := Load(t.Context(), configport.Values{
			"OBJECT_STORAGE_DRIVER":            "s3",
			"OBJECT_STORAGE_ENDPOINT":          "https://storage.example.test",
			"OBJECT_STORAGE_BUCKET":            "media-bucket",
			"OBJECT_STORAGE_REGION":            "auto",
			"OBJECT_STORAGE_ACCESS_KEY_ID":     "key-id",
			"OBJECT_STORAGE_SECRET_ACCESS_KEY": "key-secret",
			"OBJECT_STORAGE_PATH_STYLE":        "true",
			"OBJECT_STORAGE_PUBLIC_BASE_URL":   "https://cdn.example.test/",
			"OBJECT_STORAGE_SIGNING_SECRET":    "super-secret",
			"OBJECT_STORAGE_DEPENDENCY_POLICY": `{"timeout":"5s","maxInFlight":16,"failures":5,"openFor":"30s"}`,
		})
		if err != nil {
			t.Fatalf("Load remote: %v", err)
		}
		if got.Driver != DriverS3 || !got.PathStyle || got.PublicBaseURL != "https://cdn.example.test" {
			t.Fatalf("unexpected settings: %+v", got)
		}
		if got.Budget.MaxInFlight != 16 || got.Budget.Failures != 5 {
			t.Fatalf("unexpected budget: %+v", got.Budget)
		}
	})

	for _, tc := range []struct {
		name  string
		vals  configport.Values
		field string
	}{
		{"invalid driver", configport.Values{"OBJECT_STORAGE_DRIVER": "ftp"}, "OBJECT_STORAGE_DRIVER"},
		{"invalid endpoint", configport.Values{"OBJECT_STORAGE_ENDPOINT": "ftp://bad"}, "OBJECT_STORAGE_ENDPOINT"},
		{"invalid path style", configport.Values{"OBJECT_STORAGE_PATH_STYLE": "maybe"}, "OBJECT_STORAGE_PATH_STYLE"},
		{"invalid public base url", configport.Values{"OBJECT_STORAGE_PUBLIC_BASE_URL": "not-a-url"}, "OBJECT_STORAGE_PUBLIC_BASE_URL"},
		{"invalid local root", configport.Values{"OBJECT_STORAGE_LOCAL_ROOT": "/tmp/bad\x00dir"}, "OBJECT_STORAGE_LOCAL_ROOT"},
		{"invalid policy", configport.Values{"OBJECT_STORAGE_DEPENDENCY_POLICY": "{"}, "OBJECT_STORAGE_DEPENDENCY_POLICY"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load(context.Background(), tc.vals)
			var fieldErr *configport.FieldError
			if !errors.As(err, &fieldErr) || fieldErr.Field != tc.field {
				t.Fatalf("expected FieldError(%q), got %v", tc.field, err)
			}
		})
	}
}
