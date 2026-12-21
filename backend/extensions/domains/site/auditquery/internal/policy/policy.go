// Package policy defines dynamic runtime configuration defaults, schema, and loader
// for the "auditquery" runtimecfg namespace.
package policy

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const (
	Namespace       = "auditquery"
	SIEMNamespace   = "audit.siem"
	PolicyNamespace = "audit.policy"

	minPageSize        = 1
	maxPageSizeBound   = 500
	minExportRecords   = 100
	maxExportRecords   = 100000
	minWindowDays      = 1
	maxDefaultWindow   = 365
	maxWindowDaysBound = 3650
)

// Config holds hot-reloadable pagination, export, and query time-window limits.
type Config struct {
	MaxPageSize       int
	MaxExportRecords  int
	DefaultWindowDays int
	MaxWindowDays     int
}

// DefaultConfig returns safe built-in defaults for audit log queries and compliance exports.
func DefaultConfig() Config {
	return Config{
		MaxPageSize:       100,
		MaxExportRecords:  10000,
		DefaultWindowDays: 30,
		MaxWindowDays:     365,
	}
}

// Load overlays the persisted "auditquery" runtimecfg namespace onto defaults.
func Load(ctx context.Context, reader runtimecfg.Reader) Config {
	def := DefaultConfig()
	loaded, _, err := runtimecfg.Load(ctx, reader, Namespace, def)
	if err != nil {
		return def
	}
	return normalize(loaded, def)
}

func normalize(cfg, def Config) Config {
	if cfg.MaxPageSize < minPageSize || cfg.MaxPageSize > maxPageSizeBound {
		cfg.MaxPageSize = def.MaxPageSize
	}
	if cfg.MaxExportRecords < minExportRecords || cfg.MaxExportRecords > maxExportRecords {
		cfg.MaxExportRecords = def.MaxExportRecords
	}
	if cfg.MaxWindowDays < minWindowDays || cfg.MaxWindowDays > maxWindowDaysBound {
		cfg.MaxWindowDays = def.MaxWindowDays
	}
	if cfg.DefaultWindowDays < minWindowDays || cfg.DefaultWindowDays > maxDefaultWindow {
		cfg.DefaultWindowDays = def.DefaultWindowDays
	}
	if cfg.DefaultWindowDays > cfg.MaxWindowDays {
		cfg.DefaultWindowDays = cfg.MaxWindowDays
	}
	return cfg
}

// SchemaSpec declares the runtimecfg.schemas@1 specification for namespace "auditquery".
func SchemaSpec() runtimecfg.SchemaSpec {
	def := DefaultConfig()
	minPage, maxPage := float64(minPageSize), float64(maxPageSizeBound)
	minExp, maxExp := float64(minExportRecords), float64(maxExportRecords)
	minWin, maxDefWin, maxWin := float64(minWindowDays), float64(maxDefaultWindow), float64(maxWindowDaysBound)
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.auditquery",
		Fields: []runtimecfg.FieldSpec{
			{
				Key:            "maxPageSize",
				Type:           runtimecfg.TypeInt,
				Default:        def.MaxPageSize,
				Min:            &minPage,
				Max:            &maxPage,
				HotReload:      true,
				DescriptionKey: "auditquery.config.max_page_size",
			},
			{
				Key:            "maxExportRecords",
				Type:           runtimecfg.TypeInt,
				Default:        def.MaxExportRecords,
				Min:            &minExp,
				Max:            &maxExp,
				HotReload:      true,
				DescriptionKey: "auditquery.config.max_export_records",
			},
			{
				Key:            "defaultWindowDays",
				Type:           runtimecfg.TypeInt,
				Default:        def.DefaultWindowDays,
				Min:            &minWin,
				Max:            &maxDefWin,
				HotReload:      true,
				DescriptionKey: "auditquery.config.default_window_days",
			},
			{
				Key:            "maxWindowDays",
				Type:           runtimecfg.TypeInt,
				Default:        def.MaxWindowDays,
				Min:            &minWin,
				Max:            &maxWin,
				HotReload:      true,
				DescriptionKey: "auditquery.config.max_window_days",
			},
		},
	}
}

// SIEMConfig holds hot-reloadable SIEM forwarding and hash-chain checkpoint settings.
type SIEMConfig struct {
	Enabled                 bool
	PollIntervalSeconds     int
	BatchSize               int
	MaxRetries              int
	S3FlushIntervalSeconds  int
	ChainCheckpointInterval int
}

type rawSIEMConfig struct {
	Enabled                 bool `json:"enabled"`
	PollIntervalSeconds     int  `json:"pollIntervalSeconds"`
	BatchSize               int  `json:"batchSize"`
	MaxRetries              int  `json:"maxRetries"`
	S3FlushIntervalSeconds  int  `json:"s3FlushIntervalSeconds"`
	ChainCheckpointInterval int  `json:"chainCheckpointInterval"`
}

