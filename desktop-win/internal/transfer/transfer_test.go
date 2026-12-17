package transfer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/reina0721/kanri/desktop-win/internal/api"
)

func TestUploadSingleUsesPlanFallbackGrant(t *testing.T) {
	var primaryHit, fallbackHit, completeHit atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/primary":
			primaryHit.Add(1)
			w.WriteHeader(http.StatusForbidden)
		case "/fallback":
			fallbackHit.Add(1)
			w.WriteHeader(http.StatusOK)
		case "/api/v1/storage/uploads/up1/complete":
			completeHit.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":{"sha256":"abc","sizeBytes":5,"mimeType":"text/plain"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	tmpFile := filepath.Join(t.TempDir(), "hello.txt")
	if err := os.WriteFile(tmpFile, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	c := api.NewClient(srv.URL, "pat", "cid")
	mgr := NewManager(c, nil, nil, nil)
	err := mgr.UploadBlob(context.Background(), "sp1", "hello.txt", tmpFile, "abc", "text/plain", 5, &api.PlanUploadGrant{
		SHA256:   "abc",
		UploadID: "up1",
		Mode:     "single",
		URL:      srv.URL + "/primary",
		Method:   http.MethodPut,
		FallbackGrant: &api.UploadGrant{
			URL:    srv.URL + "/fallback",
			Method: http.MethodPut,
		},
	})
	if err != nil {
		t.Fatalf("UploadBlob failed despite valid fallbackGrant: %v", err)
	}
	if primaryHit.Load() == 0 || fallbackHit.Load() == 0 || completeHit.Load() != 1 {
		t.Fatalf("unexpected hit counts: primary=%d fallback=%d complete=%d", primaryHit.Load(), fallbackHit.Load(), completeHit.Load())
	}
}

func TestPutBytesWithGrantReadsJSONRelayETagAndRejectsMissing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/relay-json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":{"etag":"relay-etag-123"}}`))
		case "/missing-etag":
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	c := api.NewClient(srv.URL, "pat", "cid")
	mgr := NewManager(c, nil, nil, nil)

	etag, err := mgr.putBytesWithGrant(context.Background(), []byte("chunk"), &api.UploadGrant{URL: srv.URL + "/relay-json"})
	if err != nil {
		t.Fatalf("expected relay JSON etag extraction to succeed, got %v", err)
	}
	if etag != "relay-etag-123" {
		t.Fatalf("expected relay-etag-123, got %q", etag)
	}

	if _, err := mgr.putBytesWithGrant(context.Background(), []byte("chunk"), &api.UploadGrant{URL: srv.URL + "/missing-etag"}); err == nil {
		t.Fatalf("expected error when both ETag header and JSON body etag are missing")
	}
}
