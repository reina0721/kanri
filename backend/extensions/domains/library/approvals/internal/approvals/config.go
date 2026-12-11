package approvals

import (
	"context"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const (
	Namespace = "library.approvals"

	EscalationModeSpaceAdmins = "space_admins"
	EscalationModeTeamManager = "team_manager"
)

type Settings struct {
	Enabled                        bool
	AllowSelfApproval              bool
	AutoExpireDays                 int
	MaxPendingPerSpace             int
	EnforceDesignatedReviewers     bool
	DefaultRequiredApprovals       int
	AllowStageDelegation           bool
	MaxStages                      int
	DefaultStageSLAHours           int
	EscalationCheckIntervalMinutes int
	EscalationTargetMode           string
	RemindCooldownMinutes          int
}

type rawSettings struct {
	Enabled                        bool   `json:"enabled"`
	AllowSelfApproval              bool   `json:"allowSelfApproval"`
	AutoExpireDays                 int    `json:"autoExpireDays"`
	MaxPendingPerSpace             int    `json:"maxPendingPerSpace"`
	EnforceDesignatedReviewers     bool   `json:"enforceDesignatedReviewers"`
	DefaultRequiredApprovals       int    `json:"defaultRequiredApprovals"`
	AllowStageDelegation           bool   `json:"allowStageDelegation"`
	MaxStages                      int    `json:"maxStages"`
	DefaultStageSLAHours           int    `json:"defaultStageSlaHours"`
	EscalationCheckIntervalMinutes int    `json:"escalationCheckIntervalMinutes"`
	EscalationTargetMode           string `json:"escalationTargetMode"`
	RemindCooldownMinutes          int    `json:"remindCooldownMinutes"`
}

func Schema() runtimecfg.SchemaSpec {
	minDays, maxDays := 1.0, 365.0
	minPend, maxPend := 10.0, 10000.0
	minQuorum, maxQuorum := 1.0, 10.0
	minStages, maxStages := 1.0, 10.0
	minSLA, maxSLA := 1.0, 720.0
	minSweep, maxSweep := 5.0, 1440.0
	minRemind, maxRemind := 1.0, 1440.0
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.approvals",
		Fields: []runtimecfg.FieldSpec{
			{Key: "enabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "allowSelfApproval", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
			{Key: "autoExpireDays", Type: runtimecfg.TypeInt, Default: 14, Min: &minDays, Max: &maxDays, HotReload: true},
			{Key: "maxPendingPerSpace", Type: runtimecfg.TypeInt, Default: 500, Min: &minPend, Max: &maxPend, HotReload: true},
			{Key: "enforceDesignatedReviewers", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "defaultRequiredApprovals", Type: runtimecfg.TypeInt, Default: 1, Min: &minQuorum, Max: &maxQuorum, HotReload: true},
			{Key: "allowStageDelegation", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
			{Key: "maxStages", Type: runtimecfg.TypeInt, Default: 5, Min: &minStages, Max: &maxStages, HotReload: true},
			{Key: "defaultStageSlaHours", Type: runtimecfg.TypeInt, Default: 48, Min: &minSLA, Max: &maxSLA, HotReload: true},
			{Key: "escalationCheckIntervalMinutes", Type: runtimecfg.TypeInt, Default: 15, Min: &minSweep, Max: &maxSweep, HotReload: true},
			{Key: "escalationTargetMode", Type: runtimecfg.TypeString, Default: EscalationModeSpaceAdmins, Enum: []string{EscalationModeSpaceAdmins, EscalationModeTeamManager}, HotReload: true},
			{Key: "remindCooldownMinutes", Type: runtimecfg.TypeInt, Default: 60, Min: &minRemind, Max: &maxRemind, HotReload: true, DescriptionKey: "approvals.cfg_remind_cooldown_minutes"},
		},
	}
}

func LoadSettings(ctx context.Context, cfg runtimecfg.Reader) Settings {
	defaults := rawSettings{
		Enabled:                        true,
		AllowSelfApproval:              false,
		AutoExpireDays:                 14,
		MaxPendingPerSpace:             500,
		EnforceDesignatedReviewers:     true,
		DefaultRequiredApprovals:       1,
		AllowStageDelegation:           false,
		MaxStages:                      5,
		DefaultStageSLAHours:           48,
		EscalationCheckIntervalMinutes: 15,
		EscalationTargetMode:           EscalationModeSpaceAdmins,
		RemindCooldownMinutes:          60,
	}
	loaded, _, _ := runtimecfg.Load(ctx, cfg, Namespace, defaults)
	out := Settings{
		Enabled:                        loaded.Enabled,
		AllowSelfApproval:              loaded.AllowSelfApproval,
		AutoExpireDays:                 loaded.AutoExpireDays,
		MaxPendingPerSpace:             loaded.MaxPendingPerSpace,
		EnforceDesignatedReviewers:     loaded.EnforceDesignatedReviewers,
		DefaultRequiredApprovals:       loaded.DefaultRequiredApprovals,
		AllowStageDelegation:           loaded.AllowStageDelegation,
		MaxStages:                      loaded.MaxStages,
		DefaultStageSLAHours:           loaded.DefaultStageSLAHours,
		EscalationCheckIntervalMinutes: loaded.EscalationCheckIntervalMinutes,
		EscalationTargetMode:           strings.TrimSpace(loaded.EscalationTargetMode),
		RemindCooldownMinutes:          loaded.RemindCooldownMinutes,
	}
	if out.AutoExpireDays < 1 || out.AutoExpireDays > 365 {
		out.AutoExpireDays = 14
	}
	if out.MaxPendingPerSpace < 10 || out.MaxPendingPerSpace > 10000 {
		out.MaxPendingPerSpace = 500
	}
	if out.DefaultRequiredApprovals < 1 || out.DefaultRequiredApprovals > 10 {
		out.DefaultRequiredApprovals = 1
	}
	if out.MaxStages < 1 || out.MaxStages > 10 {
		out.MaxStages = 5
	}
	if out.DefaultStageSLAHours < 1 || out.DefaultStageSLAHours > 720 {
		out.DefaultStageSLAHours = 48
	}
	if out.EscalationCheckIntervalMinutes < 5 || out.EscalationCheckIntervalMinutes > 1440 {
		out.EscalationCheckIntervalMinutes = 15
	}
	if out.EscalationTargetMode != EscalationModeSpaceAdmins && out.EscalationTargetMode != EscalationModeTeamManager {
		out.EscalationTargetMode = EscalationModeSpaceAdmins
	}
	if out.RemindCooldownMinutes < 1 || out.RemindCooldownMinutes > 1440 {
		out.RemindCooldownMinutes = 60
	}
	return out
}
