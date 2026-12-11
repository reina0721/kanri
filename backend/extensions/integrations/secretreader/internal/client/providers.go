package client

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
)

// ProviderOptions carries vendor-neutral credentials and coordinates for multi-cloud secret backends.
type ProviderOptions struct {
	Provider  string // "aws" | "vault" | "azure" | "gcp" | "k8s" (empty auto-detects aws)
	Region    string
	KeyID     string // AWS access key / Vault role_id / Azure client_id / GCP project
	KeySecret string // AWS secret key / Vault secret_id / Azure client_secret / Azure tenant:secret
	Endpoint  string // Vault addr / Azure vault URL / GCP endpoint / K8s API URL
	Namespace string // Vault namespace / Azure tenant_id / K8s namespace
	AuthToken string // Vault token / Azure or GCP bearer token / K8s SA token
	MountPath string // Vault KV mount (default "secret") / K8s projected volume mount root
	KVVersion int    // Vault KV version (1 or 2, default 2)
}

type providerAdapter interface {
	Configured() bool
	ProviderName() string
	GetString(ctx context.Context, name string) (string, bool, error)
	Describe(ctx context.Context, logical, physical string) (secrets.ResourceStatus, error)
}

func (c Client) ProviderName() string {
	if c.Configured() {
		return "aws_secrets_manager"
	}
	return "none"
}

