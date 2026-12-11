package policy

import (
	"bytes"
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/api"
)

const Namespace = "security.dlp"

type Settings struct {
	DownloadAllowedCIDRs             []string
	DownloadDeniedCIDRs              []string
	SyncAllowedCIDRs                 []string
	SyncDeniedCIDRs                  []string
	TrustedInternalCIDRs             []string
	StepUpTTLMinutes                 int
	RequireStepUpOnACLChange         bool
	RequireStepUpOnSensitiveDownload bool
	SensitivityLabelsEnabled         bool
}

// flexibleCIDRList accepts either a JSON string array (runtimecfg.TypeStringList)
// or a delimited string (legacy runtimecfg.TypeString).
type flexibleCIDRList []string

func (f *flexibleCIDRList) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*f = nil
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		*f = ParseCIDRList(s)
		return nil
	}
	var list []string
	if err := json.Unmarshal(trimmed, &list); err != nil {
		return err
	}
	out := make([]string, 0, len(list))
	for _, entry := range list {
		out = append(out, ParseCIDRList(entry)...)
	}
	*f = out
	return nil
}

type rawSettings struct {
	DownloadAllowedCIDRs             flexibleCIDRList `json:"downloadAllowedCidrs"`
	DownloadDeniedCIDRs              flexibleCIDRList `json:"downloadDeniedCidrs"`
	SyncAllowedCIDRs                 flexibleCIDRList `json:"syncAllowedCidrs"`
	SyncDeniedCIDRs                  flexibleCIDRList `json:"syncDeniedCidrs"`
	TrustedInternalCIDRs             flexibleCIDRList `json:"trustedInternalCidrs"`
	StepUpTTLMinutes                 int              `json:"stepUpTtlMinutes"`
	RequireStepUpOnACLChange         bool             `json:"requireStepUpOnAclChange"`
	RequireStepUpOnSensitiveDownload bool             `json:"requireStepUpOnSensitiveDownload"`
	SensitivityLabelsEnabled         bool             `json:"sensitivityLabelsEnabled"`
}

