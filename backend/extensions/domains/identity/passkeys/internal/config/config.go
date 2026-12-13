package config

import (
	"context"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "identity.passkeys"

type Settings struct {
	Enabled               bool
	RPDisplayName         string
	RPID                  string
	RPOrigins             []string
	UserVerification      string // "preferred" | "required" | "discouraged"
	AllowStepUp           bool
	MaxCredentialsPerUser int
}

type rawSettings struct {
	Enabled               bool   `json:"enabled"`
	RPDisplayName         string `json:"rpDisplayName"`
	RPID                  string `json:"rpId"`
	RPOrigins             string `json:"rpOrigins"`
	UserVerification      string `json:"userVerification"`
	AllowStepUp           bool   `json:"allowStepUp"`
	MaxCredentialsPerUser int    `json:"maxCredentialsPerUser"`
}

func Defaults() Settings {
	return Settings{
		Enabled:               true,
		RPDisplayName:         "Kanri",
		RPID:                  "",
		RPOrigins:             nil,
		UserVerification:      "preferred",
		AllowStepUp:           true,
		MaxCredentialsPerUser: 10,
	}
}

func Load(ctx context.Context, reader runtimecfg.Reader) Settings {
	d := Defaults()
	raw := rawSettings{
		Enabled:               d.Enabled,
		RPDisplayName:         d.RPDisplayName,
		RPID:                  d.RPID,
		RPOrigins:             "",
		UserVerification:      d.UserVerification,
		AllowStepUp:           d.AllowStepUp,
		MaxCredentialsPerUser: d.MaxCredentialsPerUser,
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, Namespace, raw)
	uv := strings.ToLower(strings.TrimSpace(loaded.UserVerification))
	if uv != "preferred" && uv != "required" && uv != "discouraged" {
		uv = d.UserVerification
	}
	display := strings.TrimSpace(loaded.RPDisplayName)
	if display == "" {
		display = d.RPDisplayName
	}
	maxCreds := loaded.MaxCredentialsPerUser
	if maxCreds < 1 || maxCreds > 20 {
		maxCreds = d.MaxCredentialsPerUser
	}
	var origins []string
	for _, p := range strings.Split(loaded.RPOrigins, ",") {
		if t := strings.TrimSpace(p); t != "" {
			origins = append(origins, t)
		}
	}
	return Settings{
		Enabled:               loaded.Enabled,
		RPDisplayName:         display,
		RPID:                  strings.TrimSpace(loaded.RPID),
		RPOrigins:             origins,
		UserVerification:      uv,
		AllowStepUp:           loaded.AllowStepUp,
		MaxCredentialsPerUser: maxCreds,
	}
}

func Schema() runtimecfg.SchemaSpec {
	f := func(v float64) *float64 { return &v }
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.passkeys",
		Fields: []runtimecfg.FieldSpec{
			{Key: "enabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "rpDisplayName", Type: runtimecfg.TypeString, Default: "Kanri", HotReload: true},
			{Key: "rpId", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "rpOrigins", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "userVerification", Type: runtimecfg.TypeString, Default: "preferred", Enum: []string{"preferred", "required", "discouraged"}, HotReload: true},
			{Key: "allowStepUp", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "maxCredentialsPerUser", Type: runtimecfg.TypeInt, Default: 10, Min: f(1), Max: f(20), HotReload: true},
		},
	}
}