func noRedirectClient(borrowed *http.Client) *http.Client {
	if borrowed == nil {
		return nil
	}
	return &http.Client{
		Transport: borrowed.Transport,
		Timeout:   borrowed.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func buildProviderAdapter(opts ProviderOptions, borrowed *http.Client) providerAdapter {
	switch strings.ToLower(strings.TrimSpace(opts.Provider)) {
	case "vault":
		return newVaultAdapter(opts, borrowed)
	case "azure":
		return newAzureKeyVaultAdapter(opts, borrowed)
	case "gcp":
		return newGCPSecretManagerAdapter(opts, borrowed)
	case "k8s":
		return newK8sSecretAdapter(opts, borrowed)
	default:
		return New(opts.Region, opts.KeyID, opts.KeySecret, borrowed)
	}
}

// --- HashiCorp Vault KV v1/v2 REST Adapter (Zero MPL-2.0 dependency) ---

type vaultAdapter struct {
	endpoint  string
	namespace string
	mount     string
	kvVersion int
	roleID    string
	secretID  string
	http      *http.Client

	mu        sync.Mutex
	token     string
	expiresAt time.Time
}

func newVaultAdapter(opts ProviderOptions, borrowed *http.Client) *vaultAdapter {
	mount := strings.Trim(strings.TrimSpace(opts.MountPath), "/")
	if mount == "" {
		mount = "secret"
	}
	kv := opts.KVVersion
	if kv != 1 {
		kv = 2
	}
	return &vaultAdapter{
		endpoint:  strings.TrimRight(strings.TrimSpace(opts.Endpoint), "/"),
		namespace: strings.TrimSpace(opts.Namespace),
		mount:     mount,
		kvVersion: kv,
		roleID:    strings.TrimSpace(opts.KeyID),
		secretID:  strings.TrimSpace(opts.KeySecret),
		http:      noRedirectClient(borrowed),
		token:     strings.TrimSpace(opts.AuthToken),
	}
}

func (v *vaultAdapter) ProviderName() string {
	if v.Configured() {
		return "hashicorp_vault"
	}
	return "none"
}

func (v *vaultAdapter) Configured() bool {
	if v == nil || v.endpoint == "" || v.http == nil {
		return false
	}
	v.mu.Lock()
	hasStatic := v.token != ""
	v.mu.Unlock()
	return hasStatic || (v.roleID != "" && v.secretID != "")
}

func (v *vaultAdapter) resolveToken(ctx context.Context) (string, error) {
	v.mu.Lock()
	if v.token != "" && (v.expiresAt.IsZero() || time.Now().Before(v.expiresAt)) {
		tok := v.token
		v.mu.Unlock()
		return tok, nil
	}
	v.mu.Unlock()
	if v.roleID == "" || v.secretID == "" {
		return "", errors.New("vault auth token not configured")
	}
	payload, _ := json.Marshal(map[string]string{"role_id": v.roleID, "secret_id": v.secretID})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.endpoint+"/v1/auth/approle/login", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if v.namespace != "" {
		req.Header.Set("X-Vault-Namespace", v.namespace)
	}
	resp, err := v.http.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }() // Close Vault login response body after decoding auth lease.
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("vault approle login failed: http %d", resp.StatusCode)
	}
	var loginResp struct {
		Auth struct {
			ClientToken   string `json:"client_token"`
			LeaseDuration int    `json:"lease_duration"`
		} `json:"auth"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&loginResp); err != nil {
		return "", err
	}
	if loginResp.Auth.ClientToken == "" {
		return "", errors.New("vault approle login returned empty client token")
	}
	ttl := time.Duration(loginResp.Auth.LeaseDuration) * time.Second
	if ttl > 2*time.Minute {
		ttl -= time.Minute
	} else if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	v.mu.Lock()
	v.token = loginResp.Auth.ClientToken
	v.expiresAt = time.Now().Add(ttl)
	v.mu.Unlock()
	return loginResp.Auth.ClientToken, nil
}

func (v *vaultAdapter) GetString(ctx context.Context, secretPath string) (string, bool, error) {
	tok, err := v.resolveToken(ctx)
	if err != nil {
		return "", false, err
	}
	clean := strings.TrimPrefix(strings.TrimSpace(secretPath), "/")
	target := v.endpoint + "/v1/" + v.mount + "/" + clean
	if v.kvVersion == 2 {
		target = v.endpoint + "/v1/" + v.mount + "/data/" + clean
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("X-Vault-Token", tok)
	if v.namespace != "" {
		req.Header.Set("X-Vault-Namespace", v.namespace)
	}
	resp, err := v.http.Do(req)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = resp.Body.Close() }() // Close Vault secret response body after reading payload.
	if resp.StatusCode == http.StatusNotFound {
		return "", false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("vault secret read failed: http %d", resp.StatusCode)
	}
	var body struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&body); err != nil {
		return "", false, err
	}
	if v.kvVersion == 2 {
		var kv2 struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(body.Data, &kv2); err != nil {
			return "", false, err
		}
		if len(kv2.Data) == 0 || string(kv2.Data) == "null" {
			return "", false, nil
		}
		return string(kv2.Data), true, nil
	}
	if len(body.Data) == 0 || string(body.Data) == "null" {
		return "", false, nil
	}
	return string(body.Data), true, nil
}

func (v *vaultAdapter) Describe(ctx context.Context, logical, physical string) (secrets.ResourceStatus, error) {
	st := secrets.ResourceStatus{Resource: logical, Bound: physical != "", Status: "healthy"}
	if v.kvVersion != 2 {
		return st, nil
	}
	tok, err := v.resolveToken(ctx)
	if err != nil {
		st.Status = "error"
		st.Error = "vault_auth_failed"
		return st, err
	}
	clean := strings.TrimPrefix(strings.TrimSpace(physical), "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.endpoint+"/v1/"+v.mount+"/metadata/"+clean, nil)
	if err != nil {
		st.Status = "error"
		st.Error = "provider_describe_failed"
		return st, err
	}
	req.Header.Set("X-Vault-Token", tok)
	if v.namespace != "" {
		req.Header.Set("X-Vault-Namespace", v.namespace)
	}
	resp, err := v.http.Do(req)
	if err != nil {
		st.Status = "error"
		st.Error = "provider_describe_failed"
		return st, err
	}
	defer func() { _ = resp.Body.Close() }() // Close Vault metadata response body after decoding.
	if resp.StatusCode == http.StatusNotFound {
		st.Status = "absent"
		return st, nil
	}
	if resp.StatusCode != http.StatusOK {
		st.Status = "error"
		st.Error = "provider_describe_failed"
		return st, fmt.Errorf("vault metadata failed: http %d", resp.StatusCode)
	}
	var meta struct {
		Data struct {
			CurrentVersion int            `json:"current_version"`
			CreatedTime    string         `json:"created_time"`
			UpdatedTime    string         `json:"updated_time"`
			Versions       map[string]any `json:"versions"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&meta); err == nil {
		if meta.Data.CurrentVersion > 0 {
			st.CurrentVersion = fmt.Sprintf("v%d", meta.Data.CurrentVersion)
		}
		st.VersionCount = len(meta.Data.Versions)
		if t, parseErr := time.Parse(time.RFC3339Nano, meta.Data.CreatedTime); parseErr == nil {
			u := t.UTC()
			st.CreatedAt = &u
		}
		if t, parseErr := time.Parse(time.RFC3339Nano, meta.Data.UpdatedTime); parseErr == nil {
			u := t.UTC()
			st.LastChangedAt = &u
		}
	}
	return st, nil
}

