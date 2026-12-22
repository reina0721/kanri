// Package provider implements OnlyOffice Document Server protocol bindings
// behind the vendor-neutral doceditor.Provider contract.
package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/doceditor"
	"github.com/sony/gobreaker/v2"
	"golang.org/x/sync/singleflight"
)

const (
	ProviderName             = "onlyoffice"
	defaultJWTHeader         = "Authorization"
	defaultRequestTimeoutSec = 10
	defaultHealthCacheTTLSec = 15
	defaultFailureThreshold  = 3
	defaultCooldownSec       = 30
	maxCallbackBodyBytes     = 2 << 20 // 2 MiB safety cap
)

// SafeHTTPClient structurally matches outboundhttp.safe-client@1.
type SafeHTTPClient interface {
	DoWithPolicy(req *http.Request, allowedCIDRs []string, allowHTTPForAllowed bool) (*http.Response, error)
}

type EnvDefaults struct {
	ServerURL            string
	PublicURL            string
	JWTSecret            string
	JWTHeader            string
	CallbackBaseURL      string
	AllowedInternalCIDRs []string
}

type Deps struct {
	HTTPClient   SafeHTTPClient
	Clock        clock.Source
	Defaults     EnvDefaults
	LoadSettings func(ctx context.Context) doceditor.RuntimeSettings
}

type OnlyOfficeProvider struct {
	httpClient   SafeHTTPClient
	clock        clock.Source
	defaults     EnvDefaults
	loadSettings func(ctx context.Context) doceditor.RuntimeSettings

	sf singleflight.Group

	mu                sync.Mutex
	breaker           *gobreaker.CircuitBreaker[bool]
	breakerThreshold  int
	breakerCooldown   time.Duration
	cachedHealth      doceditor.HealthSnapshot
	cachedHealthUntil time.Time
	cachedServerURL   string
}

func New(deps Deps) *OnlyOfficeProvider {
	p := &OnlyOfficeProvider{
		httpClient:   deps.HTTPClient,
		clock:        deps.Clock,
		defaults:     deps.Defaults,
		loadSettings: deps.LoadSettings,
	}
	p.ensureBreakerLocked(defaultFailureThreshold, defaultCooldownSec*time.Second)
	return p
}

func (p *OnlyOfficeProvider) ProviderID() string { return ProviderName }

func (p *OnlyOfficeProvider) now() time.Time {
	return clock.Now(p.clock)
}

func (p *OnlyOfficeProvider) effectiveSettings(ctx context.Context) doceditor.RuntimeSettings {
	var cfg doceditor.RuntimeSettings
	if p.loadSettings != nil {
		cfg = p.loadSettings(ctx)
	}
	if strings.TrimSpace(cfg.ServerURL) == "" {
		cfg.ServerURL = p.defaults.ServerURL
	}
	cfg.ServerURL = strings.TrimRight(strings.TrimSpace(cfg.ServerURL), "/")
	if strings.TrimSpace(cfg.PublicURL) == "" {
		cfg.PublicURL = p.defaults.PublicURL
	}
	cfg.PublicURL = strings.TrimRight(strings.TrimSpace(cfg.PublicURL), "/")
	if cfg.PublicURL == "" {
		cfg.PublicURL = cfg.ServerURL
	}
	if strings.TrimSpace(cfg.JWTSecret) == "" {
		cfg.JWTSecret = p.defaults.JWTSecret
	}
	cfg.JWTSecret = strings.TrimSpace(cfg.JWTSecret)
	if strings.TrimSpace(cfg.JWTHeader) == "" {
		cfg.JWTHeader = p.defaults.JWTHeader
	}
	cfg.JWTHeader = strings.TrimSpace(cfg.JWTHeader)
	if cfg.JWTHeader == "" {
		cfg.JWTHeader = defaultJWTHeader
	}
	if strings.TrimSpace(cfg.KanriCallbackBaseURL) == "" {
		cfg.KanriCallbackBaseURL = p.defaults.CallbackBaseURL
	}
	cfg.KanriCallbackBaseURL = strings.TrimRight(strings.TrimSpace(cfg.KanriCallbackBaseURL), "/")
	if len(cfg.AllowedInternalCIDRs) == 0 && len(p.defaults.AllowedInternalCIDRs) > 0 {
		cfg.AllowedInternalCIDRs = append([]string(nil), p.defaults.AllowedInternalCIDRs...)
	}
	if cfg.RequestTimeoutSeconds <= 0 {
		cfg.RequestTimeoutSeconds = defaultRequestTimeoutSec
	}
	if cfg.HealthCacheTTLSeconds <= 0 {
		cfg.HealthCacheTTLSeconds = defaultHealthCacheTTLSec
	}
	if cfg.CircuitFailureThreshold <= 0 {
		cfg.CircuitFailureThreshold = defaultFailureThreshold
	}
	if cfg.CircuitCooldownSeconds <= 0 {
		cfg.CircuitCooldownSeconds = defaultCooldownSec
	}
	return cfg
}

