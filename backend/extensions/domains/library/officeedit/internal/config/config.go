package config

import (
	"context"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/doceditor"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "office.editor"

type rawSettings struct {
	Enabled                 bool     `json:"enabled"`
	Provider                string   `json:"provider"`
	ServerURL               string   `json:"serverUrl"`
	PublicURL               string   `json:"publicUrl"`
	JWTSecret               string   `json:"jwtSecret"`
	JWTHeader               string   `json:"jwtHeader"`
	KanriCallbackBaseURL    string   `json:"kanriCallbackBaseUrl"`
	AllowedInternalCIDRs    []string `json:"allowedInternalCidrs"`
	RequestTimeoutSeconds   int      `json:"requestTimeoutSeconds"`
	HealthCacheTTLSeconds   int      `json:"healthCacheTtlSeconds"`
	MaxFileSizeMB           int      `json:"maxFileSizeMb"`
	EditableFormats         []string `json:"editableFormats"`
	AutoLockMode            string   `json:"autoLockMode"`
	ConflictPolicy          string   `json:"conflictPolicy"`
	CircuitFailureThreshold int      `json:"circuitFailureThreshold"`
	CircuitCooldownSeconds  int      `json:"circuitCooldownSeconds"`
}

func Defaults() doceditor.RuntimeSettings {
	return doceditor.RuntimeSettings{
		Enabled:                 false,
		Provider:                "onlyoffice",
		ServerURL:               "",
		PublicURL:               "",
		JWTSecret:               "",
		JWTHeader:               "Authorization",
		KanriCallbackBaseURL:    "",
		AllowedInternalCIDRs:    []string{},
		RequestTimeoutSeconds:   10,
		HealthCacheTTLSeconds:   15,
		MaxFileSizeMB:           50,
		EditableFormats:         append([]string(nil), doceditor.DefaultEditableFormats...),
		AutoLockMode:            doceditor.AutoLockExclusive,
		ConflictPolicy:          doceditor.ConflictSaveCopy,
		CircuitFailureThreshold: 3,
		CircuitCooldownSeconds:  30,
	}
}

func Load(ctx context.Context, reader runtimecfg.Reader) doceditor.RuntimeSettings {
	d := Defaults()
	raw := rawSettings{
		Enabled:                 d.Enabled,
		Provider:                d.Provider,
		ServerURL:               d.ServerURL,
		PublicURL:               d.PublicURL,
		JWTSecret:               d.JWTSecret,
		JWTHeader:               d.JWTHeader,
		KanriCallbackBaseURL:    d.KanriCallbackBaseURL,
		AllowedInternalCIDRs:    d.AllowedInternalCIDRs,
		RequestTimeoutSeconds:   d.RequestTimeoutSeconds,
		HealthCacheTTLSeconds:   d.HealthCacheTTLSeconds,
		MaxFileSizeMB:           d.MaxFileSizeMB,
		EditableFormats:         d.EditableFormats,
		AutoLockMode:            d.AutoLockMode,
		ConflictPolicy:          d.ConflictPolicy,
		CircuitFailureThreshold: d.CircuitFailureThreshold,
		CircuitCooldownSeconds:  d.CircuitCooldownSeconds,
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, Namespace, raw)

	out := doceditor.RuntimeSettings{
		Enabled:                 loaded.Enabled,
		Provider:                strings.TrimSpace(strings.ToLower(loaded.Provider)),
		ServerURL:               strings.TrimRight(strings.TrimSpace(loaded.ServerURL), "/"),
		PublicURL:               strings.TrimRight(strings.TrimSpace(loaded.PublicURL), "/"),
		JWTSecret:               strings.TrimSpace(loaded.JWTSecret),
		JWTHeader:               strings.TrimSpace(loaded.JWTHeader),
		KanriCallbackBaseURL:    strings.TrimRight(strings.TrimSpace(loaded.KanriCallbackBaseURL), "/"),
		AllowedInternalCIDRs:    cleanList(loaded.AllowedInternalCIDRs),
		RequestTimeoutSeconds:   clampInt(loaded.RequestTimeoutSeconds, 2, 120, d.RequestTimeoutSeconds),
		HealthCacheTTLSeconds:   clampInt(loaded.HealthCacheTTLSeconds, 2, 300, d.HealthCacheTTLSeconds),
		MaxFileSizeMB:           clampInt(loaded.MaxFileSizeMB, 1, 250, d.MaxFileSizeMB),
		EditableFormats:         doceditor.NormalizeEditableFormats(loaded.EditableFormats),
		AutoLockMode:            strings.TrimSpace(strings.ToLower(loaded.AutoLockMode)),
		ConflictPolicy:          strings.TrimSpace(strings.ToLower(loaded.ConflictPolicy)),
		CircuitFailureThreshold: clampInt(loaded.CircuitFailureThreshold, 1, 20, d.CircuitFailureThreshold),
		CircuitCooldownSeconds:  clampInt(loaded.CircuitCooldownSeconds, 5, 600, d.CircuitCooldownSeconds),
	}
	if out.Provider == "" {
		out.Provider = d.Provider
	}
	if out.JWTHeader == "" {
		out.JWTHeader = d.JWTHeader
	}
	switch out.AutoLockMode {
	case doceditor.AutoLockExclusive, doceditor.AutoLockAdvisory, doceditor.AutoLockNone:
	default:
		out.AutoLockMode = d.AutoLockMode
	}
	switch out.ConflictPolicy {
	case doceditor.ConflictSaveCopy, doceditor.ConflictReject:
	default:
		out.ConflictPolicy = d.ConflictPolicy
	}
	return out
}

func fptr(v float64) *float64 { return &v }

func Schema() runtimecfg.SchemaSpec {
	d := Defaults()
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.officeedit",
		Fields: []runtimecfg.FieldSpec{
			{Key: "enabled", Type: runtimecfg.TypeBool, Default: d.Enabled, HotReload: true, DescriptionKey: "officeedit.cfg_enabled"},
			{Key: "provider", Type: runtimecfg.TypeString, Default: d.Provider, Enum: []string{"onlyoffice"}, HotReload: true, DescriptionKey: "officeedit.cfg_provider"},
			{Key: "serverUrl", Type: runtimecfg.TypeString, Default: d.ServerURL, HotReload: true, DescriptionKey: "officeedit.cfg_server_url"},
			{Key: "publicUrl", Type: runtimecfg.TypeString, Default: d.PublicURL, HotReload: true, DescriptionKey: "officeedit.cfg_public_url"},
			{Key: "jwtSecret", Type: runtimecfg.TypeString, Default: d.JWTSecret, Sensitive: true, HotReload: true, DescriptionKey: "officeedit.cfg_jwt_secret"},
			{Key: "jwtHeader", Type: runtimecfg.TypeString, Default: d.JWTHeader, HotReload: true, DescriptionKey: "officeedit.cfg_jwt_header"},
			{Key: "kanriCallbackBaseUrl", Type: runtimecfg.TypeString, Default: d.KanriCallbackBaseURL, HotReload: true, DescriptionKey: "officeedit.cfg_callback_base_url"},
			{Key: "allowedInternalCidrs", Type: runtimecfg.TypeStringList, Default: d.AllowedInternalCIDRs, HotReload: true, DescriptionKey: "officeedit.cfg_allowed_cidrs"},
			{Key: "requestTimeoutSeconds", Type: runtimecfg.TypeInt, Default: d.RequestTimeoutSeconds, Min: fptr(2), Max: fptr(120), HotReload: true, DescriptionKey: "officeedit.cfg_request_timeout"},
			{Key: "healthCacheTtlSeconds", Type: runtimecfg.TypeInt, Default: d.HealthCacheTTLSeconds, Min: fptr(2), Max: fptr(300), HotReload: true, DescriptionKey: "officeedit.cfg_health_cache_ttl"},
			{Key: "maxFileSizeMb", Type: runtimecfg.TypeInt, Default: d.MaxFileSizeMB, Min: fptr(1), Max: fptr(250), HotReload: true, DescriptionKey: "officeedit.cfg_max_file_size_mb"},
			{Key: "editableFormats", Type: runtimecfg.TypeStringList, Default: d.EditableFormats, HotReload: true, DescriptionKey: "officeedit.cfg_editable_formats"},
			{Key: "autoLockMode", Type: runtimecfg.TypeString, Default: d.AutoLockMode, Enum: []string{doceditor.AutoLockExclusive, doceditor.AutoLockAdvisory, doceditor.AutoLockNone}, HotReload: true, DescriptionKey: "officeedit.cfg_auto_lock_mode"},
			{Key: "conflictPolicy", Type: runtimecfg.TypeString, Default: d.ConflictPolicy, Enum: []string{doceditor.ConflictSaveCopy, doceditor.ConflictReject}, HotReload: true, DescriptionKey: "officeedit.cfg_conflict_policy"},
			{Key: "circuitFailureThreshold", Type: runtimecfg.TypeInt, Default: d.CircuitFailureThreshold, Min: fptr(1), Max: fptr(20), HotReload: true, DescriptionKey: "officeedit.cfg_circuit_threshold"},
			{Key: "circuitCooldownSeconds", Type: runtimecfg.TypeInt, Default: d.CircuitCooldownSeconds, Min: fptr(5), Max: fptr(600), HotReload: true, DescriptionKey: "officeedit.cfg_circuit_cooldown"},
		},
	}
}

func cleanList(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func clampInt(v, minV, maxV, def int) int {
	if v < minV || v > maxV {
		return def
	}
	return v
}