// --- Azure Key Vault REST Adapter (API 7.4, Bearer or OAuth2 Client Credentials) ---

type azureKeyVaultAdapter struct {
	vaultURL     string
	tenantID     string
	clientID     string
	clientSecret string
	http         *http.Client

	mu        sync.Mutex
	token     string
	expiresAt time.Time
}

func newAzureKeyVaultAdapter(opts ProviderOptions, borrowed *http.Client) *azureKeyVaultAdapter {
	return &azureKeyVaultAdapter{
		vaultURL:     strings.TrimRight(strings.TrimSpace(opts.Endpoint), "/"),
		tenantID:     strings.TrimSpace(opts.Namespace),
		clientID:     strings.TrimSpace(opts.KeyID),
		clientSecret: strings.TrimSpace(opts.KeySecret),
		http:         noRedirectClient(borrowed),
		token:        strings.TrimSpace(opts.AuthToken),
	}
}

func (a *azureKeyVaultAdapter) ProviderName() string {
	if a.Configured() {
		return "azure_key_vault"
	}
	return "none"
}

func (a *azureKeyVaultAdapter) Configured() bool {
	if a == nil || a.vaultURL == "" || a.http == nil {
		return false
	}
	a.mu.Lock()
	hasStatic := a.token != ""
	a.mu.Unlock()
	return hasStatic || (a.tenantID != "" && a.clientID != "" && a.clientSecret != "")
}

func (a *azureKeyVaultAdapter) resolveToken(ctx context.Context) (string, error) {
	a.mu.Lock()
	if a.token != "" && (a.expiresAt.IsZero() || time.Now().Before(a.expiresAt)) {
		tok := a.token
		a.mu.Unlock()
		return tok, nil
	}
	a.mu.Unlock()
	if a.tenantID == "" || a.clientID == "" || a.clientSecret == "" {
		return "", errors.New("azure key vault credentials not configured")
	}
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {a.clientID},
		"client_secret": {a.clientSecret},
		"scope":         {"https://vault.azure.net/.default"},
	}
	tokenURL := fmt.Sprintf("https://login.microsoftonline.com/%s/oauth2/v2.0/token", url.PathEscape(a.tenantID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := a.http.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }() // Close Azure OAuth2 response body after decoding access token.
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("azure oauth2 token failed: http %d", resp.StatusCode)
	}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return "", err
	}
	if out.AccessToken == "" {
		return "", errors.New("azure oauth2 returned empty access token")
	}
	ttl := time.Duration(max(out.ExpiresIn-60, 60)) * time.Second
	a.mu.Lock()
	a.token = out.AccessToken
	a.expiresAt = time.Now().Add(ttl)
	a.mu.Unlock()
	return out.AccessToken, nil
}

func (a *azureKeyVaultAdapter) GetString(ctx context.Context, name string) (string, bool, error) {
	tok, err := a.resolveToken(ctx)
	if err != nil {
		return "", false, err
	}
	target := fmt.Sprintf("%s/secrets/%s?api-version=7.4", a.vaultURL, url.PathEscape(strings.TrimSpace(name)))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := a.http.Do(req)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = resp.Body.Close() }() // Close Azure Key Vault response body after reading secret value.
	if resp.StatusCode == http.StatusNotFound {
		return "", false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("azure key vault read failed: http %d", resp.StatusCode)
	}
	var body struct {
		Value *string `json:"value"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&body); err != nil {
		return "", false, err
	}
	if body.Value == nil {
		return "", false, nil
	}
	return *body.Value, true, nil
}

func (a *azureKeyVaultAdapter) Describe(ctx context.Context, logical, physical string) (secrets.ResourceStatus, error) {
	st := secrets.ResourceStatus{Resource: logical, Bound: physical != "", Status: "healthy"}
	tok, err := a.resolveToken(ctx)
	if err != nil {
		st.Status = "error"
		st.Error = "azure_auth_failed"
		return st, err
	}
	target := fmt.Sprintf("%s/secrets/%s?api-version=7.4", a.vaultURL, url.PathEscape(strings.TrimSpace(physical)))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		st.Status = "error"
		st.Error = "provider_describe_failed"
		return st, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := a.http.Do(req)
	if err != nil {
		st.Status = "error"
		st.Error = "provider_describe_failed"
		return st, err
	}
	defer func() { _ = resp.Body.Close() }() // Close Azure describe response body after decoding metadata.
	if resp.StatusCode == http.StatusNotFound {
		st.Status = "absent"
		return st, nil
	}
	if resp.StatusCode != http.StatusOK {
		st.Status = "error"
		st.Error = "provider_describe_failed"
		return st, fmt.Errorf("azure key vault describe failed: http %d", resp.StatusCode)
	}
	var body struct {
		ID         string `json:"id"`
		Attributes struct {
			Created int64 `json:"created"`
			Updated int64 `json:"updated"`
		} `json:"attributes"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err == nil {
		if body.ID != "" {
			st.CurrentVersion = path.Base(body.ID)
			st.VersionCount = 1
		}
		if body.Attributes.Created > 0 {
			u := time.Unix(body.Attributes.Created, 0).UTC()
			st.CreatedAt = &u
		}
		if body.Attributes.Updated > 0 {
			u := time.Unix(body.Attributes.Updated, 0).UTC()
			st.LastChangedAt = &u
		}
	}
	return st, nil
}