func (p *OnlyOfficeProvider) ensureBreakerLocked(threshold int, cooldown time.Duration) *gobreaker.CircuitBreaker[bool] {
	if threshold < 1 {
		threshold = defaultFailureThreshold
	}
	if cooldown < time.Second {
		cooldown = defaultCooldownSec * time.Second
	}
	if p.breaker != nil && p.breakerThreshold == threshold && p.breakerCooldown == cooldown {
		return p.breaker
	}
	p.breakerThreshold = threshold
	p.breakerCooldown = cooldown
	p.breaker = gobreaker.NewCircuitBreaker[bool](gobreaker.Settings{
		Name:        "onlyoffice-health",
		MaxRequests: 1,
		Interval:    0,
		Timeout:     cooldown,
		ReadyToTrip: func(counts gobreaker.Counts) bool {
			return int(counts.ConsecutiveFailures) >= threshold
		},
	})
	return p.breaker
}

func mapCircuitState(st gobreaker.State) doceditor.CircuitState {
	switch st {
	case gobreaker.StateOpen:
		return doceditor.CircuitOpen
	case gobreaker.StateHalfOpen:
		return doceditor.CircuitHalfOpen
	default:
		return doceditor.CircuitClosed
	}
}

func (p *OnlyOfficeProvider) doHTTP(req *http.Request, cidrs []string, timeout time.Duration) (*http.Response, error) {
	if p.httpClient != nil {
		return p.httpClient.DoWithPolicy(req, cidrs, len(cidrs) > 0)
	}
	client := &http.Client{Timeout: timeout}
	return client.Do(req)
}

func (p *OnlyOfficeProvider) executeHealthCheck(ctx context.Context, cfg doceditor.RuntimeSettings) (bool, int, int64, error) {
	start := p.now()
	timeout := time.Duration(cfg.RequestTimeoutSeconds) * time.Second
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	endpoint := cfg.ServerURL + "/healthcheck"
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return false, 0, p.now().Sub(start).Milliseconds(), err
	}
	resp, err := p.doHTTP(req, cfg.AllowedInternalCIDRs, timeout)
	latency := p.now().Sub(start).Milliseconds()
	if err != nil {
		return false, 0, latency, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	trimmed := strings.TrimSpace(strings.ToLower(string(body)))
	if resp.StatusCode != http.StatusOK || trimmed != "true" {
		return false, resp.StatusCode, latency, fmt.Errorf("onlyoffice healthcheck failed: HTTP %d (%q)", resp.StatusCode, trimmed)
	}
	return true, resp.StatusCode, latency, nil
}

