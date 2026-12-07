package hostmgr

import (
	"context"
	"net"
	"net/netip"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/release"
)

const (
	DefaultRetainGenerations = 3
	DefaultHealthTimeout     = 30 * time.Second
	DefaultDrainTimeout      = 25 * time.Second
	DefaultPollInterval      = 500 * time.Millisecond
	DefaultReadyURL          = "http://127.0.0.1:30000/readyz"
)

type AgentSettings struct {
	Mode              string
	RootDir           string
	TrustedKeys       []release.PublicKey
	RetainGenerations int
}

func LoadAgent(ctx context.Context, s configport.Section) (AgentSettings, error) {
	if err := ctx.Err(); err != nil {
		return AgentSettings{}, err
	}
	mode, _ := s.Lookup("UPDATE_RUNTIME_MODE")
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = "auto"
	}
	switch mode {
	case "auto", "managed", "advisory", "disabled":
	default:
		return AgentSettings{}, &configport.FieldError{Field: "UPDATE_RUNTIME_MODE"}
	}

	rootDir, _ := s.Lookup("UPDATE_ROOT_DIR")
	rootDir = strings.TrimSpace(rootDir)
	if rootDir != "" {
		rootDir = filepath.Clean(rootDir)
	}
	if mode == "managed" && rootDir == "" {
		return AgentSettings{}, &configport.FieldError{Field: "UPDATE_ROOT_DIR"}
	}

	rawKeys, _ := s.Lookup("UPDATE_TRUSTED_PUBLIC_KEYS")
	keys, err := release.ParseTrustedKeys(rawKeys)
	if err != nil {
		return AgentSettings{}, &configport.FieldError{Field: "UPDATE_TRUSTED_PUBLIC_KEYS"}
	}

	retain, err := parseRetainGenerations(s)
	if err != nil {
		return AgentSettings{}, err
	}
	return AgentSettings{
		Mode:              mode,
		RootDir:           rootDir,
		TrustedKeys:       keys,
		RetainGenerations: retain,
	}, nil
}

type SupervisorSettings struct {
	RootDir             string
	TrustedKeys         []release.PublicKey
	ReadyURL            string
	HealthTimeout       time.Duration
	DrainTimeout        time.Duration
	PollInterval        time.Duration
	RetainGenerations   int
	EnableIndexWorker   bool
	TLSInsecureLoopback bool
}

func LoadSupervisor(ctx context.Context, s configport.Section) (SupervisorSettings, error) {
	if err := ctx.Err(); err != nil {
		return SupervisorSettings{}, err
	}
	rawKeys, hasKeys := s.Lookup("UPDATE_TRUSTED_PUBLIC_KEYS")
	keys, err := release.ParseTrustedKeys(rawKeys)
	if hasKeys && (err != nil || (strings.TrimSpace(rawKeys) != "" && len(keys) == 0)) {
		return SupervisorSettings{}, &configport.FieldError{Field: "UPDATE_TRUSTED_PUBLIC_KEYS"}
	}

	rootDir, _ := s.Lookup("UPDATE_ROOT_DIR")
	rootDir = strings.TrimSpace(rootDir)
	if rootDir == "" {
		return SupervisorSettings{}, &configport.FieldError{Field: "UPDATE_ROOT_DIR"}
	}
	rootDir = filepath.Clean(rootDir)

	if err != nil || len(keys) == 0 {
		return SupervisorSettings{}, &configport.FieldError{Field: "UPDATE_TRUSTED_PUBLIC_KEYS"}
	}

	readyURL, _ := s.Lookup("UPDATE_READY_URL")
	readyURL = strings.TrimSpace(readyURL)
	if readyURL == "" {
		readyURL = DefaultReadyURL
	}
	u, err := url.Parse(readyURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || !isLoopbackHost(u.Hostname()) {
		return SupervisorSettings{}, &configport.FieldError{Field: "UPDATE_READY_URL"}
	}

	healthTimeout, err := parseDurationOrDefault(s, "UPDATE_HEALTH_TIMEOUT", DefaultHealthTimeout)
	if err != nil {
		return SupervisorSettings{}, err
	}
	drainTimeout, err := parseDurationOrDefault(s, "UPDATE_DRAIN_TIMEOUT", DefaultDrainTimeout)
	if err != nil {
		return SupervisorSettings{}, err
	}
	pollInterval, err := parseDurationOrDefault(s, "UPDATE_POLL_INTERVAL", DefaultPollInterval)
	if err != nil {
		return SupervisorSettings{}, err
	}
	retain, err := parseRetainGenerations(s)
	if err != nil {
		return SupervisorSettings{}, err
	}
	enableWorker, err := parseBoolOrDefault(s, "UPDATE_ENABLE_INDEX_WORKER", false)
	if err != nil {
		return SupervisorSettings{}, err
	}
	tlsLoopback, err := parseBoolOrDefault(s, "UPDATE_TLS_INSECURE_LOOPBACK", false)
	if err != nil {
		return SupervisorSettings{}, err
	}

	return SupervisorSettings{
		RootDir:             rootDir,
		TrustedKeys:         keys,
		ReadyURL:            readyURL,
		HealthTimeout:       healthTimeout,
		DrainTimeout:        drainTimeout,
		PollInterval:        pollInterval,
		RetainGenerations:   retain,
		EnableIndexWorker:   enableWorker,
		TLSInsecureLoopback: tlsLoopback,
	}, nil
}

func parseRetainGenerations(s configport.Section) (int, error) {
	raw, ok := s.Lookup("UPDATE_RETAIN_GENERATIONS")
	if !ok || strings.TrimSpace(raw) == "" {
		return DefaultRetainGenerations, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 1 || n > 20 {
		return 0, &configport.FieldError{Field: "UPDATE_RETAIN_GENERATIONS"}
	}
	return n, nil
}

func parseDurationOrDefault(s configport.Section, field string, def time.Duration) (time.Duration, error) {
	raw, ok := s.Lookup(field)
	if !ok || strings.TrimSpace(raw) == "" {
		return def, nil
	}
	d, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil || d <= 0 || d > 10*time.Minute {
		return 0, &configport.FieldError{Field: field}
	}
	return d, nil
}

func parseBoolOrDefault(s configport.Section, field string, def bool) (bool, error) {
	raw, ok := s.Lookup(field)
	if !ok || strings.TrimSpace(raw) == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil {
		return false, &configport.FieldError{Field: field}
	}
	return b, nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.IsLoopback()
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		if ip, err := netip.ParseAddr(h); err == nil {
			return ip.IsLoopback()
		}
	}
	return false
}
