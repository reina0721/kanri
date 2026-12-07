package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/setup"
)

func TestFileStoreRedactsAndPreservesSecrets(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("KANRI_DATA_DIR", dir)
	t.Setenv("DATABASE_MODE", "")
	t.Setenv("DATABASE_URI", "")

	fs := NewFileStore(func(context.Context) (map[string]string, error) {
		return map[string]string{"KANRI_DATA_DIR": dir}, nil
	})

	initial := setup.ConfigDocument{
		Version: 1,
		Database: setup.DatabaseConfig{
			Mode:     "mongodb",
			URI:      "mongodb://127.0.0.1:27017/?replicaSet=kanri-rs",
			Name:     "kanri",
			Username: "admin",
			Password: "super-secret-db-password",
		},
		Cache: setup.CacheConfig{
			Mode:     "redis",
			Addr:     "127.0.0.1:6379",
			Password: "super-secret-redis-password",
			DB:       1,
		},
		ObjectStorage: setup.ObjectStorageConfig{
			Driver:          "s3",
			Endpoint:        "https://s3.example.test",
			Bucket:          "kanri-blobs",
			Region:          "auto",
			AccessKeyID:     "AKIA_TEST",
			SecretAccessKey: "super-secret-s3-key",
			PathStyle:       true,
		},
		SigningSecret: "fixed-signing-secret-hex",
	}
	if err := fs.Save(context.Background(), initial); err != nil {
		t.Fatalf("save initial config: %v", err)
	}

	// 1. LoadRedacted must never leak plaintext secrets in JSON serialization.
	redacted, err := fs.LoadRedacted(context.Background())
	if err != nil {
		t.Fatalf("load redacted: %v", err)
	}
	encoded, err := json.Marshal(redacted)
	if err != nil {
		t.Fatalf("marshal redacted: %v", err)
	}
	body := string(encoded)
	for _, secret := range []string{"super-secret-db-password", "super-secret-redis-password", "super-secret-s3-key", "fixed-signing-secret-hex"} {
		if strings.Contains(body, secret) {
			t.Fatalf("redacted response leaked secret %q: %s", secret, body)
		}
	}
	if !redacted.Database.HasPassword || !redacted.Cache.HasPassword || !redacted.ObjectStorage.HasSecretAccessKey {
		t.Fatalf("expected secret presence flags true, got %+v", redacted)
	}

	// 2. UpdatePreservingSecrets with blank password fields preserves stored secrets and signing secret.
	patch := setup.ConfigDocument{
		Database: setup.DatabaseConfig{
			Mode:     "mongodb",
			URI:      "mongodb://127.0.0.1:27017/?replicaSet=kanri-rs",
			Name:     "kanri_v2",
			Username: "admin",
		},
		Cache: setup.CacheConfig{
			Mode: "redis",
			Addr: "127.0.0.1:6379",
			DB:   2,
		},
		ObjectStorage: setup.ObjectStorageConfig{
			Driver:      "s3",
			Endpoint:    "https://s3.example.test",
			Bucket:      "kanri-blobs-v2",
			Region:      "auto",
			AccessKeyID: "AKIA_TEST",
			PathStyle:   true,
		},
	}
	resolved, err := fs.ResolveForProbe(context.Background(), patch)
	if err != nil {
		t.Fatalf("resolve for probe: %v", err)
	}
	if resolved.Database.Password != "super-secret-db-password" || resolved.Cache.Password != "super-secret-redis-password" || resolved.ObjectStorage.SecretAccessKey != "super-secret-s3-key" {
		t.Fatalf("ResolveForProbe failed to preserve secrets: %+v", resolved)
	}

	if _, err := fs.UpdatePreservingSecrets(context.Background(), patch); err != nil {
		t.Fatalf("update preserving secrets: %v", err)
	}
	persisted, err := ReadConfigFile(dir)
	if err != nil || persisted == nil {
		t.Fatalf("read persisted config: %v", err)
	}
	if persisted.Database.Name != "kanri_v2" || persisted.Database.Password != "super-secret-db-password" || persisted.SigningSecret != "fixed-signing-secret-hex" || persisted.ObjectStorage.Bucket != "kanri-blobs-v2" || persisted.ObjectStorage.SecretAccessKey != "super-secret-s3-key" {
		t.Fatalf("persisted config did not merge cleanly: %+v", persisted)
	}

	// 3. Env override detection flags active process env overrides.
	t.Setenv("DATABASE_URI", "mongodb://override.example:27017")
	overridden, err := fs.LoadRedacted(context.Background())
	if err != nil {
		t.Fatalf("load redacted with env override: %v", err)
	}
	foundOverride := false
	for _, k := range overridden.EnvOverrides {
		if k == "DATABASE_URI" {
			foundOverride = true
		}
	}
	if !foundOverride {
		t.Fatalf("expected DATABASE_URI in EnvOverrides, got %v", overridden.EnvOverrides)
	}
}
