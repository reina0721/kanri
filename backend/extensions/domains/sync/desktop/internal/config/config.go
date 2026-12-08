package config

import (
	"context"
	"path"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "sync.clients"

type Settings struct {
	RequireRegisteredClientID bool
	IgnoredFilenamePatterns   []string
	MaxOfflineSessionsPerUser int
	OfflineSessionTTLDays     int
	AllowMobileOfflineCache   bool
	AllowSelectiveSubtreePull bool
}

type rawSettings struct {
	RequireRegisteredClientID bool   `json:"requireRegisteredClientId"`
	IgnoredFilenamePatterns   string `json:"ignoredFilenamePatterns"`
	MaxOfflineSessionsPerUser int    `json:"maxOfflineSessionsPerUser"`
	OfflineSessionTTLDays     int    `json:"offlineSessionTtlDays"`
	AllowMobileOfflineCache   bool   `json:"allowMobileOfflineCache"`
	AllowSelectiveSubtreePull bool   `json:"allowSelectiveSubtreePull"`
}

const defaultIgnoredPatterns = ".DS_Store,Thumbs.db,desktop.ini,._*"

func Defaults() Settings {
	return Settings{
		RequireRegisteredClientID: false,
		IgnoredFilenamePatterns:   splitCSV(defaultIgnoredPatterns),
		MaxOfflineSessionsPerUser: 10,
		OfflineSessionTTLDays:     14,
		AllowMobileOfflineCache:   true,
		AllowSelectiveSubtreePull: true,
	}
}

func Load(ctx context.Context, reader runtimecfg.Reader) Settings {
	d := Defaults()
	raw := rawSettings{
		RequireRegisteredClientID: d.RequireRegisteredClientID,
		IgnoredFilenamePatterns:   defaultIgnoredPatterns,
		MaxOfflineSessionsPerUser: d.MaxOfflineSessionsPerUser,
		OfflineSessionTTLDays:     d.OfflineSessionTTLDays,
		AllowMobileOfflineCache:   d.AllowMobileOfflineCache,
		AllowSelectiveSubtreePull: d.AllowSelectiveSubtreePull,
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, Namespace, raw)
	out := Settings{
		RequireRegisteredClientID: loaded.RequireRegisteredClientID,
		IgnoredFilenamePatterns:   splitCSV(loaded.IgnoredFilenamePatterns),
		MaxOfflineSessionsPerUser: loaded.MaxOfflineSessionsPerUser,
		OfflineSessionTTLDays:     loaded.OfflineSessionTTLDays,
		AllowMobileOfflineCache:   loaded.AllowMobileOfflineCache,
		AllowSelectiveSubtreePull: loaded.AllowSelectiveSubtreePull,
	}
	if out.MaxOfflineSessionsPerUser < 1 || out.MaxOfflineSessionsPerUser > 100 {
		out.MaxOfflineSessionsPerUser = d.MaxOfflineSessionsPerUser
	}
	if out.OfflineSessionTTLDays < 1 || out.OfflineSessionTTLDays > 365 {
		out.OfflineSessionTTLDays = d.OfflineSessionTTLDays
	}
	return out
}

func Schema() runtimecfg.SchemaSpec {
	minOne := 1.0
	maxSessions := 100.0
	maxDays := 365.0
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.sync",
		Fields: []runtimecfg.FieldSpec{
			{Key: "requireRegisteredClientId", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
			{Key: "ignoredFilenamePatterns", Type: runtimecfg.TypeString, Default: defaultIgnoredPatterns, HotReload: true},
			{Key: "maxOfflineSessionsPerUser", Type: runtimecfg.TypeInt, Default: 10, Min: &minOne, Max: &maxSessions, HotReload: true},
			{Key: "offlineSessionTtlDays", Type: runtimecfg.TypeInt, Default: 14, Min: &minOne, Max: &maxDays, HotReload: true},
			{Key: "allowMobileOfflineCache", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "allowSelectiveSubtreePull", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
		},
	}
}

// MatchesIgnored checks whether any path segment matches one of the configured glob patterns.
func MatchesIgnored(relPath string, patterns []string) bool {
	if len(patterns) == 0 {
		return false
	}
	parts := strings.Split(strings.ReplaceAll(relPath, "\\", "/"), "/")
	for _, seg := range parts {
		if seg == "" {
			continue
		}
		for _, pat := range patterns {
			if ok, err := path.Match(pat, seg); err == nil && ok {
				return true
			}
		}
	}
	return false
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