// Health returns cached reachability + circuit state, collapsing concurrent
// probes via singleflight and immediately returning circuit_open when tripped.
func (p *OnlyOfficeProvider) Health(ctx context.Context) doceditor.HealthSnapshot {
	cfg := p.effectiveSettings(ctx)
	if cfg.ServerURL == "" || cfg.JWTSecret == "" {
		return doceditor.HealthSnapshot{
			ProviderID:     ProviderName,
			Configured:     false,
			Healthy:        false,
			CircuitState:   doceditor.CircuitClosed,
			LastError:      "onlyoffice server URL or JWT secret is not configured",
			FallbackReason: doceditor.FallbackUnconfigured,
		}
	}

	now := p.now()
	p.mu.Lock()
	if p.cachedServerURL != cfg.ServerURL {
		p.cachedServerURL = cfg.ServerURL
		p.cachedHealthUntil = time.Time{}
		p.breaker = nil
	}
	cb := p.ensureBreakerLocked(cfg.CircuitFailureThreshold, time.Duration(cfg.CircuitCooldownSeconds)*time.Second)
	if !p.cachedHealthUntil.IsZero() && now.Before(p.cachedHealthUntil) && cb.State() != gobreaker.StateHalfOpen {
		snap := p.cachedHealth
		snap.CircuitState = mapCircuitState(cb.State())
		if snap.CircuitState == doceditor.CircuitOpen {
			snap.Healthy = false
			snap.FallbackReason = doceditor.FallbackCircuitOpen
		}
		p.mu.Unlock()
		return snap
	}
	p.mu.Unlock()

	val, _, _ := p.sf.Do("health:"+cfg.ServerURL, func() (any, error) {
		var statusCode int
		var latency int64
		var probeErr error

		_, cbErr := cb.Execute(func() (bool, error) {
			ok, code, lat, err := p.executeHealthCheck(ctx, cfg)
			statusCode = code
			latency = lat
			probeErr = err
			if !ok || err != nil {
				if err == nil {
					err = errors.New("onlyoffice healthcheck returned false")
				}
				return false, err
			}
			return true, nil
		})

		st := mapCircuitState(cb.State())
		snap := doceditor.HealthSnapshot{
			ProviderID:    ProviderName,
			Configured:    true,
			Healthy:       cbErr == nil,
			CircuitState:  st,
			LatencyMS:     latency,
			CheckedAtUnix: p.now().UnixMilli(),
		}
		if cbErr != nil {
			if errors.Is(cbErr, gobreaker.ErrOpenState) || errors.Is(cbErr, gobreaker.ErrTooManyRequests) || st == doceditor.CircuitOpen {
				snap.FallbackReason = doceditor.FallbackCircuitOpen
				snap.LastError = "circuit breaker open after repeated editor probe failures"
			} else {
				snap.FallbackReason = doceditor.FallbackProviderOffline
				if probeErr != nil {
					snap.LastError = probeErr.Error()
				} else {
					snap.LastError = fmt.Sprintf("probe failed (HTTP %d)", statusCode)
				}
			}
		}

		p.mu.Lock()
		p.cachedHealth = snap
		ttl := time.Duration(cfg.HealthCacheTTLSeconds) * time.Second
		if !snap.Healthy {
			// Shorter cache on failure so recovery is detected promptly once cooldown expires.
			if ttl > 5*time.Second {
				ttl = 5 * time.Second
			}
		}
		p.cachedHealthUntil = p.now().Add(ttl)
		p.mu.Unlock()
		return snap, nil
	})
	return val.(doceditor.HealthSnapshot)
}

