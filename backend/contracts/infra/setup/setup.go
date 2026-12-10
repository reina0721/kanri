// Package setup defines neutral contracts and process-local coordination types
// for Kanri's two-phase boot (Setup Mode -> atomic hot-switch -> Running Mode).
package setup

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/reina0721/kanri/backend/contracts/infra/storage"
)

const (
	ModeSetup   = "setup"
	ModeRunning = "running"

	DBModeEmbedded = "embedded"
	DBModeExternal = "external"

	CacheModeMemory = "memory"
	CacheModeRemote = "remote"

	StorageDriverLocal = "local"
	StorageDriverS3    = "s3"
)

type DatabaseConfig struct {
	Mode          string `json:"mode"`
	EmbeddedPath  string `json:"embeddedPath,omitempty"`
	URI           string `json:"uri,omitempty"`
	Name          string `json:"name,omitempty"`
	Username      string `json:"username,omitempty"`
	Password      string `json:"password,omitempty"`
	TLSCABase64   string `json:"tlsCaBase64,omitempty"`
	TLSCertBase64 string `json:"tlsCertBase64,omitempty"`
	TLSKeyBase64  string `json:"tlsKeyBase64,omitempty"`
}

type CacheConfig struct {
	Mode      string `json:"mode"`
	Addr      string `json:"addr,omitempty"`
	Password  string `json:"password,omitempty"`
	DB        int    `json:"db,omitempty"`
	KeyPrefix string `json:"keyPrefix,omitempty"`
}

type ObjectStorageConfig struct {
	Driver          string `json:"driver"`
	LocalRoot       string `json:"localRoot,omitempty"`
	Endpoint        string `json:"endpoint,omitempty"`
	Bucket          string `json:"bucket,omitempty"`
	Region          string `json:"region,omitempty"`
	AccessKeyID     string `json:"accessKeyId,omitempty"`
	SecretAccessKey string `json:"secretAccessKey,omitempty"`
	PathStyle       bool   `json:"pathStyle,omitempty"`
	PublicBaseURL   string `json:"publicBaseUrl,omitempty"`
}

type AdminInitInput struct {
	Email          string
	Username       string
	Password       string
	Nickname       string
	UserAgent      string
	RemoteAddr     string
	Origin         string
	ForwardedProto string
}

type ConfigDocument struct {
	Version       int                       `json:"version"`
	ConfiguredAt  string                    `json:"configuredAt"`
	Database      DatabaseConfig            `json:"database"`
	Cache         CacheConfig               `json:"cache"`
	ObjectStorage ObjectStorageConfig       `json:"objectStorage"`
	Topology      *storage.TopologyDocument `json:"topology,omitempty"`
	SigningSecret string                    `json:"signingSecret"`
}

type Defaults struct {
	DataDir        string `json:"dataDir"`
	ConfigPath     string `json:"configPath"`
	DBMode         string `json:"dbMode"`
	EmbeddedPath   string `json:"embeddedPath"`
	DBName         string `json:"dbName"`
	CacheMode      string `json:"cacheMode"`
	StorageDriver  string `json:"storageDriver"`
	LocalRoot      string `json:"localRoot"`
	ConsoleURLHint string `json:"consoleUrlHint"`
}

type RuntimeSummary struct {
	Configured    bool                  `json:"configured"`
	Mode          string                `json:"mode"`
	DBMode        string                `json:"dbMode,omitempty"`
	CacheMode     string                `json:"cacheMode,omitempty"`
	StorageDriver string                `json:"storageDriver,omitempty"`
	ConfiguredAt  string                `json:"configuredAt,omitempty"`
	StoreCount    int                   `json:"storeCount,omitempty"`
	Roles         *storage.RoleBindings `json:"roles,omitempty"`
	Defaults      *Defaults             `json:"defaults,omitempty"`
}

type ProbeResult struct {
	OK        bool           `json:"ok"`
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	LatencyMs int64          `json:"latencyMs"`
	Details   map[string]any `json:"details,omitempty"`
}

type ApplyResult struct {
	Applied             bool
	AdminCreated        bool
	AlreadyBootstrapped bool
	AccountID           string
	UID                 int64
	SessionID           string
	ExpiresAt           string
	SetCookies          []string
}

// ConfigStore persists and summarizes local setup configuration.
type ConfigStore interface {
	Summary(ctx context.Context) (RuntimeSummary, error)
	Defaults(ctx context.Context) (Defaults, error)
	Save(ctx context.Context, doc ConfigDocument) error
	Rollback(ctx context.Context) error
}