// --- GCP Secret Manager v1 REST Adapter ---

type gcpSecretManagerAdapter struct {
	endpoint string
	project  string
	token    string
	http     *http.Client
}

func newGCPSecretManagerAdapter(opts ProviderOptions, borrowed *http.Client) *gcpSecretManagerAdapter {
	ep := strings.TrimRight(strings.TrimSpace(opts.Endpoint), "/")
	if ep == "" {
		ep = "https://secretmanager.googleapis.com"
	}
	project := strings.TrimSpace(opts.Region)
	if project == "" {
		project = strings.TrimSpace(opts.KeyID)
	}
	return &gcpSecretManagerAdapter{
		endpoint: ep,
		project:  project,
		token:    strings.TrimSpace(opts.AuthToken),
		http:     noRedirectClient(borrowed),
	}
}

func (g *gcpSecretManagerAdapter) ProviderName() string {
	if g.Configured() {
		return "gcp_secret_manager"
	}
	return "none"
}

func (g *gcpSecretManagerAdapter) Configured() bool {
	return g != nil && g.project != "" && g.token != "" && g.http != nil
}

func (g *gcpSecretManagerAdapter) secretVersionPath(name string) string {
	clean := strings.TrimPrefix(strings.TrimSpace(name), "/")
	if strings.HasPrefix(clean, "projects/") {
		if !strings.Contains(clean, "/versions/") {
			clean += "/versions/latest"
		}
		return clean
	}
	return fmt.Sprintf("projects/%s/secrets/%s/versions/latest", url.PathEscape(g.project), url.PathEscape(clean))
}

func (g *gcpSecretManagerAdapter) GetString(ctx context.Context, name string) (string, bool, error) {
	target := fmt.Sprintf("%s/v1/%s:access", g.endpoint, g.secretVersionPath(name))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Authorization", "Bearer "+g.token)
	resp, err := g.http.Do(req)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = resp.Body.Close() }() // Close GCP Secret Manager response body after decoding payload.
	if resp.StatusCode == http.StatusNotFound {
		return "", false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("gcp secret manager access failed: http %d", resp.StatusCode)
	}
	var body struct {
		Payload struct {
			Data string `json:"data"`
		} `json:"payload"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&body); err != nil {
		return "", false, err
	}
	raw, err := base64.StdEncoding.DecodeString(body.Payload.Data)
	if err != nil {
		return "", false, err
	}
	return string(raw), true, nil
}

func (g *gcpSecretManagerAdapter) Describe(ctx context.Context, logical, physical string) (secrets.ResourceStatus, error) {
	st := secrets.ResourceStatus{Resource: logical, Bound: physical != "", Status: "healthy"}
	target := fmt.Sprintf("%s/v1/%s", g.endpoint, g.secretVersionPath(physical))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		st.Status = "error"
		st.Error = "provider_describe_failed"
		return st, err
	}
	req.Header.Set("Authorization", "Bearer "+g.token)
	resp, err := g.http.Do(req)
	if err != nil {
		st.Status = "error"
		st.Error = "provider_describe_failed"
		return st, err
	}
	defer func() { _ = resp.Body.Close() }() // Close GCP Secret Manager metadata response body.
	if resp.StatusCode == http.StatusNotFound {
		st.Status = "absent"
		return st, nil
	}
	if resp.StatusCode != http.StatusOK {
		st.Status = "error"
		st.Error = "provider_describe_failed"
		return st, fmt.Errorf("gcp secret describe failed: http %d", resp.StatusCode)
	}
	var body struct {
		Name       string `json:"name"`
		CreateTime string `json:"createTime"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err == nil {
		if body.Name != "" {
			st.CurrentVersion = path.Base(body.Name)
			st.VersionCount = 1
		}
		if t, parseErr := time.Parse(time.RFC3339Nano, body.CreateTime); parseErr == nil {
			u := t.UTC()
			st.CreatedAt = &u
		}
	}
	return st, nil
}

