package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOAuthExchangeAndPublishDedupCommit(t *testing.T) {
	var uploaded, committed bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/oauth/token":
			_ = r.ParseForm()
			if r.FormValue("client_id") != "sa_1" || r.FormValue("client_secret") != "sec_1" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "kr_sa_tok123", "expires_in": 3600})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/storage/blobs/check":
			var req struct {
				Hashes []string `json:"hashes"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			// Pretend first hash is missing, second is already deduped.
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"missing": req.Hashes[:1]}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/spaces/sp-1/sync/plan":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"planId": "plan-9"}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/storage/uploads":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
				"uploadId":    "up-1",
				"uploadGrant": map[string]any{"url": "/upload-target", "method": "PUT"},
			}})
		case r.Method == http.MethodPut && r.URL.Path == "/upload-target":
			uploaded = true
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/complete"):
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"ok": true}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/spaces/sp-1/sync/commit":
			committed = true
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"batchId": "batch-42"}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	tok, ttl, err := ExchangeClientCredentials(context.Background(), srv.URL, "sa_1", "sec_1", "spaces:write", 5*time.Second)
	if err != nil || tok != "kr_sa_tok123" || ttl != 3600 {
		t.Fatalf("oauth exchange failed: tok=%s ttl=%d err=%v", tok, ttl, err)
	}
	c := New(srv.URL, tok, 5*time.Second)
	files := []LocalFile{
		HashLocalFile("docs/a.md", []byte("# Doc A")),
		HashLocalFile("docs/b.md", []byte("# Doc B")),
	}
	sum, err := c.PublishFiles(context.Background(), "sp-1", "handbook", files, false)
	if err != nil {
		t.Fatalf("PublishFiles failed: %v", err)
	}
	if !uploaded || !committed || sum.BlobsUploaded != 1 || sum.BlobsDeduped != 1 || sum.BatchID != "batch-42" {
		t.Fatalf("unexpected publish summary: %+v uploaded=%v committed=%v", sum, uploaded, committed)
	}
}