// LegacyConfigAdapter maps simple three-slot setup forms onto vendor-neutral multi-store specs.
type LegacyConfigAdapter interface {
	SpecForDatabase(cfg DatabaseConfig) storage.StoreSpec
	SpecForCache(cfg CacheConfig) storage.StoreSpec
	SpecForObjectStorage(cfg ObjectStorageConfig) storage.StoreSpec
	TopologyFromSimpleConfigs(ctx context.Context, db DatabaseConfig, cache CacheConfig, obj ObjectStorageConfig) (storage.TopologyDocument, error)
}

type RedactedDatabaseConfig struct {
	Mode         string `json:"mode"`
	EmbeddedPath string `json:"embeddedPath,omitempty"`
	URI          string `json:"uri,omitempty"`
	Name         string `json:"name,omitempty"`
	Username     string `json:"username,omitempty"`
	HasPassword  bool   `json:"hasPassword"`
	HasTLS       bool   `json:"hasTls"`
}

type RedactedCacheConfig struct {
	Mode        string `json:"mode"`
	Addr        string `json:"addr,omitempty"`
	DB          int    `json:"db,omitempty"`
	KeyPrefix   string `json:"keyPrefix,omitempty"`
	HasPassword bool   `json:"hasPassword"`
}

type RedactedObjectStorageConfig struct {
	Driver             string `json:"driver"`
	LocalRoot          string `json:"localRoot,omitempty"`
	Endpoint           string `json:"endpoint,omitempty"`
	Bucket             string `json:"bucket,omitempty"`
	Region             string `json:"region,omitempty"`
	AccessKeyID        string `json:"accessKeyId,omitempty"`
	HasSecretAccessKey bool   `json:"hasSecretAccessKey"`
	PathStyle          bool   `json:"pathStyle,omitempty"`
	PublicBaseURL      string `json:"publicBaseUrl,omitempty"`
}

type RedactedInfrastructureConfig struct {
	Version       int                         `json:"version"`
	ConfiguredAt  string                      `json:"configuredAt,omitempty"`
	ConfigPath    string                      `json:"configPath"`
	EnvOverrides  []string                    `json:"envOverrides"`
	Database      RedactedDatabaseConfig      `json:"database"`
	Cache         RedactedCacheConfig         `json:"cache"`
	ObjectStorage RedactedObjectStorageConfig `json:"objectStorage"`
}

// InfrastructureConfigStore extends ConfigStore with secret-redacted reads,
// secret-preserving probe resolution, and atomic reconfiguration writes for Running Mode.
type InfrastructureConfigStore interface {
	ConfigStore
	LoadRedacted(ctx context.Context) (RedactedInfrastructureConfig, error)
	ResolveForProbe(ctx context.Context, patch ConfigDocument) (ConfigDocument, error)
	UpdatePreservingSecrets(ctx context.Context, patch ConfigDocument) (RedactedInfrastructureConfig, error)
}

// DatabaseTester validates embedded or external MongoDB targets before applying.
type DatabaseTester interface {
	TestDatabase(ctx context.Context, cfg DatabaseConfig) ProbeResult
}

// CacheTester validates memory or Redis cache targets before applying.
type CacheTester interface {
	TestCache(ctx context.Context, cfg CacheConfig) ProbeResult
}

// StorageTester validates local directory or S3 storage targets before applying.
type StorageTester interface {
	TestStorage(ctx context.Context, cfg ObjectStorageConfig) ProbeResult
}

// Switchboard owns a single bound TCP HTTP listener across Setup Mode -> Running Mode
// so the process hot-switches without dropping connections or rebinding ports.
type Switchboard struct {
	active atomic.Pointer[http.Handler]

	mu        sync.Mutex
	bound     bool
	address   string
	stopFn    func(context.Context) error
	staged    http.Handler
	committed bool
	serveDone chan struct{}
	serveErr  error
}

func NewSwitchboard() *Switchboard {
	return &Switchboard{}
}