// Probe performs an immediate live /healthcheck probe bypassing cache and updating
// the circuit breaker so administrators can verify recovery on demand.
func (p *OnlyOfficeProvider) Probe(ctx context.Context) doceditor.ProbeResult {
	cfg := p.effectiveSettings(ctx)
	if cfg.ServerURL == "" || cfg.JWTSecret == "" {
		return doceditor.ProbeResult{
			ProviderID:   ProviderName,
			Configured:   false,
			Reachable:    false,
			CircuitState: doceditor.CircuitClosed,
			Message:      "OnlyOffice server URL and JWT secret must both be configured",
		}
	}

	p.mu.Lock()
	p.cachedHealthUntil = time.Time{}
	cb := p.ensureBreakerLocked(cfg.CircuitFailureThreshold, time.Duration(cfg.CircuitCooldownSeconds)*time.Second)
	p.mu.Unlock()

	ok, code, latency, err := p.executeHealthCheck(ctx, cfg)
	if ok && err == nil {
		// Reset breaker cleanly on explicit successful admin probe so recovery is immediate.
		p.mu.Lock()
		p.breaker = nil
		cb = p.ensureBreakerLocked(cfg.CircuitFailureThreshold, time.Duration(cfg.CircuitCooldownSeconds)*time.Second)
		p.cachedHealth = doceditor.HealthSnapshot{
			ProviderID:    ProviderName,
			Configured:    true,
			Healthy:       true,
			CircuitState:  mapCircuitState(cb.State()),
			LatencyMS:     latency,
			CheckedAtUnix: p.now().UnixMilli(),
		}
		p.cachedHealthUntil = p.now().Add(time.Duration(cfg.HealthCacheTTLSeconds) * time.Second)
		p.mu.Unlock()
		return doceditor.ProbeResult{
			ProviderID:   ProviderName,
			Configured:   true,
			Reachable:    true,
			CircuitState: doceditor.CircuitClosed,
			LatencyMS:    latency,
			StatusCode:   code,
			Message:      "ok",
		}
	}

	// Record failure against circuit breaker.
	_, _ = cb.Execute(func() (bool, error) {
		if err != nil {
			return false, err
		}
		return false, errors.New("onlyoffice healthcheck returned false")
	})
	st := mapCircuitState(cb.State())
	msg := "healthcheck failed"
	if err != nil {
		msg = err.Error()
	}
	return doceditor.ProbeResult{
		ProviderID:   ProviderName,
		Configured:   true,
		Reachable:    false,
		CircuitState: st,
		LatencyMS:    latency,
		StatusCode:   code,
		Message:      msg,
	}
}

// BuildSession constructs a signed OnlyOffice DocsAPI.DocEditor configuration object.
func (p *OnlyOfficeProvider) BuildSession(ctx context.Context, req doceditor.SessionRequest) (doceditor.SessionDescriptor, error) {
	cfg := p.effectiveSettings(ctx)
	if cfg.ServerURL == "" || cfg.JWTSecret == "" {
		return doceditor.SessionDescriptor{}, errors.New("onlyoffice server URL or JWT secret not configured")
	}
	ext := doceditor.NormalizeExt(req.Filename)
	docType := doceditor.DocumentTypeForExt(ext)
	if docType == "" {
		return doceditor.SessionDescriptor{}, fmt.Errorf("unsupported office document extension %q", ext)
	}
	lang := normalizeOnlyOfficeLang(req.Locale)
	displayName := strings.TrimSpace(req.UserDisplayName)
	if displayName == "" {
		displayName = req.UserAccountID
	}

	editorCfg := map[string]any{
		"documentType": docType,
		"type":         "desktop",
		"width":        "100%",
		"height":       "100%",
		"document": map[string]any{
			"fileType": ext,
			"key":      req.DocumentKey,
			"title":    req.Filename,
			"url":      req.DocumentFetchURL,
			"permissions": map[string]any{
				"edit":     true,
				"download": req.CanDownload,
				"print":    req.CanDownload,
				"copy":     req.CanDownload,
				"comment":  true,
				"review":   true,
			},
		},
		"editorConfig": map[string]any{
			"callbackUrl": req.CallbackURL,
			"lang":        lang,
			"mode":        "edit",
			"user": map[string]any{
				"id":   req.UserAccountID,
				"name": displayName,
			},
			"customization": map[string]any{
				"autosave":  true,
				"forcesave": true,
				"chat":      false,
				"feedback":  false,
			},
		},
	}

	tokenStr, err := signHS256Map(editorCfg, cfg.JWTSecret)
	if err != nil {
		return doceditor.SessionDescriptor{}, fmt.Errorf("sign onlyoffice editor config: %w", err)
	}
	editorCfg["token"] = tokenStr

	scriptURL := strings.TrimRight(cfg.PublicURL, "/") + "/web-apps/apps/api/documents/api.js"
	return doceditor.SessionDescriptor{
		ProviderID:   ProviderName,
		ScriptURL:    scriptURL,
		DocumentKey:  req.DocumentKey,
		EditorConfig: editorCfg,
	}, nil
}

