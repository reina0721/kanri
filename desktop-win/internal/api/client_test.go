package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNormalizeServerURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"198.13.52.209:5173", "http://198.13.52.209:5173"},
		{"198.13.52.209:5173/", "http://198.13.52.209:5173"},
		{"localhost:8080", "http://localhost:8080"},
		{"127.0.0.1:5173", "http://127.0.0.1:5173"},
		{"kb.example.com", "https://kb.example.com"},
		{"kb.example.com:443", "https://kb.example.com:443"},
		{"kb.example.com:8080", "http://kb.example.com:8080"},
		{"http://kb.example.com/", "http://kb.example.com"},
		{"https://198.13.52.209:5173/", "https://198.13.52.209:5173"},
	}
	for _, tc := range cases {
		if got := NormalizeServerURL(tc.in); got != tc.want {
			t.Errorf("NormalizeServerURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestFlexTimestampUnmarshal(t *testing.T) {
	var n1 TreeNode
	if err := json.Unmarshal([]byte(`{"nodeId":"n1","name":"Docs","kind":"folder","updatedAt":"2026-12-17T08:00:00Z"}`), &n1); err != nil {
		t.Fatalf("RFC3339 unmarshal failed: %v", err)
	}
	if n1.UpdatedAt <= 0 {
		t.Fatalf("expected positive unix ms from RFC3339, got %d", n1.UpdatedAt)
	}

	var n2 TreeNode
	if err := json.Unmarshal([]byte(`{"nodeId":"n2","name":"Notes","kind":"folder","updatedAt":1765958400000}`), &n2); err != nil {
		t.Fatalf("int64 unmarshal failed: %v", err)
	}
	if n2.UpdatedAt != 1765958400000 {
		t.Fatalf("expected 1765958400000, got %d", n2.UpdatedAt)
	}
}

func TestClientAppVersionHeaderAndOutdatedError(t *testing.T) {
	var gotHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Get("X-Kanri-App-Version")
		w.WriteHeader(http.StatusUpgradeRequired)
		_, _ = w.Write([]byte(`{"error":{"code":"desktop.client_outdated","message":"upgrade required","params":{"minVersion":"0.2.0","downloadUrl":"https://example.com/setup.exe"}}}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "cid")
	c.SetAppVersion("0.1.0-rc.19")
	_, err := c.GetManifest(context.Background(), "sp1", "", "", "", 10)
	if gotHeader != "0.1.0-rc.19" {
		t.Fatalf("expected X-Kanri-App-Version header 0.1.0-rc.19, got %q", gotHeader)
	}
	ae, ok := AsAPIError(err)
	if !ok {
		t.Fatalf("expected APIError, got %v", err)
	}
	outdated, minVer, dlURL := ae.IsClientOutdated()
	if !outdated || minVer != "0.2.0" || dlURL != "https://example.com/setup.exe" {
		t.Fatalf("unexpected IsClientOutdated result: outdated=%v min=%q dl=%q", outdated, minVer, dlURL)
	}
}

func TestRegisterClientFallsBackWhenLegacyServerRejectsInstallationID(t *testing.T) {
	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		var raw map[string]any
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if _, hasInstall := raw["installationId"]; hasInstall {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":"http.bad_request","message":"unknown field installationId"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"clientId":"cli_legacy_ok","deviceName":"MyPC"}}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "pat", "")
	reg, err := c.RegisterClient(context.Background(), RegisterClientRequest{
		InstallationID: "inst-uuid-1",
		DeviceName:     "MyPC",
		Platform:       "windows",
	})
	if err != nil {
		t.Fatalf("expected automatic fallback without installationId to succeed, got %v", err)
	}
	if reg.ClientID != "cli_legacy_ok" || attempts != 2 {
		t.Fatalf("unexpected result: reg=%+v attempts=%d", reg, attempts)
	}
}

func TestRegisterClientFallsBackWhenLegacyServerRejectsInstallationIDAndRevokedClientID(t *testing.T) {
	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		var raw map[string]any
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if _, hasInstall := raw["installationId"]; hasInstall {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":"http.bad_request","message":"unknown field installationId"}}`))
			return
		}
		if cid, _ := raw["clientId"].(string); cid == "cli_revoked_old" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"desktop.client_revoked","message":"revoked"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"clientId":"cli_fresh_new","deviceName":"MyPC"}}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "pat", "")
	reg, err := c.RegisterClient(context.Background(), RegisterClientRequest{
		ClientID:       "cli_revoked_old",
		InstallationID: "inst-uuid-1",
		DeviceName:     "MyPC",
		Platform:       "windows",
	})
	if err != nil {
		t.Fatalf("expected dual fallback (strip installationId then strip revoked clientId) to succeed, got %v", err)
	}
	if reg.ClientID != "cli_fresh_new" || attempts != 3 {
		t.Fatalf("unexpected result: reg=%+v attempts=%d", reg, attempts)
	}
}
