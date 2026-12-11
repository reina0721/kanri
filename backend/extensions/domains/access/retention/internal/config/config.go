package config

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "security.retention"

type Settings struct {
	Enabled                bool
	DefaultWORMMaxDays     int
	AllowAdminOverrideHold bool
}

type rawSettings struct {
	Enabled                bool `json:"enabled"`
	DefaultWORMMaxDays     int  `json:"defaultWormMaxDays"`
	AllowAdminOverrideHold bool `json:"allowAdminOverrideHold"`
}

func Defaults() Settings {
	return Settings{
		Enabled:                true,
		DefaultWORMMaxDays:     3650,
		AllowAdminOverrideHold: false,
	}
}

func Load(ctx context.Context, reader runtimecfg.Reader) Settings {
	d := Defaults()
	rawDef := rawSettings{
		Enabled:                d.Enabled,
		DefaultWORMMaxDays:     d.DefaultWORMMaxDays,
		AllowAdminOverrideHold: d.AllowAdminOverrideHold,
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, Namespace, rawDef)
	out := Settings{
		Enabled:                loaded.Enabled,
		DefaultWORMMaxDays:     loaded.DefaultWORMMaxDays,
		AllowAdminOverrideHold: loaded.AllowAdminOverrideHold,
	}
	if out.DefaultWORMMaxDays < 1 || out.DefaultWORMMaxDays > 36500 {
		out.DefaultWORMMaxDays = d.DefaultWORMMaxDays
	}
	return out
}

func Schema() runtimecfg.SchemaSpec {
	minDays := 1.0
	maxDays := 36500.0
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.retention",
		Fields: []runtimecfg.FieldSpec{
			{Key: "enabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "defaultWormMaxDays", Type: runtimecfg.TypeInt, Default: 3650, Min: &minDays, Max: &maxDays, HotReload: true},
			{Key: "allowAdminOverrideHold", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
		},
	}
}