type onlyOfficeCallbackPayload struct {
	Key        string   `json:"key"`
	Status     int      `json:"status"`
	URL        string   `json:"url"`
	FileType   string   `json:"filetype"`
	Users      []string `json:"users"`
	Token      string   `json:"token"`
	ForceSave  int      `json:"forcesavetype"`
	ErrorValue int      `json:"error"`
}

// ParseAndVerifyCallback verifies the OnlyOffice HS256 JWT (in configured header
// or body "token" field) and maps OnlyOffice status codes 1/2/3/4/6/7 to domain actions.
func (p *OnlyOfficeProvider) ParseAndVerifyCallback(ctx context.Context, req doceditor.CallbackHTTPRequest) (doceditor.CallbackEvent, error) {
	cfg := p.effectiveSettings(ctx)
	if cfg.JWTSecret == "" {
		return doceditor.CallbackEvent{}, errors.New("onlyoffice JWT secret not configured")
	}
	if len(req.Body) == 0 || len(req.Body) > maxCallbackBodyBytes {
		return doceditor.CallbackEvent{}, errors.New("invalid callback body size")
	}

	var raw onlyOfficeCallbackPayload
	if err := json.Unmarshal(req.Body, &raw); err != nil {
		return doceditor.CallbackEvent{}, fmt.Errorf("decode onlyoffice callback json: %w", err)
	}

	// Locate JWT token from configured Authorization/custom header first, then body token field.
	tokenStr := extractHeaderToken(req.Headers, cfg.JWTHeader)
	if tokenStr == "" {
		tokenStr = strings.TrimSpace(raw.Token)
	}
	if tokenStr == "" {
		return doceditor.CallbackEvent{}, errors.New("missing onlyoffice callback JWT")
	}

	verifiedPayload, err := verifyHS256CallbackToken(tokenStr, cfg.JWTSecret)
	if err != nil {
		return doceditor.CallbackEvent{}, fmt.Errorf("verify onlyoffice callback JWT: %w", err)
	}

	// OnlyOffice header JWT wraps callback fields inside {"payload": {...}}, whereas
	// body JWT places fields directly at top-level claims. Use verified claims as source of truth!
	effective := verifiedPayload
	if effective.Key == "" && effective.Status == 0 {
		return doceditor.CallbackEvent{}, errors.New("verified onlyoffice JWT contains empty callback claims")
	}

	var action doceditor.CallbackAction
	switch effective.Status {
	case 1:
		action = doceditor.CallbackEditing
	case 2:
		action = doceditor.CallbackSaveReady
	case 6:
		action = doceditor.CallbackForceSave
	case 4:
		action = doceditor.CallbackClosedNoChanges
	case 3, 7:
		action = doceditor.CallbackSaveError
	default:
		return doceditor.CallbackEvent{}, fmt.Errorf("unsupported onlyoffice callback status %d", effective.Status)
	}

	return doceditor.CallbackEvent{
		Action:       action,
		RawStatus:    effective.Status,
		DocumentKey:  strings.TrimSpace(effective.Key),
		DownloadURL:  strings.TrimSpace(effective.URL),
		FileType:     strings.TrimSpace(effective.FileType),
		ActorUserIDs: effective.Users,
		ForceSave:    action == doceditor.CallbackForceSave,
	}, nil
}

