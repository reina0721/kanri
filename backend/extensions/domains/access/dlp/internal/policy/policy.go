package policy

import (
	"context"
	"net/netip"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "security.dlp"

type Settings struct {
	DownloadAllowedCIDRs             []string
	SyncAllowedCIDRs                 []string
	TrustedInternalCIDRs             []string
	StepUpTTLMinutes                 int
	RequireStepUpOnACLChange         bool
	RequireStepUpOnSensitiveDownload bool
}

type rawSettings struct {
	DownloadAllowedCIDRs             string `json:"downloadAllowedCidrs"`
	SyncAllowedCIDRs                 string `json:"syncAllowedCidrs"`
	TrustedInternalCIDRs             string `json:"trustedInternalCidrs"`
	StepUpTTLMinutes                 int    `json:"stepUpTtlMinutes"`
	RequireStepUpOnACLChange         bool   `json:"requireStepUpOnAclChange"`
	RequireStepUpOnSensitiveDownload bool   `json:"requireStepUpOnSensitiveDownload"`
}

func Schema() runtimecfg.SchemaSpec {
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.dlp",
		Fields: []runtimecfg.FieldSpec{
			{Key: "downloadAllowedCidrs", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "syncAllowedCidrs", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "trustedInternalCidrs", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "stepUpTtlMinutes", Type: runtimecfg.TypeInt, Default: 15, Min: floatPtr(1), Max: floatPtr(120), HotReload: true},
			{Key: "requireStepUpOnAclChange", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
			{Key: "requireStepUpOnSensitiveDownload", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
		},
	}
}

func floatPtr(v float64) *float64 { return &v }

func Load(ctx context.Context, cfg runtimecfg.Reader) Settings {
	settings, _ := Read(ctx, cfg)
	return settings
}

func Read(ctx context.Context, cfg runtimecfg.Reader) (Settings, error) {
	defaults := rawSettings{
		StepUpTTLMinutes:                 15,
		RequireStepUpOnACLChange:         false,
		RequireStepUpOnSensitiveDownload: true,
	}
	loaded, _, err := runtimecfg.Load(ctx, cfg, Namespace, defaults)
	ttl := loaded.StepUpTTLMinutes
	if ttl < 1 || ttl > 120 {
		ttl = 15
	}
	return Settings{
		DownloadAllowedCIDRs:             ParseCIDRList(loaded.DownloadAllowedCIDRs),
		SyncAllowedCIDRs:                 ParseCIDRList(loaded.SyncAllowedCIDRs),
		TrustedInternalCIDRs:             ParseCIDRList(loaded.TrustedInternalCIDRs),
		StepUpTTLMinutes:                 ttl,
		RequireStepUpOnACLChange:         loaded.RequireStepUpOnACLChange,
		RequireStepUpOnSensitiveDownload: loaded.RequireStepUpOnSensitiveDownload,
	}, err
}

// ParseCIDRList splits comma, semicolon, or whitespace-separated CIDR or IP tokens.
func ParseCIDRList(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r' || r == ' ' || r == '\t'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// ParsePrefix parses a CIDR prefix or bare single IP address into a canonical netip.Prefix.
func ParsePrefix(raw string) (netip.Prefix, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return netip.Prefix{}, false
	}
	if strings.Contains(s, "/") {
		pfx, err := netip.ParsePrefix(s)
		if err != nil {
			return netip.Prefix{}, false
		}
		return pfx.Masked(), true
	}
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, false
	}
	addr = addr.Unmap()
	return netip.PrefixFrom(addr, addr.BitLen()), true
}

// MatchesAllowlist evaluates whether clientIP falls inside at least one entry in cidrs.
// An empty allowlist permits all IPs. A non-empty allowlist fails closed on unparseable IPs.
func MatchesAllowlist(clientIP string, cidrs []string) bool {
	if len(cidrs) == 0 {
		return true
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(clientIP))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, entry := range cidrs {
		pfx, ok := ParsePrefix(entry)
		if !ok {
			continue
		}
		if pfx.Contains(addr) {
			return true
		}
	}
	return false
}
