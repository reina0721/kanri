package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/reina0721/kanri/backend/contracts/infra/doceditor"
)

func TestBuildSessionAndCallbackJWTVerification(t *testing.T) {
	const secret = "super-secret-onlyoffice-key-123"
	p := New(Deps{
		LoadSettings: func(context.Context) doceditor.RuntimeSettings {
			return doceditor.RuntimeSettings{
				Enabled:   true,
				Provider:  ProviderName,
				ServerURL: "http://onlyoffice.internal",
				PublicURL: "https://office.example.com",
				JWTSecret: secret,
				JWTHeader: "Authorization",
			}
		},
	})

	desc, err := p.BuildSession(context.Background(), doceditor.SessionRequest{
		SessionID:        "sess-1",
		DocumentKey:      "node1_v2_abc",
		SpaceID:          "sp-1",
		NodeID:           "node-1",
		Filename:         "Spec.docx",
		VersionNo:        2,
		DocumentFetchURL: "https://kanri.example.com/api/v1/blobs/stream?token=xyz",
		CallbackURL:      "https://kanri.example.com/api/v1/office-editor/callback/onlyoffice/tok123",
		UserAccountID:    "acc-1",
		UserDisplayName:  "Alice",
		Locale:           "zh-Hans",
		CanDownload:      false,
	})
	if err != nil {
		t.Fatalf("BuildSession failed: %v", err)
	}
	if desc.ScriptURL != "https://office.example.com/web-apps/apps/api/documents/api.js" {
		t.Fatalf("unexpected scriptUrl: %q", desc.ScriptURL)
	}
	if desc.EditorConfig["documentType"] != "word" {
		t.Fatalf("expected documentType=word, got %v", desc.EditorConfig["documentType"])
	}
	tokenStr, _ := desc.EditorConfig["token"].(string)
	if tokenStr == "" {
		t.Fatalf("expected signed HS256 JWT token on editorConfig")
	}
	parsed, err := jwt.Parse(tokenStr, func(tok *jwt.Token) (any, error) {
		return []byte(secret), nil
	}, jwt.WithValidMethods([]string{"HS256"}))
	if err != nil || !parsed.Valid {
		t.Fatalf("editorConfig JWT failed verification: %v", err)
	}

	// Verify header-signed callback (status 2 = save ready)
	cbPayload := map[string]any{
		"key":      "node1_v2_abc",
		"status":   2,
		"url":      "http://onlyoffice.internal/cache/doc.docx",
		"filetype": "docx",
		"users":    []string{"acc-1"},
	}
	hdrToken, err := signHS256Map(map[string]any{"payload": cbPayload}, secret)
	if err != nil {
		t.Fatalf("sign header token: %v", err)
	}
	rawBody, _ := json.Marshal(cbPayload)
	evt, err := p.ParseAndVerifyCallback(context.Background(), doceditor.CallbackHTTPRequest{
		Headers: map[string]string{"Authorization": "Bearer " + hdrToken},
		Body:    rawBody,
	})
	if err != nil {
		t.Fatalf("ParseAndVerifyCallback failed: %v", err)
	}
	if evt.Action != doceditor.CallbackSaveReady || evt.DocumentKey != "node1_v2_abc" || evt.DownloadURL != "http://onlyoffice.internal/cache/doc.docx" {
		t.Fatalf("unexpected callback event: %+v", evt)
	}

	// Forged secret must be rejected fail-closed
	badToken, _ := signHS256Map(map[string]any{"payload": cbPayload}, "wrong-secret")
	if _, err := p.ParseAndVerifyCallback(context.Background(), doceditor.CallbackHTTPRequest{
		Headers: map[string]string{"Authorization": "Bearer " + badToken},
		Body:    rawBody,
	}); err == nil {
		t.Fatalf("expected forged JWT callback to fail verification")
	}

	// Missing JWT must be rejected fail-closed
	if _, err := p.ParseAndVerifyCallback(context.Background(), doceditor.CallbackHTTPRequest{
		Headers: map[string]string{},
		Body:    rawBody,
	}); err == nil {
		t.Fatalf("expected unsigned callback to fail verification")
	}
}

func TestHealthCircuitBreakerAndRecovery(t *testing.T) {
	var healthy atomic.Bool
	healthy.Store(false)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthcheck" {
			if healthy.Load() {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("true"))
				return
			}
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("false"))
			return
		}
		if r.URL.Path == "/saved.docx" {
			w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
			_, _ = w.Write([]byte("PK\x03\x04mock-docx-bytes"))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	p := New(Deps{
		LoadSettings: func(context.Context) doceditor.RuntimeSettings {
			return doceditor.RuntimeSettings{
				Enabled:                 true,
				Provider:                ProviderName,
				ServerURL:               srv.URL,
				JWTSecret:               "test-secret",
				RequestTimeoutSeconds:   2,
				HealthCacheTTLSeconds:   1,
				CircuitFailureThreshold: 2,
				CircuitCooldownSeconds:  1,
			}
		},
	})

	// First two failures trip the circuit breaker (threshold=2)
	s1 := p.Health(context.Background())
	if s1.Healthy || s1.FallbackReason != doceditor.FallbackProviderOffline {
		t.Fatalf("expected offline on first failure, got %+v", s1)
	}
	p.mu.Lock()
	p.cachedHealthUntil = time.Time{}
	p.mu.Unlock()
	s2 := p.Health(context.Background())
	if s2.Healthy || s2.CircuitState != doceditor.CircuitOpen || s2.FallbackReason != doceditor.FallbackCircuitOpen {
		t.Fatalf("expected circuit_open after threshold failures, got %+v", s2)
	}

	// Bring server back up and run explicit Probe -> resets circuit to closed!
	healthy.Store(true)
	pr := p.Probe(context.Background())
	if !pr.Reachable || pr.CircuitState != doceditor.CircuitClosed {
		t.Fatalf("expected reachable closed circuit after recovery probe, got %+v", pr)
	}

	// Verify bounded document fetch succeeds and rejects oversized payloads
	data, _, err := p.FetchSavedDocument(context.Background(), srv.URL+"/saved.docx", 1024)
	if err != nil || len(data) == 0 {
		t.Fatalf("expected FetchSavedDocument success, got err=%v len=%d", err, len(data))
	}
	if _, _, err := p.FetchSavedDocument(context.Background(), srv.URL+"/saved.docx", 4); err == nil {
		t.Fatalf("expected FetchSavedDocument to reject body exceeding maxBytes")
	}
}
