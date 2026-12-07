// Package policy defines dynamic runtime configuration defaults, schema, and loader
// for the "auditquery" runtimecfg namespace.
package policy

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const (
	Namespace = "auditquery"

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