// DefaultSIEMConfig returns safe defaults with background forwarding off until sinks are configured.
func DefaultSIEMConfig() SIEMConfig {
	return SIEMConfig{
		Enabled:                 false,
		PollIntervalSeconds:     10,
		BatchSize:               200,
		MaxRetries:              3,
		S3FlushIntervalSeconds:  300,
		ChainCheckpointInterval: 1000,
	}
}

// LoadSIEM overlays the persisted "audit.siem" runtimecfg namespace onto defaults.
func LoadSIEM(ctx context.Context, reader runtimecfg.Reader) SIEMConfig {
	def := DefaultSIEMConfig()
	rawDef := rawSIEMConfig{
		Enabled:                 def.Enabled,
		PollIntervalSeconds:     def.PollIntervalSeconds,
		BatchSize:               def.BatchSize,
		MaxRetries:              def.MaxRetries,
		S3FlushIntervalSeconds:  def.S3FlushIntervalSeconds,
		ChainCheckpointInterval: def.ChainCheckpointInterval,
	}
	loaded, _, err := runtimecfg.Load(ctx, reader, SIEMNamespace, rawDef)
	if err != nil {
		return def
	}
	out := SIEMConfig{
		Enabled:                 loaded.Enabled,
		PollIntervalSeconds:     loaded.PollIntervalSeconds,
		BatchSize:               loaded.BatchSize,
		MaxRetries:              loaded.MaxRetries,
		S3FlushIntervalSeconds:  loaded.S3FlushIntervalSeconds,
		ChainCheckpointInterval: loaded.ChainCheckpointInterval,
	}
	if out.PollIntervalSeconds < 2 || out.PollIntervalSeconds > 300 {
		out.PollIntervalSeconds = def.PollIntervalSeconds
	}
	if out.BatchSize < 10 || out.BatchSize > 500 {
		out.BatchSize = def.BatchSize
	}
	if out.MaxRetries < 0 || out.MaxRetries > 10 {
		out.MaxRetries = def.MaxRetries
	}
	if out.S3FlushIntervalSeconds < 30 || out.S3FlushIntervalSeconds > 3600 {
		out.S3FlushIntervalSeconds = def.S3FlushIntervalSeconds
	}
	if out.ChainCheckpointInterval < 100 || out.ChainCheckpointInterval > 100000 {
		out.ChainCheckpointInterval = def.ChainCheckpointInterval
	}
	return out
}

// SIEMSchemaSpec declares the runtimecfg.schemas@1 specification for namespace "audit.siem".
func SIEMSchemaSpec() runtimecfg.SchemaSpec {
	def := DefaultSIEMConfig()
	minPoll, maxPoll := 2.0, 300.0
	minBatch, maxBatch := 10.0, 500.0
	minRetry, maxRetry := 0.0, 10.0
	minS3, maxS3 := 30.0, 3600.0
	minCP, maxCP := 100.0, 100000.0
	return runtimecfg.SchemaSpec{
		Namespace: SIEMNamespace,
		Owner:     "domains.auditquery",
		Fields: []runtimecfg.FieldSpec{
			{Key: "enabled", Type: runtimecfg.TypeBool, Default: def.Enabled, HotReload: true},
			{Key: "pollIntervalSeconds", Type: runtimecfg.TypeInt, Default: def.PollIntervalSeconds, Min: &minPoll, Max: &maxPoll, HotReload: true},
			{Key: "batchSize", Type: runtimecfg.TypeInt, Default: def.BatchSize, Min: &minBatch, Max: &maxBatch, HotReload: true},
			{Key: "maxRetries", Type: runtimecfg.TypeInt, Default: def.MaxRetries, Min: &minRetry, Max: &maxRetry, HotReload: true},
			{Key: "s3FlushIntervalSeconds", Type: runtimecfg.TypeInt, Default: def.S3FlushIntervalSeconds, Min: &minS3, Max: &maxS3, HotReload: true},
			{Key: "chainCheckpointInterval", Type: runtimecfg.TypeInt, Default: def.ChainCheckpointInterval, Min: &minCP, Max: &maxCP, HotReload: true},
		},
	}
}

// ActivityPolicySchemaSpec declares hot-reloadable granular user activity recording controls ("audit.policy").
func ActivityPolicySchemaSpec() runtimecfg.SchemaSpec {
	minDedupe, maxDedupe := 0.0, 3600.0
	return runtimecfg.SchemaSpec{
		Namespace: PolicyNamespace,
		Owner:     "domains.auditquery",
		Fields: []runtimecfg.FieldSpec{
			{Key: "recordLoginSuccess", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "recordContentWrite", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "recordContentReadPreview", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
			{Key: "readDedupeSeconds", Type: runtimecfg.TypeInt, Default: 300, Min: &minDedupe, Max: &maxDedupe, HotReload: true},
			{Key: "recordDownloadAndExport", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "recordSearchAndAi", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
			{Key: "captureClientIp", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "captureUserAgent", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
		},
	}
}