// Launch runs the shared HTTP listener's serve loop independent of the temporary
// Setup Mode host TaskScope so stopping Setup Mode after Commit never cancels
// active Running Mode request contexts.
func (s *Switchboard) Launch(baseCtx context.Context, serve func(context.Context) error) error {
	s.mu.Lock()
	if s.serveDone != nil {
		s.mu.Unlock()
		return errors.New("switchboard serve loop already launched")
	}
	done := make(chan struct{})
	s.serveDone = done
	s.mu.Unlock()

	go func() {
		err := serve(baseCtx)
		s.mu.Lock()
		s.serveErr = err
		s.mu.Unlock()
		close(done)
	}()
	return nil
}

// Wait blocks until the shared HTTP serve loop terminates or ctx is canceled.
func (s *Switchboard) Wait(ctx context.Context) error {
	s.mu.Lock()
	done := s.serveDone
	s.mu.Unlock()
	if done == nil {
		return nil
	}
	select {
	case <-done:
		s.mu.Lock()
		err := s.serveErr
		s.mu.Unlock()
		return err
	case <-ctx.Done():
		return nil
	}
}

// Dispatch returns the stable top-level http.Handler installed on the HTTP server.
func (s *Switchboard) Dispatch() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := s.active.Load()
		if h == nil || *h == nil {
			http.Error(w, http.StatusText(http.StatusServiceUnavailable), http.StatusServiceUnavailable)
			return
		}
		(*h).ServeHTTP(w, r)
	})
}

// ClaimBind is called by the first listener (Setup Mode) to take ownership of the
// live socket. Subsequent listeners receive false and must call StageRunning instead.
func (s *Switchboard) ClaimBind(initial http.Handler, address string, stop func(context.Context) error) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bound {
		return false
	}
	s.bound = true
	s.address = address
	s.stopFn = stop
	s.active.Store(&initial)
	return true
}

func (s *Switchboard) IsBound() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bound
}

func (s *Switchboard) Address() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.address
}

// StageRunning prepares the candidate Running Mode handler without activating it yet.
func (s *Switchboard) StageRunning(next http.Handler) error {
	if next == nil {
		return errors.New("nil running HTTP handler")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.bound {
		return errors.New("switchboard has no bound listener")
	}
	s.staged = next
	return nil
}

// StagedHandler returns the candidate Running Mode handler for pre-cutover in-process bootstrap.
func (s *Switchboard) StagedHandler() http.Handler {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.staged
}

// Commit atomically flips live HTTP traffic from Setup Mode to Running Mode and transfers
// listener shutdown ownership to the Running Mode host.
func (s *Switchboard) Commit() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.staged == nil {
		return errors.New("no staged running handler to commit")
	}
	next := s.staged
	s.active.Store(&next)
	s.staged = nil
	s.committed = true
	return nil
}

// AbortStage clears any staged candidate handler after a failed activation attempt.
func (s *Switchboard) AbortStage() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.staged = nil
}

// StopOwned stops the underlying listener only if the caller currently owns it.
func (s *Switchboard) StopOwned(ctx context.Context, fromRunning bool) error {
	s.mu.Lock()
	if !s.bound || s.stopFn == nil {
		s.mu.Unlock()
		return nil
	}
	owns := (!fromRunning && !s.committed) || (fromRunning && s.committed)
	if !owns {
		s.mu.Unlock()
		return nil
	}
	stop := s.stopFn
	s.stopFn = nil
	s.bound = false
	s.mu.Unlock()
	return stop(ctx)
}

// Coordinator ties Setup Mode routes, HTTP switchboard, and two-phase runtime activation
// together without any global mutable state.
type Coordinator struct {
	timeoutPolicy          TimeoutPolicy
	mode                   atomic.Value
	setupToken             string
	requireTokenOnLoopback bool
	processCtx             context.Context
	switchboard            *Switchboard
	applyFn                func(ctx context.Context, doc ConfigDocument, admin AdminInitInput) (ApplyResult, error)
}

// NewRunningCoordinator returns a read-only coordinator for normal Running Mode startups.
func NewRunningCoordinator() *Coordinator {
	c := &Coordinator{}
	c.mode.Store(ModeRunning)
	return c
}

// NewRunningCoordinatorWithSwitchboard returns a Running Mode coordinator sharing an
// existing Switchboard so a candidate Running Mode host can stage and bootstrap in-process
// while external traffic stays on Setup Mode until Commit.
func NewRunningCoordinatorWithSwitchboard(sb *Switchboard) *Coordinator {
	c := &Coordinator{switchboard: sb}
	c.mode.Store(ModeRunning)
	return c
}