func Schema() runtimecfg.SchemaSpec {
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.dlp",
		Fields: []runtimecfg.FieldSpec{
			{Key: "downloadAllowedCidrs", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "downloadDeniedCidrs", Type: runtimecfg.TypeStringList, Default: []string{}, HotReload: true},
			{Key: "syncAllowedCidrs", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "syncDeniedCidrs", Type: runtimecfg.TypeStringList, Default: []string{}, HotReload: true},
			{Key: "trustedInternalCidrs", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "stepUpTtlMinutes", Type: runtimecfg.TypeInt, Default: 15, Min: floatPtr(1), Max: floatPtr(120), HotReload: true},
			{Key: "requireStepUpOnAclChange", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
			{Key: "requireStepUpOnSensitiveDownload", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "sensitivityLabelsEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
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
		SensitivityLabelsEnabled:         true,
	}
	loaded, _, err := runtimecfg.Load(ctx, cfg, Namespace, defaults)
	ttl := loaded.StepUpTTLMinutes
	if ttl < 1 || ttl > 120 {
		ttl = 15
	}
	return Settings{
		DownloadAllowedCIDRs:             []string(loaded.DownloadAllowedCIDRs),
		DownloadDeniedCIDRs:              []string(loaded.DownloadDeniedCIDRs),
		SyncAllowedCIDRs:                 []string(loaded.SyncAllowedCIDRs),
		SyncDeniedCIDRs:                  []string(loaded.SyncDeniedCIDRs),
		TrustedInternalCIDRs:             []string(loaded.TrustedInternalCIDRs),
		StepUpTTLMinutes:                 ttl,
		RequireStepUpOnACLChange:         loaded.RequireStepUpOnACLChange,
		RequireStepUpOnSensitiveDownload: loaded.RequireStepUpOnSensitiveDownload,
		SensitivityLabelsEnabled:         loaded.SensitivityLabelsEnabled,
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

// NormalizeCIDRs validates and canonicalizes CIDR prefixes or bare IP addresses.
func NormalizeCIDRs(raw []string) ([]string, bool) {
	if len(raw) == 0 {
		return []string{}, true
	}
	if len(raw) > 64 {
		return nil, false
	}
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		s := strings.TrimSpace(entry)
		if s == "" {
			continue
		}
		pfx, ok := ParsePrefix(s)
		if !ok {
			return nil, false
		}
		var norm string
		if strings.Contains(s, "/") {
			norm = pfx.String()
		} else {
			norm = pfx.Addr().String()
		}
		if !slices.Contains(out, norm) {
			out = append(out, norm)
		}
	}
	return out, true
}

// MatchFirst returns the first matching rule token from cidrs containing addr.
func MatchFirst(addr netip.Addr, cidrs []string) (string, bool) {
	addr = addr.Unmap()
	for _, entry := range cidrs {
		pfx, ok := ParsePrefix(entry)
		if !ok {
			continue
		}
		if pfx.Contains(addr) {
			return strings.TrimSpace(entry), true
		}
	}
	return "", false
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
	_, matched := MatchFirst(addr, cidrs)
	return matched
}

// EvaluateIP applies Kanri's strict DLP IP evaluation precedence:
// 1. deniedCidrs FIRST (blacklist always overrides allowlists and trustedInternalCidrs).
// 2. trustedInternalCidrs (explicitly allowed if configured and not denied).
// 3. global allowedCidrs + optional nodeAllowedCidrs (both must permit when configured).
// When strictInvalidIP is false and no restriction lists are configured, empty/unparseable
// client IPs default-allow to preserve backwards compatibility in non-restricted deployments.
func EvaluateIP(
	clientIP string,
	scope string,
	deniedCIDRs []string,
	trustedInternalCIDRs []string,
	globalAllowedCIDRs []string,
	nodeAllowedCIDRs []string,
	strictInvalidIP bool,
) api.IPTestResult {
	scope = strings.ToLower(strings.TrimSpace(scope))
	if scope == "" {
		scope = api.IPScopeDownload
	}
	hasRestrictions := len(deniedCIDRs) > 0 || len(globalAllowedCIDRs) > 0 || len(nodeAllowedCIDRs) > 0
	addr, err := netip.ParseAddr(strings.TrimSpace(clientIP))
	if err != nil {
		if !strictInvalidIP && !hasRestrictions {
			return api.IPTestResult{
				Allowed:   true,
				MatchKind: api.IPMatchDefaultAllow,
				Reason:    "no_allowlist_configured",
			}
		}
		return api.IPTestResult{
			Allowed:   false,
			MatchKind: api.IPMatchInvalidIP,
			Reason:    "invalid_client_ip",
		}
	}
	addr = addr.Unmap()

	// 1. Explicit deny list ALWAYS wins over allowlists and trusted internal CIDRs.
	if rule, ok := MatchFirst(addr, deniedCIDRs); ok {
		reason := "download_cidr_denied"
		if scope == api.IPScopeSync {
			reason = "sync_cidr_denied"
		}
		return api.IPTestResult{
			Allowed:     false,
			MatchedRule: rule,
			MatchKind:   api.IPMatchDenied,
			Reason:      reason,
		}
	}

	// 2. Trusted internal CIDRs explicitly allow non-denied internal clients.
	if rule, ok := MatchFirst(addr, trustedInternalCIDRs); ok {
		return api.IPTestResult{
			Allowed:     true,
			MatchedRule: rule,
			MatchKind:   api.IPMatchTrusted,
			Reason:      "trusted_internal_cidr",
		}
	}

	// 3. Global and node allowlists.
	hasGlobal := len(globalAllowedCIDRs) > 0
	hasNode := len(nodeAllowedCIDRs) > 0
	if !hasGlobal && !hasNode {
		return api.IPTestResult{
			Allowed:   true,
			MatchKind: api.IPMatchDefaultAllow,
			Reason:    "no_allowlist_configured",
		}
	}

	var globalRule string
	if hasGlobal {
		var ok bool
		globalRule, ok = MatchFirst(addr, globalAllowedCIDRs)
		if !ok {
			reason := "global_download_cidr_denied"
			if scope == api.IPScopeSync {
				reason = "sync_cidr_denied"
			}
			return api.IPTestResult{
				Allowed:   false,
				MatchKind: api.IPMatchNotInAllowlist,
				Reason:    reason,
			}
		}
	}

	if hasNode {
		nodeRule, ok := MatchFirst(addr, nodeAllowedCIDRs)
		if !ok {
			return api.IPTestResult{
				Allowed:   false,
				MatchKind: api.IPMatchNotInAllowlist,
				Reason:    "node_download_cidr_denied",
			}
		}
		return api.IPTestResult{
			Allowed:     true,
			MatchedRule: nodeRule,
			MatchKind:   api.IPMatchNodeAllowlist,
			Reason:      "matched_node_allowlist",
		}
	}

	return api.IPTestResult{
		Allowed:     true,
		MatchedRule: globalRule,
		MatchKind:   api.IPMatchGlobalAllowlist,
		Reason:      "matched_global_allowlist",
	}
}

// IntersectCIDRs intersects all non-empty CIDR restriction groups into canonical prefixes.
// Returns disjoint=true when two or more non-empty groups have an empty IP intersection.
func IntersectCIDRs(groups [][]string) (merged []string, disjoint bool) {
	var parsedGroups [][]netip.Prefix
	for _, g := range groups {
		if len(g) == 0 {
			continue
		}
		var pfxs []netip.Prefix
		for _, entry := range g {
			if p, ok := ParsePrefix(entry); ok {
				pfxs = append(pfxs, p)
			}
		}
		if len(pfxs) > 0 {
			parsedGroups = append(parsedGroups, pfxs)
		}
	}
	if len(parsedGroups) == 0 {
		return []string{}, false
	}

	cur := parsedGroups[0]
	for _, next := range parsedGroups[1:] {
		inter := make([]netip.Prefix, 0)
		for _, a := range cur {
			for _, b := range next {
				if a.Addr().Is4() != b.Addr().Is4() || !a.Overlaps(b) {
					continue
				}
				narrow := a
				if b.Bits() > a.Bits() {
					narrow = b
				}
				narrow = narrow.Masked()
				if !slices.Contains(inter, narrow) {
					inter = append(inter, narrow)
				}
			}
		}
		if len(inter) == 0 {
			return []string{}, true
		}
		cur = inter
	}

	out := make([]string, 0, len(cur))
	for _, p := range cur {
		s := p.Masked().String()
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	slices.Sort(out)
	return out, false
}
