package factory

import (
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

func TestLocalTopologyWithLegacyPublicBaseURL(t *testing.T) {
	driver := NewLocalDriverFactory(nil, nil)
	spec := storage.StoreSpec{Config: map[string]any{"root": t.TempDir(), "publicBaseUrl": "https://old.example.test/app"}}
	store, err := driver.Open(t.Context(), "local", spec, storage.OpenOptions{SigningSecret: "topology-signing-secret"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(t.Context()); err != nil {
			t.Error(err)
		}
	})
	input := objectstore.PresignInput{Key: "docs/a.txt", Expires: time.Minute, ContentType: "text/plain"}
	upload, err := store.Blob.PresignPut(t.Context(), input)
	if err != nil || !strings.HasPrefix(upload.URL, "/api/v1/storage/direct/") {
		t.Fatalf("legacy local topology should issue a relative upload URL, err=%v", err)
	}
	if _, _, err := store.LocalTokens.VerifyAndWriteUpload(t.Context(), strings.TrimPrefix(upload.URL, "/api/v1/storage/direct/"), strings.NewReader("abc"), 3); err != nil {
		t.Fatal(err)
	}
	download, err := store.Blob.PresignGet(t.Context(), input)
	if err != nil || !strings.HasPrefix(download.URL, "/api/v1/storage/objects/") {
		t.Fatalf("legacy local topology should issue a relative download URL, err=%v", err)
	}
}
