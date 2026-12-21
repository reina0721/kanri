package config

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "system.diagnostics"

type Policy struct {
	Enabled                 bool
	RingBufferCapacity      int
	LiveStreamEnabled       bool
	MaxConcurrentStreams    int
	MaxLevelOverrideMinutes int
	CommandConsoleEnabled   bool
	AllowMutatingCommands   bool
	BundleMaxLogEntries     int
}

func DefaultPolicy() Policy {
	return Policy{
		Enabled:                 true,
		RingBufferCapacity:      3000,
		LiveStreamEnabled:       true,
		MaxConcurrentStreams:    5,
		MaxLevelOverrideMinutes: 60,
		CommandConsoleEnabled:   true,
		AllowMutatingCommands:   false,
		BundleMaxLogEntries:     200,
	}
}

func Schema() runtimecfg.SchemaSpec {
	def := DefaultPolicy()
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.diagnostics",
		Fields: []runtimecfg.FieldSpec{
			{
				Key:            "enabled",
				Type:           runtimecfg.TypeBool,
				Default:        def.Enabled,
				HotReload:      true,
				DescriptionKey: "diagnostics.config.enabled",
			},
			{
				Key:            "ringBufferCapacity",
				Type:           runtimecfg.TypeInt,
				Default:        def.RingBufferCapacity,
				Min:            floatPtr(200),
				Max:            floatPtr(20000),
				HotReload:      true,
				DescriptionKey: "diagnostics.config.ring_buffer_capacity",
			},
			{
				Key:            "liveStreamEnabled",
				Type:           runtimecfg.TypeBool,
				Default:        def.LiveStreamEnabled,
				HotReload:      true,
				DescriptionKey: "diagnostics.config.live_stream_enabled",
			},
			{
				Key:            "maxConcurrentStreams",
				Type:           runtimecfg.TypeInt,
				Default:        def.MaxConcurrentStreams,
				Min:            floatPtr(1),
				Max:            floatPtr(50),
				HotReload:      true,
				DescriptionKey: "diagnostics.config.max_concurrent_streams",
			},
			{
				Key:            "maxLevelOverrideMinutes",
				Type:           runtimecfg.TypeInt,
				Default:        def.MaxLevelOverrideMinutes,
				Min:            floatPtr(1),
				Max:            floatPtr(1440),
				HotReload:      true,
				DescriptionKey: "diagnostics.config.max_level_override_minutes",
			},
			{
				Key:            "commandConsoleEnabled",
				Type:           runtimecfg.TypeBool,
				Default:        def.CommandConsoleEnabled,
				HotReload:      true,
				DescriptionKey: "diagnostics.config.command_console_enabled",
			},
			{
				Key:            "allowMutatingCommands",
				Type:           runtimecfg.TypeBool,
				Default:        def.AllowMutatingCommands,
				HotReload:      true,
				DescriptionKey: "diagnostics.config.allow_mutating_commands",
			},
			{
				Key:            "bundleMaxLogEntries",
				Type:           runtimecfg.TypeInt,
				Default:        def.BundleMaxLogEntries,
				Min:            floatPtr(20),
				Max:            floatPtr(1000),
				HotReload:      true,
				DescriptionKey: "diagnostics.config.bundle_max_log_entries",
			},
		},
	}
}

func Load(ctx context.Context, reader runtimecfg.Reader) Policy {
	p := DefaultPolicy()
	if reader == nil {
		return p
	}
	type rawPolicy struct {
		Enabled                 *bool `json:"enabled"`
		RingBufferCapacity      *int  `json:"ringBufferCapacity"`
		LiveStreamEnabled       *bool `json:"liveStreamEnabled"`
		MaxConcurrentStreams    *int  `json:"maxConcurrentStreams"`
		MaxLevelOverrideMinutes *int  `json:"maxLevelOverrideMinutes"`
		CommandConsoleEnabled   *bool `json:"commandConsoleEnabled"`
		AllowMutatingCommands   *bool `json:"allowMutatingCommands"`
		BundleMaxLogEntries     *int  `json:"bundleMaxLogEntries"`
	}
	raw, _, err := runtimecfg.Load(ctx, reader, Namespace, rawPolicy{})
	if err != nil {
		return p
	}
	if raw.Enabled != nil {
		p.Enabled = *raw.Enabled
	}
	if raw.RingBufferCapacity != nil && *raw.RingBufferCapacity >= 200 && *raw.RingBufferCapacity <= 20000 {
		p.RingBufferCapacity = *raw.RingBufferCapacity
	}
	if raw.LiveStreamEnabled != nil {
		p.LiveStreamEnabled = *raw.LiveStreamEnabled
	}
	if raw.MaxConcurrentStreams != nil && *raw.MaxConcurrentStreams >= 1 && *raw.MaxConcurrentStreams <= 50 {
		p.MaxConcurrentStreams = *raw.MaxConcurrentStreams
	}
	if raw.MaxLevelOverrideMinutes != nil && *raw.MaxLevelOverrideMinutes >= 1 && *raw.MaxLevelOverrideMinutes <= 1440 {
		p.MaxLevelOverrideMinutes = *raw.MaxLevelOverrideMinutes
	}
	if raw.CommandConsoleEnabled != nil {
		p.CommandConsoleEnabled = *raw.CommandConsoleEnabled
	}
	if raw.AllowMutatingCommands != nil {
		p.AllowMutatingCommands = *raw.AllowMutatingCommands
	}
	if raw.BundleMaxLogEntries != nil && *raw.BundleMaxLogEntries >= 20 && *raw.BundleMaxLogEntries <= 1000 {
		p.BundleMaxLogEntries = *raw.BundleMaxLogEntries
	}
	return p
}

func floatPtr(v float64) *float64 { return &v }