// NewSetupCoordinator returns an active Setup Mode coordinator with a fresh cryptographic
// setup token and a swappable HTTP switchboard bound to processCtx.
func NewSetupCoordinator(processCtx context.Context, requireTokenOnLoopback bool) (*Coordinator, error) {
	if processCtx == nil {
		processCtx = context.Background()
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, err
	}
	c := &Coordinator{
		setupToken:             hex.EncodeToString(raw[:]),
		requireTokenOnLoopback: requireTokenOnLoopback,
		processCtx:             processCtx,
		switchboard:            NewSwitchboard(),
	}
	c.mode.Store(ModeSetup)
	return c, nil
}

func (c *Coordinator) ProcessContext() context.Context {
	if c == nil || c.processCtx == nil {
		return context.Background()
	}
	return c.processCtx
}

func (c *Coordinator) Mode() string {
	if c == nil {
		return ModeRunning
	}
	if v, ok := c.mode.Load().(string); ok && v != "" {
		return v
	}
	return ModeRunning
}

func (c *Coordinator) MarkRunning() {
	if c != nil {
		c.mode.Store(ModeRunning)
	}
}

func (c *Coordinator) Switchboard() *Switchboard {
	if c == nil {
		return nil
	}
	return c.switchboard
}

func (c *Coordinator) SetupToken() string {
	if c == nil {
		return ""
	}
	return c.setupToken
}

func (c *Coordinator) SetApplyFunc(fn func(ctx context.Context, doc ConfigDocument, admin AdminInitInput) (ApplyResult, error)) {
	if c != nil {
		c.applyFn = fn
	}
}

func (c *Coordinator) Apply(ctx context.Context, doc ConfigDocument, admin AdminInitInput) (ApplyResult, error) {
	if c == nil || c.applyFn == nil {
		return ApplyResult{}, errors.New("setup activation is unavailable in running mode")
	}
	return c.applyFn(ctx, doc, admin)
}

// IsLoopbackRequest returns true only when the TCP peer is loopback AND no forwarded
// header indicates a non-loopback client behind a reverse proxy.
func IsLoopbackRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	if !isLoopbackHostPort(r.RemoteAddr) {
		return false
	}
	// Reject bypass via reverse-proxy headers carrying remote client IPs.
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		for _, part := range strings.Split(xff, ",") {
			if !isLoopbackIPOrHostPort(strings.TrimSpace(part)) {
				return false
			}
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		if !isLoopbackIPOrHostPort(xri) {
			return false
		}
	}
	if fwd := strings.TrimSpace(r.Header.Get("Forwarded")); fwd != "" {
		for _, entry := range strings.Split(fwd, ",") {
			for _, pair := range strings.Split(entry, ";") {
				k, v, ok := strings.Cut(strings.TrimSpace(pair), "=")
				if !ok || !strings.EqualFold(strings.TrimSpace(k), "for") {
					continue
				}
				v = strings.Trim(strings.TrimSpace(v), `"`)
				if !isLoopbackIPOrHostPort(v) {
					return false
				}
			}
		}
	}
	return true
}

func isLoopbackHostPort(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err != nil {
		host = strings.TrimSpace(remoteAddr)
	}
	return isLoopbackIPOrHostPort(host)
}

func isLoopbackIPOrHostPort(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	if strings.HasPrefix(raw, "[") {
		if h, _, err := net.SplitHostPort(raw); err == nil {
			raw = h
		} else {
			raw = strings.Trim(raw, "[]")
		}
	} else if strings.Count(raw, ":") == 1 {
		if h, _, err := net.SplitHostPort(raw); err == nil {
			raw = h
		}
	}
	if idx := strings.IndexByte(raw, '%'); idx >= 0 {
		raw = raw[:idx]
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return false
	}
	return addr.IsLoopback()
}

func (c *Coordinator) RequiresToken(r *http.Request) bool {
	if c == nil || c.Mode() != ModeSetup {
		return false
	}
	if c.requireTokenOnLoopback {
		return true
	}
	return !IsLoopbackRequest(r)
}

func (c *Coordinator) ValidateToken(candidate string) bool {
	if c == nil || c.setupToken == "" {
		return false
	}
	candidate = strings.TrimSpace(candidate)
	if len(candidate) != len(c.setupToken) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(candidate), []byte(c.setupToken)) == 1
}

// GenerateSigningSecret creates a 32-byte cryptographically random hex secret.
func GenerateSigningSecret() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}
