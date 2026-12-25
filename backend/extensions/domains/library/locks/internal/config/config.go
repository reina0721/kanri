package config

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "library.collab"

type Settings struct {
	LocksEnabled          bool
	DefaultLockTTLMinutes int
	MaxLockTTLMinutes     int
}

type rawSettings struct {
	LocksEnabled          bool `json:"locksEnabled"`
	DefaultLockTTLMinutes int  `json:"defaultLockTtlMinutes"`
	MaxLockTTLMinutes     int  `json:"maxLockTtlMinutes"`
}

func Defaults() Settings {
	return Settings{
		LocksEnabled:          true,
		DefaultLockTTLMinutes: 30,
		MaxLockTTLMinutes:     480,
	}
}

func Load(ctx context.Context, reader runtimecfg.Reader) Settings {
	d := Defaults()
	raw := rawSettings{
		LocksEnabled:          d.LocksEnabled,
		DefaultLockTTLMinutes: d.DefaultLockTTLMinutes,
		MaxLockTTLMinutes:     d.MaxLockTTLMinutes,
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, Namespace, raw)
	out := Settings{
		LocksEnabled:          loaded.LocksEnabled,
		DefaultLockTTLMinutes: loaded.DefaultLockTTLMinutes,
		MaxLockTTLMinutes:     loaded.MaxLockTTLMinutes,
	}
	if out.DefaultLockTTLMinutes < 1 || out.DefaultLockTTLMinutes > 1440 {
		out.DefaultLockTTLMinutes = d.DefaultLockTTLMinutes
	}
	if out.MaxLockTTLMinutes < out.DefaultLockTTLMinutes || out.MaxLockTTLMinutes > 10080 {
		out.MaxLockTTLMinutes = max(d.MaxLockTTLMinutes, out.DefaultLockTTLMinutes)
	}
	return out
}

func Schema() runtimecfg.SchemaSpec {
	minTTL := 1.0
	maxDefTTL := 1440.0
	maxTTL := 10080.0
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.locks",
		Fields: []runtimecfg.FieldSpec{
			{Key: "locksEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "defaultLockTtlMinutes", Type: runtimecfg.TypeInt, Default: 30, Min: &minTTL, Max: &maxDefTTL, HotReload: true},
			{Key: "maxLockTtlMinutes", Type: runtimecfg.TypeInt, Default: 480, Min: &minTTL, Max: &maxTTL, HotReload: true},
		},
	}
}
