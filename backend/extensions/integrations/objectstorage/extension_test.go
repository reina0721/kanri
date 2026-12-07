package objectstorage_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/extensions/integrations/objectstorage"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type unitRecorder struct {
	units []host.Unit
}

func (r *unitRecorder) Add(u host.Unit) error {
	r.units = append(r.units, u)
	return nil
}

func TestBindLocalLifecycleOpensAndClosesRootInHost(t *testing.T) {
	rootDir := t.TempDir()
	cfg, err := objectstorage.Load(t.Context(), configport.Values{
		"OBJECT_STORAGE_DRIVER":          "local",
		"OBJECT_STORAGE_LOCAL_ROOT":      rootDir,
		"OBJECT_STORAGE_PUBLIC_BASE_URL": "https://cdn.example.test",
		"OBJECT_STORAGE_SIGNING_SECRET":  "test-signing-key",
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	var rec unitRecorder
	ports, err := objectstorage.Bind(objectstorage.Inputs{
		Units:    &rec,
		Settings: cfg,
		HTTP:     &http.Client{},
	})
	if err != nil {
		t.Fatalf("Bind: %v", err)
	}
	if len(rec.units) != 1 {
		t.Fatalf("expected 1 lifecycle unit, got %d", len(rec.units))
	}

	// Before Init, root must NOT be opened yet (thin entry invariant).
	if _, err := ports.Store.HeadObject(t.Context(), "before/init"); !errors.Is(err, objectstore.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable before host Init, got %v", err)
	}

	app, err := host.New(host.Plan{Units: rec.units}, host.Options{ShutdownTimeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("host.New: %v", err)
	}
	if err := app.Start(t.Context()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}

	// After Init, storage and local token verification work.
	grant, err := ports.Store.PresignPut(t.Context(), objectstore.PresignInput{
		Key:         "clips/a.txt",
		Expires:     time.Minute,
		ContentType: "text/plain",
	})
	if err != nil {
		t.Fatalf("PresignPut: %v", err)
	}
	token := strings.TrimPrefix(grant.URL, "https://cdn.example.test/api/v1/storage/direct/")
	if _, n, err := ports.LocalTokens.VerifyAndWriteUpload(t.Context(), token, strings.NewReader("hello"), 5); err != nil || n != 5 {
		t.Fatalf("VerifyAndWriteUpload: n=%d err=%v", n, err)
	}

	if err := app.Stop(context.Background()); err != nil {
		t.Fatalf("app.Stop: %v", err)
	}
	// After Stop, os.Root is closed so further calls return ErrUnavailable.
	if _, err := ports.Store.HeadObject(t.Context(), "clips/a.txt"); !errors.Is(err, objectstore.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable after Stop, got %v", err)
	}
}

func TestBindRemoteDriverProvidesNonNilLocalTokens(t *testing.T) {
	cfg, err := objectstorage.Load(t.Context(), configport.Values{
		"OBJECT_STORAGE_DRIVER": "s3",
		"OBJECT_STORAGE_BUCKET": "my-bucket",
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var rec unitRecorder
	ports, err := objectstorage.Bind(objectstorage.Inputs{
		Units:    &rec,
		Settings: cfg,
		HTTP:     &http.Client{},
	})
	if err != nil {
		t.Fatalf("Bind: %v", err)
	}
	if ports.Store == nil || ports.LocalTokens == nil {
		t.Fatalf("expected non-nil Store and LocalTokens ports")
	}
	if _, err := ports.LocalTokens.VerifyToken("any", time.Now()); !errors.Is(err, objectstore.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable for local tokens on remote driver, got %v", err)
	}
}
