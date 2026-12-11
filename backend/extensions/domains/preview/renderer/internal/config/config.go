package config

import (
	"context"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "preview.renderer"

type Settings struct {
	Enabled                    bool
	WatermarkEnabled           bool
	ImageWatermarkEnabled      bool
	WatermarkTiled             bool
	WatermarkOnDownloadDefault bool
	WatermarkOpacity           float64
	WatermarkRotation          int
	WatermarkFontSize          int
	MaxPages               int
	ThumbnailMaxSize       int
	ExternalServiceURL     string
	ExternalServiceToken   string
	ExternalTimeoutSeconds int
	AllowedInternalCIDRs       []string
	EnableExternalFallback     bool
	PrewarmOnUpload            bool
	CJKFontPath                string
	FailClosedOnWatermarkError bool
	ArtifactRetentionDays      int
	ArtifactMaxBytes           int64
	ArtifactEvictIntervalHours int
}

type rawSettings struct {
	Enabled                    bool    `json:"enabled"`
	WatermarkEnabled           bool    `json:"watermarkEnabled"`
	ImageWatermarkEnabled      bool    `json:"imageWatermarkEnabled"`
	WatermarkTiled             bool    `json:"watermarkTiled"`
	WatermarkOnDownloadDefault bool    `json:"watermarkOnDownloadDefault"`
	WatermarkOpacity           float64 `json:"watermarkOpacity"`
	WatermarkRotation          int     `json:"watermarkRotation"`
	WatermarkFontSize          int     `json:"watermarkFontSize"`
	MaxPages                   int     `json:"maxPages"`
	ThumbnailMaxSize           int     `json:"thumbnailMaxSize"`
	ExternalServiceURL         string  `json:"externalServiceUrl"`
	ExternalServiceToken       string  `json:"externalServiceToken"`
	ExternalTimeoutSeconds     int     `json:"externalTimeoutSeconds"`
	AllowedInternalCIDRs       string  `json:"allowedInternalCidrs"`
	EnableExternalFallback     bool    `json:"enableExternalFallback"`
	PrewarmOnUpload            bool    `json:"prewarmOnUpload"`
	CJKFontPath                string  `json:"cjkFontPath"`
	FailClosedOnWatermarkError bool    `json:"failClosedOnWatermarkError"`
	ArtifactRetentionDays      int     `json:"artifactRetentionDays"`
	ArtifactMaxBytes           int64   `json:"artifactMaxBytes"`
	ArtifactEvictIntervalHours int     `json:"artifactEvictIntervalHours"`
}

func Defaults() Settings {
	return Settings{
		Enabled:                    true,
		WatermarkEnabled:           true,
		ImageWatermarkEnabled:      true,
		WatermarkTiled:             true,
		WatermarkOnDownloadDefault: false,
		WatermarkOpacity:           0.22,
		WatermarkRotation:          -30,
		WatermarkFontSize:          24,
		MaxPages:                   200,
		ThumbnailMaxSize:           320,
		ExternalTimeoutSeconds:     60,
		PrewarmOnUpload:            true,
		FailClosedOnWatermarkError: true,
		ArtifactRetentionDays:      30,
		ArtifactMaxBytes:           0,
		ArtifactEvictIntervalHours: 6,
	}
}

func Load(ctx context.Context, reader runtimecfg.Reader) Settings {
	d := Defaults()
	raw := rawSettings{
		Enabled:                    d.Enabled,
		WatermarkEnabled:           d.WatermarkEnabled,
		ImageWatermarkEnabled:      d.ImageWatermarkEnabled,
		WatermarkTiled:             d.WatermarkTiled,
		WatermarkOnDownloadDefault: d.WatermarkOnDownloadDefault,
		WatermarkOpacity:           d.WatermarkOpacity,
		WatermarkRotation:          d.WatermarkRotation,
		WatermarkFontSize:          d.WatermarkFontSize,
		MaxPages:                   d.MaxPages,
		ThumbnailMaxSize:           d.ThumbnailMaxSize,
		ExternalTimeoutSeconds:     d.ExternalTimeoutSeconds,
		PrewarmOnUpload:            d.PrewarmOnUpload,
		FailClosedOnWatermarkError: d.FailClosedOnWatermarkError,
		ArtifactRetentionDays:      d.ArtifactRetentionDays,
		ArtifactMaxBytes:           d.ArtifactMaxBytes,
		ArtifactEvictIntervalHours: d.ArtifactEvictIntervalHours,
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, Namespace, raw)
	out := Settings{
		Enabled:                    loaded.Enabled,
		WatermarkEnabled:           loaded.WatermarkEnabled,
		ImageWatermarkEnabled:      loaded.ImageWatermarkEnabled,
		WatermarkTiled:             loaded.WatermarkTiled,
		WatermarkOnDownloadDefault: loaded.WatermarkOnDownloadDefault,
		WatermarkOpacity:           loaded.WatermarkOpacity,
		WatermarkRotation:          loaded.WatermarkRotation,
		WatermarkFontSize:          loaded.WatermarkFontSize,
		MaxPages:                   loaded.MaxPages,
		ThumbnailMaxSize:           loaded.ThumbnailMaxSize,
		ExternalServiceURL:         strings.TrimRight(strings.TrimSpace(loaded.ExternalServiceURL), "/"),
		ExternalServiceToken:       strings.TrimSpace(loaded.ExternalServiceToken),
		ExternalTimeoutSeconds:     loaded.ExternalTimeoutSeconds,
		AllowedInternalCIDRs:       splitCSV(loaded.AllowedInternalCIDRs),
		EnableExternalFallback:     loaded.EnableExternalFallback,
		PrewarmOnUpload:            loaded.PrewarmOnUpload,
		CJKFontPath:                strings.TrimSpace(loaded.CJKFontPath),
		FailClosedOnWatermarkError: loaded.FailClosedOnWatermarkError,
		ArtifactRetentionDays:      loaded.ArtifactRetentionDays,
		ArtifactMaxBytes:           loaded.ArtifactMaxBytes,
		ArtifactEvictIntervalHours: loaded.ArtifactEvictIntervalHours,
	}
	if out.WatermarkOpacity <= 0 || out.WatermarkOpacity > 1 {
		out.WatermarkOpacity = d.WatermarkOpacity
	}
	if out.WatermarkFontSize < 8 || out.WatermarkFontSize > 96 {
		out.WatermarkFontSize = d.WatermarkFontSize
	}
	if out.MaxPages < 1 || out.MaxPages > 2000 {
		out.MaxPages = d.MaxPages
	}
	if out.ThumbnailMaxSize < 64 || out.ThumbnailMaxSize > 1024 {
		out.ThumbnailMaxSize = d.ThumbnailMaxSize
	}
	if out.ExternalTimeoutSeconds < 5 || out.ExternalTimeoutSeconds > 600 {
		out.ExternalTimeoutSeconds = d.ExternalTimeoutSeconds
	}
	if out.ArtifactRetentionDays < 1 || out.ArtifactRetentionDays > 365 {
		out.ArtifactRetentionDays = d.ArtifactRetentionDays
	}
	if out.ArtifactMaxBytes < 0 {
		out.ArtifactMaxBytes = 0
	}
	if out.ArtifactEvictIntervalHours < 1 || out.ArtifactEvictIntervalHours > 168 {
		out.ArtifactEvictIntervalHours = d.ArtifactEvictIntervalHours
	}
	return out
}

func ToConverterRuntimeSettings(s Settings) docpreview.RuntimeSettings {
	return docpreview.RuntimeSettings{
		ExternalServiceURL:     s.ExternalServiceURL,
		ExternalServiceToken:   s.ExternalServiceToken,
		ExternalTimeoutSeconds: s.ExternalTimeoutSeconds,
		AllowedInternalCIDRs:   s.AllowedInternalCIDRs,
		EnableExternalFallback: s.EnableExternalFallback,
		CJKFontPath:            s.CJKFontPath,
	}
}

func Schema() runtimecfg.SchemaSpec {
	minOpacity := 0.05
	maxOpacity := 1.0
	minRot := -90.0
	maxRot := 90.0
	minFont := 8.0
	maxFont := 96.0
	minPages := 1.0
	maxPages := 2000.0
	minThumb := 64.0
	maxThumb := 1024.0
	minTimeout := 5.0
	maxTimeout := 600.0
	minRetDays := 1.0
	maxRetDays := 365.0
	minMaxBytes := 0.0
	minEvictHrs := 1.0
	maxEvictHrs := 168.0
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.preview",
		Fields: []runtimecfg.FieldSpec{
			{Key: "enabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "watermarkEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "imageWatermarkEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "watermarkTiled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "watermarkOnDownloadDefault", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
			{Key: "watermarkOpacity", Type: runtimecfg.TypeFloat, Default: 0.22, Min: &minOpacity, Max: &maxOpacity, HotReload: true},
			{Key: "watermarkRotation", Type: runtimecfg.TypeInt, Default: -30, Min: &minRot, Max: &maxRot, HotReload: true},
			{Key: "watermarkFontSize", Type: runtimecfg.TypeInt, Default: 24, Min: &minFont, Max: &maxFont, HotReload: true},
			{Key: "maxPages", Type: runtimecfg.TypeInt, Default: 200, Min: &minPages, Max: &maxPages, HotReload: true},
			{Key: "thumbnailMaxSize", Type: runtimecfg.TypeInt, Default: 320, Min: &minThumb, Max: &maxThumb, HotReload: true},
			{Key: "externalServiceUrl", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "externalServiceToken", Type: runtimecfg.TypeString, Default: "", Sensitive: true, HotReload: true},
			{Key: "externalTimeoutSeconds", Type: runtimecfg.TypeInt, Default: 60, Min: &minTimeout, Max: &maxTimeout, HotReload: true},
			{Key: "allowedInternalCidrs", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "enableExternalFallback", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
			{Key: "prewarmOnUpload", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "cjkFontPath", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "failClosedOnWatermarkError", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "artifactRetentionDays", Type: runtimecfg.TypeInt, Default: 30, Min: &minRetDays, Max: &maxRetDays, HotReload: true},
			{Key: "artifactMaxBytes", Type: runtimecfg.TypeInt, Default: 0, Min: &minMaxBytes, HotReload: true},
			{Key: "artifactEvictIntervalHours", Type: runtimecfg.TypeInt, Default: 6, Min: &minEvictHrs, Max: &maxEvictHrs, HotReload: true},
		},
	}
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
