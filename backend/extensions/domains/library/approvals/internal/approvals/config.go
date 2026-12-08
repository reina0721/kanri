package approvals

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "library.approvals"

type Settings struct {
	Enabled            bool
	AllowSelfApproval  bool
	AutoExpireDays     int
	MaxPendingPerSpace int
}

type rawSettings struct {
	Enabled            bool `json:"enabled"`
	AllowSelfApproval  bool `json:"allowSelfApproval"`
	AutoExpireDays     int  `json:"autoExpireDays"`
	MaxPendingPerSpace int  `json:"maxPendingPerSpace"`
}

func Schema() runtimecfg.SchemaSpec {
	minDays, maxDays := 1.0, 365.0
	minPend, maxPend := 10.0, 10000.0
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.approvals",
		Fields: []runtimecfg.FieldSpec{
			{Key: "enabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "allowSelfApproval", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
			{Key: "autoExpireDays", Type: runtimecfg.TypeInt, Default: 14, Min: &minDays, Max: &maxDays, HotReload: true},
			{Key: "maxPendingPerSpace", Type: runtimecfg.TypeInt, Default: 500, Min: &minPend, Max: &maxPend, HotReload: true},
		},
	}
}

func LoadSettings(ctx context.Context, cfg runtimecfg.Reader) Settings {
	defaults := rawSettings{
		Enabled:            true,
		AllowSelfApproval:  false,
		AutoExpireDays:     14,
		MaxPendingPerSpace: 500,
	}
	loaded, _, _ := runtimecfg.Load(ctx, cfg, Namespace, defaults)
	out := Settings{
		Enabled:            loaded.Enabled,
		AllowSelfApproval:  loaded.AllowSelfApproval,
		AutoExpireDays:     loaded.AutoExpireDays,
		MaxPendingPerSpace: loaded.MaxPendingPerSpace,
	}
	if out.AutoExpireDays < 1 || out.AutoExpireDays > 365 {
		out.AutoExpireDays = 14
	}
	if out.MaxPendingPerSpace < 10 || out.MaxPendingPerSpace > 10000 {
		out.MaxPendingPerSpace = 500
	}
	return out
}