func (p *OnlyOfficeProvider) FormatCallbackAck(ok bool, _ string) (int, string, []byte) {
	if ok {
		return http.StatusOK, "application/json", []byte(`{"error":0}`)
	}
	return http.StatusOK, "application/json", []byte(`{"error":1}`)
}

// FetchSavedDocument downloads the edited document artifact from OnlyOffice using
// outboundhttp SSRF protection and a strict byte ceiling.
func (p *OnlyOfficeProvider) FetchSavedDocument(ctx context.Context, downloadURL string, maxBytes int64) ([]byte, string, error) {
	cfg := p.effectiveSettings(ctx)
	parsed, err := url.Parse(strings.TrimSpace(downloadURL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, "", errors.New("invalid onlyoffice download url")
	}
	if maxBytes <= 0 {
		maxBytes = 50 << 20
	}
	timeout := time.Duration(max(cfg.RequestTimeoutSeconds, 15)) * time.Second
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := p.doHTTP(req, cfg.AllowedInternalCIDRs, timeout)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("fetch saved document failed: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) > maxBytes {
		return nil, "", fmt.Errorf("saved document exceeds max allowed size (%d bytes)", maxBytes)
	}
	if len(data) == 0 {
		return nil, "", errors.New("saved document body is empty")
	}
	return data, strings.TrimSpace(resp.Header.Get("Content-Type")), nil
}

func signHS256Map(claims map[string]any, secret string) (string, error) {
	mc := jwt.MapClaims{}
	for k, v := range claims {
		mc[k] = v
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, mc)
	return tok.SignedString([]byte(secret))
}

func verifyHS256CallbackToken(tokenStr, secret string) (onlyOfficeCallbackPayload, error) {
	parsed, err := jwt.Parse(tokenStr, func(t *jwt.Token) (any, error) {
		if t.Method.Alg() != jwt.SigningMethodHS256.Alg() {
			return nil, fmt.Errorf("unexpected signing method %q", t.Method.Alg())
		}
		return []byte(secret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
	if err != nil || !parsed.Valid {
		if err == nil {
			err = errors.New("invalid jwt signature")
		}
		return onlyOfficeCallbackPayload{}, err
	}
	mc, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		return onlyOfficeCallbackPayload{}, errors.New("unexpected jwt claims type")
	}
	target := map[string]any(mc)
	if nested, ok := mc["payload"].(map[string]any); ok {
		target = nested
	}
	rawJSON, err := json.Marshal(target)
	if err != nil {
		return onlyOfficeCallbackPayload{}, err
	}
	var out onlyOfficeCallbackPayload
	if err := json.Unmarshal(rawJSON, &out); err != nil {
		return onlyOfficeCallbackPayload{}, err
	}
	return out, nil
}

func extractHeaderToken(headers map[string]string, headerName string) string {
	want := strings.ToLower(strings.TrimSpace(headerName))
	if want == "" {
		want = "authorization"
	}
	for k, v := range headers {
		if strings.ToLower(strings.TrimSpace(k)) == want {
			trimmed := strings.TrimSpace(v)
			if len(trimmed) > 7 && strings.EqualFold(trimmed[:7], "Bearer ") {
				return strings.TrimSpace(trimmed[7:])
			}
			return trimmed
		}
	}
	return ""
}

func normalizeOnlyOfficeLang(locale string) string {
	l := strings.ToLower(strings.TrimSpace(locale))
	switch {
	case strings.HasPrefix(l, "zh-hant"), strings.HasPrefix(l, "zh-tw"), strings.HasPrefix(l, "zh-hk"):
		return "zh-TW"
	case strings.HasPrefix(l, "zh"):
		return "zh"
	case strings.HasPrefix(l, "ja"):
		return "ja"
	case strings.HasPrefix(l, "ko"):
		return "ko"
	default:
		return "en"
	}
}
