// Package config declares the dynamic runtimecfg schema for namespace "pats"
// and loads normalized Personal Access Token policy limits.
package config

import (
	"context"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const (
	Namespace = "pats"

	DefaultEnabled              = true
	DefaultMaxTokensPerUser     = 20
	DefaultMaxExpiryDays        = 365
	DefaultLastUsedFlushSeconds = 60
	DefaultAllowedScopes        = "profile:read,spaces:read,files:preview,files:download,files:write,files:delete,history:restore,sync:pull,sync:push,acl:manage,bitable:read,bitable:write,tasks:read,tasks:write,comments:read,comments:write,ai:query,mcp:tools"

	MinMaxTokensPerUser     = 1
	MaxTokensPerUserCap     = 200
	MinExpiryDays           = 1
	MaxExpiryDaysCap        = 3650
	MinLastUsedFlushSeconds = 5
	MaxLastUsedFlushSeconds = 3600
)

// Settings holds effective dynamic settings for domains.pats.
// Exported field names match camelCase runtimecfg keys case-insensitively without json tags.
type Settings struct {
	Enabled              bool
	MaxTokensPerUser     int
	MaxExpiryDays        int
	LastUsedFlushSeconds int
	AllowedScopes        string
}

// Defaults returns the baseline pats configuration when no runtimecfg override exists.
func Defaults() Settings {
	return Settings{
		Enabled:              DefaultEnabled,
		MaxTokensPerUser:     DefaultMaxTokensPerUser,
		MaxExpiryDays:        DefaultMaxExpiryDays,
		LastUsedFlushSeconds: DefaultLastUsedFlushSeconds,
		AllowedScopes:        DefaultAllowedScopes,
	}
}

// Load reads namespace "pats" from reader and normalizes values into safe bounds.
func Load(ctx context.Context, reader runtimecfg.Reader) Settings {
	def := Defaults()
	loaded, _, err := runtimecfg.Load(ctx, reader, Namespace, def)
	if err != nil {
		return def
	}
	return normalize(loaded)
}

func normalize(s Settings) Settings {
	def := Defaults()
	if s.MaxTokensPerUser < MinMaxTokensPerUser {
		s.MaxTokensPerUser = def.MaxTokensPerUser
	}
	if s.MaxTokensPerUser > MaxTokensPerUserCap {
		s.MaxTokensPerUser = MaxTokensPerUserCap
	}
	if s.MaxExpiryDays < MinExpiryDays {
		s.MaxExpiryDays = def.MaxExpiryDays
	}
	if s.MaxExpiryDays > MaxExpiryDaysCap {
		s.MaxExpiryDays = MaxExpiryDaysCap
	}
	if s.LastUsedFlushSeconds < MinLastUsedFlushSeconds {
		s.LastUsedFlushSeconds = def.LastUsedFlushSeconds
	}
	if s.LastUsedFlushSeconds > MaxLastUsedFlushSeconds {
		s.LastUsedFlushSeconds = MaxLastUsedFlushSeconds
	}
	if strings.TrimSpace(s.AllowedScopes) == "" {
		s.AllowedScopes = def.AllowedScopes
	}
	return s
}

// ParseAllowedScopes splits the comma-separated allowlist into normalized unique scope tokens.
func ParseAllowedScopes(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		scope := strings.TrimSpace(part)
		if scope == "" || slices.Contains(out, scope) {
			continue
		}
		out = append(out, scope)
	}
	return out
}

// SchemaSpec declares the runtimecfg.schemas@1 specification for namespace "pats".
func SchemaSpec() runtimecfg.SchemaSpec {
	minTokens := float64(MinMaxTokensPerUser)
	maxTokens := float64(MaxTokensPerUserCap)
	minExpiry := float64(MinExpiryDays)
	maxExpiry := float64(MaxExpiryDaysCap)
	minFlush := float64(MinLastUsedFlushSeconds)
	maxFlush := float64(MaxLastUsedFlushSeconds)

	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.pats",
		Fields: []runtimecfg.FieldSpec{
			{
				Key:            "enabled",
				Type:           runtimecfg.TypeBool,
				Default:        DefaultEnabled,
				HotReload:      true,
				DescriptionKey: "pats.cfg_enabled",
			},
			{
				Key:            "maxTokensPerUser",
				Type:           runtimecfg.TypeInt,
				Default:        DefaultMaxTokensPerUser,
				Min:            &minTokens,
				Max:            &maxTokens,
				HotReload:      true,
				DescriptionKey: "pats.cfg_max_tokens_per_user",
			},
			{
				Key:            "maxExpiryDays",
				Type:           runtimecfg.TypeInt,
				Default:        DefaultMaxExpiryDays,
				Min:            &minExpiry,
				Max:            &maxExpiry,
				HotReload:      true,
				DescriptionKey: "pats.cfg_max_expiry_days",
			},
			{
				Key:            "lastUsedFlushSeconds",
				Type:           runtimecfg.TypeInt,
				Default:        DefaultLastUsedFlushSeconds,
				Min:            &minFlush,
				Max:            &maxFlush,
				HotReload:      true,
				DescriptionKey: "pats.cfg_last_used_flush_seconds",
			},
			{
				Key:            "allowedScopes",
				Type:           runtimecfg.TypeString,
				Default:        DefaultAllowedScopes,
				HotReload:      true,
				DescriptionKey: "pats.cfg_allowed_scopes",
			},
		},
	}
}