// --- Kubernetes Secret Adapter (os.Root projected mount OR in-cluster REST API) ---

type k8sSecretAdapter struct {
	mountPath string
	endpoint  string
	namespace string
	token     string
	http      *http.Client
}

func newK8sSecretAdapter(opts ProviderOptions, borrowed *http.Client) *k8sSecretAdapter {
	ns := strings.TrimSpace(opts.Namespace)
	if ns == "" {
		ns = "default"
	}
	return &k8sSecretAdapter{
		mountPath: strings.TrimSpace(opts.MountPath),
		endpoint:  strings.TrimRight(strings.TrimSpace(opts.Endpoint), "/"),
		namespace: ns,
		token:     strings.TrimSpace(opts.AuthToken),
		http:      noRedirectClient(borrowed),
	}
}

func (k *k8sSecretAdapter) ProviderName() string {
	if k.Configured() {
		return "kubernetes_secret"
	}
	return "none"
}

func (k *k8sSecretAdapter) Configured() bool {
	if k == nil {
		return false
	}
	if k.mountPath != "" {
		return true
	}
	return k.endpoint != "" && k.token != "" && k.http != nil
}

func (k *k8sSecretAdapter) GetString(ctx context.Context, name string) (string, bool, error) {
	clean := strings.TrimPrefix(strings.TrimSpace(name), "/")
	if clean == "" || strings.Contains(clean, "..") || strings.ContainsRune(clean, '\\') {
		return "", false, errors.New("invalid kubernetes secret name")
	}
	if k.mountPath != "" {
		root, err := os.OpenRoot(k.mountPath)
		if err != nil {
			return "", false, err
		}
		defer func() { _ = root.Close() }() // Close jailed Kubernetes secret volume root after read.
		raw, err := root.ReadFile(clean)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return "", false, nil
			}
			return "", false, err
		}
		return strings.TrimSpace(string(raw)), true, nil
	}
	// Format: "<secretName>" (returns JSON map of all keys) or "<secretName>/<key>" (returns single key value).
	secretName, keyName, hasKey := strings.Cut(clean, "/")
	target := fmt.Sprintf("%s/api/v1/namespaces/%s/secrets/%s", k.endpoint, url.PathEscape(k.namespace), url.PathEscape(secretName))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Authorization", "Bearer "+k.token)
	resp, err := k.http.Do(req)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = resp.Body.Close() }() // Close Kubernetes API secret response body after decoding.
	if resp.StatusCode == http.StatusNotFound {
		return "", false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("kubernetes secret api failed: http %d", resp.StatusCode)
	}
	var body struct {
		Data map[string]string `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&body); err != nil {
		return "", false, err
	}
	if hasKey {
		b64Val, ok := body.Data[keyName]
		if !ok {
			return "", false, nil
		}
		dec, err := base64.StdEncoding.DecodeString(b64Val)
		if err != nil {
			return "", false, err
		}
		return string(dec), true, nil
	}
	decodedMap := make(map[string]string, len(body.Data))
	for dk, dv := range body.Data {
		dec, err := base64.StdEncoding.DecodeString(dv)
		if err != nil {
			return "", false, err
		}
		decodedMap[dk] = string(dec)
	}
	rawJSON, err := json.Marshal(decodedMap)
	if err != nil {
		return "", false, err
	}
	return string(rawJSON), true, nil
}

func (k *k8sSecretAdapter) Describe(ctx context.Context, logical, physical string) (secrets.ResourceStatus, error) {
	st := secrets.ResourceStatus{Resource: logical, Bound: physical != "", Status: "healthy"}
	_, present, err := k.GetString(ctx, physical)
	if err != nil {
		st.Status = "error"
		st.Error = "provider_describe_failed"
		return st, err
	}
	if !present {
		st.Status = "absent"
		return st, nil
	}
	st.VersionCount = 1
	return st, nil
}
