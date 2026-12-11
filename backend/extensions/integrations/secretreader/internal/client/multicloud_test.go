package client

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
)

func TestMultiCloudSecretProvidersVaultAzureGCPAndK8s(t *testing.T) {
	// 1. HashiCorp Vault KV v2 + AppRole login + Describe metadata
	vaultSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/auth/approle/login":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"auth": map[string]any{"client_token": "vt-123", "lease_duration": 3600},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/kv/data/kanri/db":
			if r.Header.Get("X-Vault-Token") != "vt-123" || r.Header.Get("X-Vault-Namespace") != "corp" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"data": map[string]any{"dsn": "postgres://vault"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/kv/metadata/kanri/db":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"current_version": 3, "versions": map[string]any{"1": map[string]any{}, "2": map[string]any{}, "3": map[string]any{}}},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(vaultSrv.Close)

	vr := NewProviderReader(ProviderOptions{
		Provider:  "vault",
		Endpoint:  vaultSrv.URL,
		Namespace: "corp",
		MountPath: "kv",
		KVVersion: 2,
		KeyID:     "role-1",
		KeySecret: "sec-1",
	}, map[string]string{"db": "kanri/db"}, vaultSrv.Client(), nil)
	if !vr.Configured() {
		t.Fatal("vault reader must be configured")
	}
	vTxt, err := vr.ReadResource(t.Context(), "db")
	if err != nil || vTxt.State != secrets.Present || vTxt.Value != `{"dsn":"postgres://vault"}` {
		t.Fatalf("vault read = (%+v, %v)", vTxt, err)
	}
	if insp, ok := vr.(secrets.Inspector); !ok || insp.Provider() != "hashicorp_vault" {
		t.Fatalf("unexpected vault provider inspector: %v", ok)
	} else if st, err := insp.DescribeResource(t.Context(), "db"); err != nil || st.CurrentVersion != "v3" || st.VersionCount != 3 {
		t.Fatalf("vault describe = (%+v, %v)", st, err)
	}

	// 2. Azure Key Vault
	azSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer az-tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/secrets/kanri-smtp" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         "https://vault.azure.net/secrets/kanri-smtp/ver99",
				"value":      `{"password":"az-pw"}`,
				"attributes": map[string]any{"created": 1700000000, "updated": 1700000100},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(azSrv.Close)

	azr := NewProviderReader(ProviderOptions{
		Provider:  "azure",
		Endpoint:  azSrv.URL,
		AuthToken: "az-tok",
	}, map[string]string{"smtp": "kanri-smtp"}, azSrv.Client(), nil)
	azTxt, err := azr.ReadResource(t.Context(), "smtp")
	if err != nil || azTxt.State != secrets.Present || azTxt.Value != `{"password":"az-pw"}` {
		t.Fatalf("azure read = (%+v, %v)", azTxt, err)
	}

	// 3. GCP Secret Manager
	gcpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer gcp-tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/v1/projects/my-proj/secrets/kanri-kek/versions/latest:access" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"payload": map[string]any{"data": base64.StdEncoding.EncodeToString([]byte(`{"kek":"gcp-val"}`))},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(gcpSrv.Close)

	gcpr := NewProviderReader(ProviderOptions{
		Provider:  "gcp",
		Endpoint:  gcpSrv.URL,
		Region:    "my-proj",
		AuthToken: "gcp-tok",
	}, map[string]string{"kek": "kanri-kek"}, gcpSrv.Client(), nil)
	gcpTxt, err := gcpr.ReadResource(t.Context(), "kek")
	if err != nil || gcpTxt.State != secrets.Present || gcpTxt.Value != `{"kek":"gcp-val"}` {
		t.Fatalf("gcp read = (%+v, %v)", gcpTxt, err)
	}

	// 4. Kubernetes Secret (both os.Root projected mount AND REST API)
	mountDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(mountDir, "app.json"), []byte(`{"token":"k8s-mount"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	k8sMount := NewProviderReader(ProviderOptions{
		Provider:  "k8s",
		MountPath: mountDir,
	}, map[string]string{"app": "app.json"}, nil, nil)
	kmTxt, err := k8sMount.ReadResource(t.Context(), "app")
	if err != nil || kmTxt.State != secrets.Present || kmTxt.Value != `{"token":"k8s-mount"}` {
		t.Fatalf("k8s mount read = (%+v, %v)", kmTxt, err)
	}

	k8sSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sa-tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/api/v1/namespaces/prod/secrets/kanri-sec" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]string{"apiKey": base64.StdEncoding.EncodeToString([]byte("k8s-api-secret"))},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(k8sSrv.Close)

	k8sAPI := NewProviderReader(ProviderOptions{
		Provider:  "k8s",
		Endpoint:  k8sSrv.URL,
		Namespace: "prod",
		AuthToken: "sa-tok",
	}, map[string]string{"sec": "kanri-sec"}, k8sSrv.Client(), nil)
	kaTxt, err := k8sAPI.ReadResource(t.Context(), "sec")
	if err != nil || kaTxt.State != secrets.Present || kaTxt.Value != `{"apiKey":"k8s-api-secret"}` {
		t.Fatalf("k8s api read = (%+v, %v)", kaTxt, err)
	}
}
