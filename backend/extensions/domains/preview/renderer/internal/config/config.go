package config

import (
	"context"
	"path"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "preview.renderer"

type Settings struct {
	Enabled                        bool
	WatermarkEnabled               bool
	WatermarkDeliveryMode          string
	ImageWatermarkEnabled          bool
	WatermarkTiled                 bool
	WatermarkOnDownloadDefault     bool
	WatermarkOpacity               float64
	WatermarkRotation              int
	WatermarkFontSize              int
	MaxPages                       int
	ThumbnailMaxSize               int
	ExternalServiceURL             string
	ExternalServiceToken           string
	ExternalTimeoutSeconds         int
	AllowedInternalCIDRs           []string
	EnableExternalFallback         bool
	PrewarmOnUpload                bool
	CJKFontPath                    string
	FailClosedOnWatermarkError     bool
	ArtifactRetentionDays          int
	ArtifactMaxBytes               int64
	ArtifactEvictIntervalHours     int
	PollTimeoutSeconds             int
	ZipPreviewMaxMB                int
	CSVPreviewMaxRows              int
	ConversionStrategy             string
	FailoverToBuiltin              bool
	MaxSourceSizeMB                int
	MaxConcurrentConversions       int
	LibreOfficeBinPath             string
	GotenbergAPIVersion            string
	GotenbergLandscapeSpreadsheets bool
	GotenbergSinglePageSheets      bool
	GotenbergNativeBookmarks       bool
	GotenbergPDFA                  string
	GotenbergImageMaxDPI           int
	GotenbergImageQuality          int
	RasterizerDriver               string
	RasterizerBinPath              string
	RasterizerEndpoint             string
	RasterizerToken                string
	RasterizerDPI                  int
	SecureRasterMode               string
	SecureRasterFallbackPolicy     string
	OfficeClientViewerMode         string
	OfficeClientMaxFileMB          int
	OfficeClientPrefer             bool
	DefaultSpreadsheetView         string
	DefaultPresentationView        string
	SpreadsheetMaxFileMB           int
	SpreadsheetMaxRowsPerSheet     int
	SpreadsheetMaxCols             int
	SpreadsheetPageSize            int
	HideHiddenSheetsOnPreviewOnly  bool
	HideFormulasOnPreviewOnly      bool
	EnabledFormats                 []string
	DisabledFormats                []string
	EmailBlockRemoteImages         bool
	CacheMaxAgeSeconds             int
	WatermarkedCacheMaxAgeSeconds  int
}

type rawSettings struct {
	Enabled                        bool    `json:"enabled"`
	WatermarkEnabled               bool    `json:"watermarkEnabled"`
	WatermarkDeliveryMode          string  `json:"watermarkDeliveryMode"`
	ImageWatermarkEnabled          bool    `json:"imageWatermarkEnabled"`
	WatermarkTiled                 bool    `json:"watermarkTiled"`
	WatermarkOnDownloadDefault     bool    `json:"watermarkOnDownloadDefault"`
	WatermarkOpacity               float64 `json:"watermarkOpacity"`
	WatermarkRotation              int     `json:"watermarkRotation"`
	WatermarkFontSize              int     `json:"watermarkFontSize"`
	MaxPages                       int     `json:"maxPages"`
	ThumbnailMaxSize               int     `json:"thumbnailMaxSize"`
	ExternalServiceURL             string  `json:"externalServiceUrl"`
	ExternalServiceToken           string  `json:"externalServiceToken"`
	ExternalTimeoutSeconds         int     `json:"externalTimeoutSeconds"`
	AllowedInternalCIDRs           string  `json:"allowedInternalCidrs"`
	EnableExternalFallback         bool    `json:"enableExternalFallback"`
	PrewarmOnUpload                bool    `json:"prewarmOnUpload"`
	CJKFontPath                    string  `json:"cjkFontPath"`
	FailClosedOnWatermarkError     bool    `json:"failClosedOnWatermarkError"`
	ArtifactRetentionDays          int     `json:"artifactRetentionDays"`
	ArtifactMaxBytes               int64   `json:"artifactMaxBytes"`
	ArtifactEvictIntervalHours     int     `json:"artifactEvictIntervalHours"`
	PollTimeoutSeconds             int     `json:"pollTimeoutSeconds"`
	ZipPreviewMaxMB                int     `json:"zipPreviewMaxMb"`
	CSVPreviewMaxRows              int     `json:"csvPreviewMaxRows"`
	ConversionStrategy             string  `json:"conversionStrategy"`
	FailoverToBuiltin              bool    `json:"failoverToBuiltin"`
	MaxSourceSizeMB                int     `json:"maxSourceSizeMb"`
	MaxConcurrentConversions       int     `json:"maxConcurrentConversions"`
	LibreOfficeBinPath             string  `json:"libreofficeBinPath"`
	GotenbergAPIVersion            string  `json:"gotenbergApiVersion"`
	GotenbergLandscapeSpreadsheets bool    `json:"gotenbergLandscapeSpreadsheets"`
	GotenbergSinglePageSheets      bool    `json:"gotenbergSinglePageSheets"`
	GotenbergNativeBookmarks       bool    `json:"gotenbergNativeBookmarks"`
	GotenbergPDFA                  string  `json:"gotenbergPdfa"`
	GotenbergImageMaxDPI           int     `json:"gotenbergImageMaxDpi"`
	GotenbergImageQuality          int     `json:"gotenbergImageQuality"`
	RasterizerDriver               string  `json:"rasterizerDriver"`
	RasterizerBinPath              string  `json:"rasterizerBinPath"`
	RasterizerEndpoint             string  `json:"rasterizerEndpoint"`
	RasterizerToken                string  `json:"rasterizerToken"`
	RasterizerDPI                  int     `json:"rasterizerDpi"`
	SecureRasterMode               string  `json:"secureRasterMode"`
	SecureRasterFallbackPolicy     string  `json:"secureRasterFallbackPolicy"`
	OfficeClientViewerMode         string  `json:"officeClientViewerMode"`
	OfficeClientMaxFileMB          int     `json:"officeClientMaxFileMb"`
	OfficeClientPrefer             bool    `json:"officeClientPrefer"`
	DefaultSpreadsheetView         string  `json:"defaultSpreadsheetView"`
	DefaultPresentationView        string  `json:"defaultPresentationView"`
	SpreadsheetMaxFileMB           int     `json:"spreadsheetMaxFileMb"`
	SpreadsheetMaxRowsPerSheet     int     `json:"spreadsheetMaxRowsPerSheet"`
	SpreadsheetMaxCols             int     `json:"spreadsheetMaxCols"`
	SpreadsheetPageSize            int     `json:"spreadsheetPageSize"`
	HideHiddenSheetsOnPreviewOnly  bool    `json:"hideHiddenSheetsOnPreviewOnly"`
	HideFormulasOnPreviewOnly      bool    `json:"hideFormulasOnPreviewOnly"`
	EnabledFormats                 string  `json:"enabledFormats"`
	DisabledFormats                string  `json:"disabledFormats"`
	EmailBlockRemoteImages         bool    `json:"emailBlockRemoteImages"`
	CacheMaxAgeSeconds             int     `json:"cacheMaxAgeSeconds"`
	WatermarkedCacheMaxAgeSeconds  int     `json:"watermarkedCacheMaxAgeSeconds"`
}

func Defaults() Settings {
	return Settings{
		Enabled:                        true,
		WatermarkEnabled:               true,
		WatermarkDeliveryMode:          docpreview.WatermarkDeliveryTiered,
		ImageWatermarkEnabled:          true,
		WatermarkTiled:                 true,
		WatermarkOnDownloadDefault:     false,
		WatermarkOpacity:               0.22,
		WatermarkRotation:              -30,
		WatermarkFontSize:              24,
		MaxPages:                       200,
		ThumbnailMaxSize:               320,
		ExternalTimeoutSeconds:         60,
		PrewarmOnUpload:                true,
		FailClosedOnWatermarkError:     true,
		ArtifactRetentionDays:          30,
		ArtifactMaxBytes:               0,
		ArtifactEvictIntervalHours:     6,
		PollTimeoutSeconds:             120,
		ZipPreviewMaxMB:                50,
		CSVPreviewMaxRows:              500,
		ConversionStrategy:             docpreview.StrategyExternalPreferred,
		FailoverToBuiltin:              true,
		MaxSourceSizeMB:                64,
		MaxConcurrentConversions:       4,
		GotenbergAPIVersion:            "auto",
		GotenbergLandscapeSpreadsheets: true,
		GotenbergSinglePageSheets:      false,
		GotenbergNativeBookmarks:       true,
		GotenbergPDFA:                  "",
		GotenbergImageMaxDPI:           150,
		GotenbergImageQuality:          85,
		RasterizerDriver:               docpreview.RasterDriverDisabled,
		RasterizerDPI:                  144,
		SecureRasterMode:               docpreview.SecureRasterOff,
		SecureRasterFallbackPolicy:     docpreview.SecureRasterFallbackPDF,
		OfficeClientViewerMode:         docpreview.ClientViewerDownloadAllowedOnly,
		OfficeClientMaxFileMB:          25,
		OfficeClientPrefer:             false,
		DefaultSpreadsheetView:         "grid",
		DefaultPresentationView:        "slides",
		SpreadsheetMaxFileMB:           30,
		SpreadsheetMaxRowsPerSheet:     10000,
		SpreadsheetMaxCols:             200,
		SpreadsheetPageSize:            200,
		HideHiddenSheetsOnPreviewOnly:  true,
		HideFormulasOnPreviewOnly:      true,
		EmailBlockRemoteImages:         true,
		CacheMaxAgeSeconds:             300,
		WatermarkedCacheMaxAgeSeconds:  120,
	}
}

func (s Settings) MaxSourceBytes() int64 {
	mb := s.MaxSourceSizeMB
	if mb <= 0 {
		mb = Defaults().MaxSourceSizeMB
	}
	return int64(mb) << 20
}

func (s Settings) SpreadsheetMaxBytes() int64 {
	mb := s.SpreadsheetMaxFileMB
	if mb <= 0 {
		mb = Defaults().SpreadsheetMaxFileMB
	}
	return int64(mb) << 20
}

// IsFormatAllowed evaluates configured enabledFormats (allowlist) and disabledFormats (denylist)
// against a filename or dot/dotless extension.
func (s Settings) IsFormatAllowed(filenameOrExt string) bool {
	ext := normalizeExt(filenameOrExt)
	if ext == "" {
		return true
	}
	if len(s.DisabledFormats) > 0 && slices.Contains(s.DisabledFormats, ext) {
		return false
	}
	if len(s.EnabledFormats) > 0 && !slices.Contains(s.EnabledFormats, ext) {
		return false
	}
	return true
}

func normalizeExt(raw string) string {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return ""
	}
	if strings.ContainsAny(trimmed, "/\\") || strings.Contains(trimmed, ".") {
		if ext := path.Ext(trimmed); ext != "" {
			return strings.TrimPrefix(ext, ".")
		}
	}
	return strings.TrimPrefix(trimmed, ".")
}

func Load(ctx context.Context, reader runtimecfg.Reader) Settings {
	d := Defaults()
	raw := rawSettings{
		Enabled:                        d.Enabled,
		WatermarkEnabled:               d.WatermarkEnabled,
		WatermarkDeliveryMode:          d.WatermarkDeliveryMode,
		ImageWatermarkEnabled:          d.ImageWatermarkEnabled,
		WatermarkTiled:                 d.WatermarkTiled,
		WatermarkOnDownloadDefault:     d.WatermarkOnDownloadDefault,
		WatermarkOpacity:               d.WatermarkOpacity,
		WatermarkRotation:              d.WatermarkRotation,
		WatermarkFontSize:              d.WatermarkFontSize,
		MaxPages:                       d.MaxPages,
		ThumbnailMaxSize:               d.ThumbnailMaxSize,
		ExternalTimeoutSeconds:         d.ExternalTimeoutSeconds,
		PrewarmOnUpload:                d.PrewarmOnUpload,
		FailClosedOnWatermarkError:     d.FailClosedOnWatermarkError,
		ArtifactRetentionDays:          d.ArtifactRetentionDays,
		ArtifactMaxBytes:               d.ArtifactMaxBytes,
		ArtifactEvictIntervalHours:     d.ArtifactEvictIntervalHours,
		PollTimeoutSeconds:             d.PollTimeoutSeconds,
		ZipPreviewMaxMB:                d.ZipPreviewMaxMB,
		CSVPreviewMaxRows:              d.CSVPreviewMaxRows,
		ConversionStrategy:             d.ConversionStrategy,
		FailoverToBuiltin:              d.FailoverToBuiltin,
		MaxSourceSizeMB:                d.MaxSourceSizeMB,
		MaxConcurrentConversions:       d.MaxConcurrentConversions,
		LibreOfficeBinPath:             d.LibreOfficeBinPath,
		GotenbergAPIVersion:            d.GotenbergAPIVersion,
		GotenbergLandscapeSpreadsheets: d.GotenbergLandscapeSpreadsheets,
		GotenbergSinglePageSheets:      d.GotenbergSinglePageSheets,
		GotenbergNativeBookmarks:       d.GotenbergNativeBookmarks,
		GotenbergPDFA:                  d.GotenbergPDFA,
		GotenbergImageMaxDPI:           d.GotenbergImageMaxDPI,
		GotenbergImageQuality:          d.GotenbergImageQuality,
		RasterizerDriver:               d.RasterizerDriver,
		RasterizerBinPath:              d.RasterizerBinPath,
		RasterizerEndpoint:             d.RasterizerEndpoint,
		RasterizerToken:                d.RasterizerToken,
		RasterizerDPI:                  d.RasterizerDPI,
		SecureRasterMode:               d.SecureRasterMode,
		SecureRasterFallbackPolicy:     d.SecureRasterFallbackPolicy,
		OfficeClientViewerMode:         d.OfficeClientViewerMode,
		OfficeClientMaxFileMB:          d.OfficeClientMaxFileMB,
		OfficeClientPrefer:             d.OfficeClientPrefer,
		DefaultSpreadsheetView:         d.DefaultSpreadsheetView,
		DefaultPresentationView:        d.DefaultPresentationView,
		SpreadsheetMaxFileMB:           d.SpreadsheetMaxFileMB,
		SpreadsheetMaxRowsPerSheet:     d.SpreadsheetMaxRowsPerSheet,
		SpreadsheetMaxCols:             d.SpreadsheetMaxCols,
		SpreadsheetPageSize:            d.SpreadsheetPageSize,
		HideHiddenSheetsOnPreviewOnly:  d.HideHiddenSheetsOnPreviewOnly,
		HideFormulasOnPreviewOnly:      d.HideFormulasOnPreviewOnly,
		EmailBlockRemoteImages:         d.EmailBlockRemoteImages,
		CacheMaxAgeSeconds:             d.CacheMaxAgeSeconds,
		WatermarkedCacheMaxAgeSeconds:  d.WatermarkedCacheMaxAgeSeconds,
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, Namespace, raw)
	out := Settings{
		Enabled:                        loaded.Enabled,
		WatermarkEnabled:               loaded.WatermarkEnabled,
		WatermarkDeliveryMode:          strings.ToLower(strings.TrimSpace(loaded.WatermarkDeliveryMode)),
		ImageWatermarkEnabled:          loaded.ImageWatermarkEnabled,
		WatermarkTiled:                 loaded.WatermarkTiled,
		WatermarkOnDownloadDefault:     loaded.WatermarkOnDownloadDefault,
		WatermarkOpacity:               loaded.WatermarkOpacity,
		WatermarkRotation:              loaded.WatermarkRotation,
		WatermarkFontSize:              loaded.WatermarkFontSize,
		MaxPages:                       loaded.MaxPages,
		ThumbnailMaxSize:               loaded.ThumbnailMaxSize,
		ExternalServiceURL:             strings.TrimRight(strings.TrimSpace(loaded.ExternalServiceURL), "/"),
		ExternalServiceToken:           strings.TrimSpace(loaded.ExternalServiceToken),
		ExternalTimeoutSeconds:         loaded.ExternalTimeoutSeconds,
		AllowedInternalCIDRs:           splitCSV(loaded.AllowedInternalCIDRs),
		EnableExternalFallback:         loaded.EnableExternalFallback,
		PrewarmOnUpload:                loaded.PrewarmOnUpload,
		CJKFontPath:                    strings.TrimSpace(loaded.CJKFontPath),
		FailClosedOnWatermarkError:     loaded.FailClosedOnWatermarkError,
		ArtifactRetentionDays:          loaded.ArtifactRetentionDays,
		ArtifactMaxBytes:               loaded.ArtifactMaxBytes,
		ArtifactEvictIntervalHours:     loaded.ArtifactEvictIntervalHours,
		PollTimeoutSeconds:             loaded.PollTimeoutSeconds,
		ZipPreviewMaxMB:                loaded.ZipPreviewMaxMB,
		CSVPreviewMaxRows:              loaded.CSVPreviewMaxRows,
		ConversionStrategy:             strings.ToLower(strings.TrimSpace(loaded.ConversionStrategy)),
		FailoverToBuiltin:              loaded.FailoverToBuiltin,
		MaxSourceSizeMB:                loaded.MaxSourceSizeMB,
		MaxConcurrentConversions:       loaded.MaxConcurrentConversions,
		LibreOfficeBinPath:             strings.TrimSpace(loaded.LibreOfficeBinPath),
		GotenbergAPIVersion:            strings.ToLower(strings.TrimSpace(loaded.GotenbergAPIVersion)),
		GotenbergLandscapeSpreadsheets: loaded.GotenbergLandscapeSpreadsheets,
		GotenbergSinglePageSheets:      loaded.GotenbergSinglePageSheets,
		GotenbergNativeBookmarks:       loaded.GotenbergNativeBookmarks,
		GotenbergPDFA:                  strings.TrimSpace(loaded.GotenbergPDFA),
		GotenbergImageMaxDPI:           loaded.GotenbergImageMaxDPI,
		GotenbergImageQuality:          loaded.GotenbergImageQuality,
		RasterizerDriver:               strings.ToLower(strings.TrimSpace(loaded.RasterizerDriver)),
		RasterizerBinPath:              strings.TrimSpace(loaded.RasterizerBinPath),
		RasterizerEndpoint:             strings.TrimRight(strings.TrimSpace(loaded.RasterizerEndpoint), "/"),
		RasterizerToken:                strings.TrimSpace(loaded.RasterizerToken),
		RasterizerDPI:                  loaded.RasterizerDPI,
		SecureRasterMode:               strings.ToLower(strings.TrimSpace(loaded.SecureRasterMode)),
		SecureRasterFallbackPolicy:     strings.ToLower(strings.TrimSpace(loaded.SecureRasterFallbackPolicy)),
		OfficeClientViewerMode:         strings.ToLower(strings.TrimSpace(loaded.OfficeClientViewerMode)),
		OfficeClientMaxFileMB:          loaded.OfficeClientMaxFileMB,
		OfficeClientPrefer:             loaded.OfficeClientPrefer,
		DefaultSpreadsheetView:         strings.ToLower(strings.TrimSpace(loaded.DefaultSpreadsheetView)),
		DefaultPresentationView:        strings.ToLower(strings.TrimSpace(loaded.DefaultPresentationView)),
		SpreadsheetMaxFileMB:           loaded.SpreadsheetMaxFileMB,
		SpreadsheetMaxRowsPerSheet:     loaded.SpreadsheetMaxRowsPerSheet,
		SpreadsheetMaxCols:             loaded.SpreadsheetMaxCols,
		SpreadsheetPageSize:            loaded.SpreadsheetPageSize,
		HideHiddenSheetsOnPreviewOnly:  loaded.HideHiddenSheetsOnPreviewOnly,
		HideFormulasOnPreviewOnly:      loaded.HideFormulasOnPreviewOnly,
		EnabledFormats:                 splitFormats(loaded.EnabledFormats),
		DisabledFormats:                splitFormats(loaded.DisabledFormats),
		EmailBlockRemoteImages:         loaded.EmailBlockRemoteImages,
		CacheMaxAgeSeconds:             loaded.CacheMaxAgeSeconds,
		WatermarkedCacheMaxAgeSeconds:  loaded.WatermarkedCacheMaxAgeSeconds,
	}
	if out.WatermarkOpacity <= 0 || out.WatermarkOpacity > 1 {
		out.WatermarkOpacity = d.WatermarkOpacity
	}
	switch out.WatermarkDeliveryMode {
	case docpreview.WatermarkDeliveryTiered, docpreview.WatermarkDeliveryServerAlways:
	default:
		out.WatermarkDeliveryMode = d.WatermarkDeliveryMode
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
	if out.PollTimeoutSeconds < 10 || out.PollTimeoutSeconds > 600 {
		out.PollTimeoutSeconds = d.PollTimeoutSeconds
	}
	if out.ZipPreviewMaxMB < 1 || out.ZipPreviewMaxMB > 500 {
		out.ZipPreviewMaxMB = d.ZipPreviewMaxMB
	}
	if out.CSVPreviewMaxRows < 50 || out.CSVPreviewMaxRows > 5000 {
		out.CSVPreviewMaxRows = d.CSVPreviewMaxRows
	}
	switch out.ConversionStrategy {
	case docpreview.StrategyExternalPreferred, docpreview.StrategyExternalRequired,
		docpreview.StrategyLibreOfficeCLI, docpreview.StrategyBuiltinOnly,
		docpreview.StrategyClientOnly:
	default:
		out.ConversionStrategy = d.ConversionStrategy
	}
	if out.MaxSourceSizeMB < 1 || out.MaxSourceSizeMB > 512 {
		out.MaxSourceSizeMB = d.MaxSourceSizeMB
	}
	if out.MaxConcurrentConversions < 1 || out.MaxConcurrentConversions > 32 {
		out.MaxConcurrentConversions = d.MaxConcurrentConversions
	}
	switch out.GotenbergAPIVersion {
	case "auto", "v8", "v9":
	default:
		out.GotenbergAPIVersion = d.GotenbergAPIVersion
	}
	switch out.GotenbergPDFA {
	case "", "PDF/A-1b", "PDF/A-2b", "PDF/A-3b":
	default:
		out.GotenbergPDFA = d.GotenbergPDFA
	}
	if out.GotenbergImageMaxDPI < 0 || out.GotenbergImageMaxDPI > 600 {
		out.GotenbergImageMaxDPI = d.GotenbergImageMaxDPI
	}
	if out.GotenbergImageQuality < 0 || out.GotenbergImageQuality > 100 {
		out.GotenbergImageQuality = d.GotenbergImageQuality
	}
	switch out.RasterizerDriver {
	case docpreview.RasterDriverDisabled, docpreview.RasterDriverPDFToPPMCLI,
		docpreview.RasterDriverMuToolCLI, docpreview.RasterDriverHTTP:
	default:
		out.RasterizerDriver = d.RasterizerDriver
	}
	if out.RasterizerDPI < 72 || out.RasterizerDPI > 300 {
		out.RasterizerDPI = d.RasterizerDPI
	}
	switch out.SecureRasterMode {
	case docpreview.SecureRasterOff, docpreview.SecureRasterSensitivityDriven,
		docpreview.SecureRasterPreviewOnly, docpreview.SecureRasterAlways:
	default:
		out.SecureRasterMode = d.SecureRasterMode
	}
	switch out.SecureRasterFallbackPolicy {
	case docpreview.SecureRasterFallbackPDF, docpreview.SecureRasterFallbackFailClosed:
	default:
		out.SecureRasterFallbackPolicy = d.SecureRasterFallbackPolicy
	}
	switch out.OfficeClientViewerMode {
	case docpreview.ClientViewerDisabled, docpreview.ClientViewerDownloadAllowedOnly,
		docpreview.ClientViewerAlwaysWithOverlay:
	default:
		out.OfficeClientViewerMode = d.OfficeClientViewerMode
	}
	if out.OfficeClientMaxFileMB < 1 || out.OfficeClientMaxFileMB > 100 {
		out.OfficeClientMaxFileMB = d.OfficeClientMaxFileMB
	}
	if out.DefaultSpreadsheetView != "grid" && out.DefaultSpreadsheetView != "pdf" {
		out.DefaultSpreadsheetView = d.DefaultSpreadsheetView
	}
	if out.DefaultPresentationView != "slides" && out.DefaultPresentationView != "pdf" {
		out.DefaultPresentationView = d.DefaultPresentationView
	}
	if out.SpreadsheetMaxFileMB < 1 || out.SpreadsheetMaxFileMB > 200 {
		out.SpreadsheetMaxFileMB = d.SpreadsheetMaxFileMB
	}
	if out.SpreadsheetMaxRowsPerSheet < 100 || out.SpreadsheetMaxRowsPerSheet > 100000 {
		out.SpreadsheetMaxRowsPerSheet = d.SpreadsheetMaxRowsPerSheet
	}
	if out.SpreadsheetMaxCols < 10 || out.SpreadsheetMaxCols > 500 {
		out.SpreadsheetMaxCols = d.SpreadsheetMaxCols
	}
	if out.SpreadsheetPageSize < 50 || out.SpreadsheetPageSize > 1000 {
		out.SpreadsheetPageSize = d.SpreadsheetPageSize
	}
	if out.CacheMaxAgeSeconds < 0 || out.CacheMaxAgeSeconds > 86400 {
		out.CacheMaxAgeSeconds = d.CacheMaxAgeSeconds
	}
	if out.WatermarkedCacheMaxAgeSeconds < 0 || out.WatermarkedCacheMaxAgeSeconds > 3600 {
		out.WatermarkedCacheMaxAgeSeconds = d.WatermarkedCacheMaxAgeSeconds
	}
	return out
}

func ToConverterRuntimeSettings(s Settings) docpreview.RuntimeSettings {
	return docpreview.RuntimeSettings{
		ExternalServiceURL:             s.ExternalServiceURL,
		ExternalServiceToken:           s.ExternalServiceToken,
		ExternalTimeoutSeconds:         s.ExternalTimeoutSeconds,
		AllowedInternalCIDRs:           s.AllowedInternalCIDRs,
		EnableExternalFallback:         s.EnableExternalFallback,
		CJKFontPath:                    s.CJKFontPath,
		ConversionStrategy:             s.ConversionStrategy,
		FailoverToBuiltin:              s.FailoverToBuiltin,
		MaxSourceSizeMB:                s.MaxSourceSizeMB,
		MaxConcurrentConversions:       s.MaxConcurrentConversions,
		LibreOfficeBinPath:             s.LibreOfficeBinPath,
		GotenbergAPIVersion:            s.GotenbergAPIVersion,
		GotenbergLandscapeSpreadsheets: s.GotenbergLandscapeSpreadsheets,
		GotenbergSinglePageSheets:      s.GotenbergSinglePageSheets,
		GotenbergNativeBookmarks:       s.GotenbergNativeBookmarks,
		GotenbergPDFA:                  s.GotenbergPDFA,
		GotenbergImageMaxDPI:           s.GotenbergImageMaxDPI,
		GotenbergImageQuality:          s.GotenbergImageQuality,
		RasterizerDriver:               s.RasterizerDriver,
		RasterizerBinPath:              s.RasterizerBinPath,
		RasterizerEndpoint:             s.RasterizerEndpoint,
		RasterizerToken:                s.RasterizerToken,
		RasterizerDPI:                  s.RasterizerDPI,
		EnabledFormats:                 s.EnabledFormats,
		DisabledFormats:                s.DisabledFormats,
	}
}

func (s Settings) RenderProfileHash() string {
	return ToConverterRuntimeSettings(s).RenderProfileHash()
}

func ptr(v float64) *float64 { return &v }

func Schema() runtimecfg.SchemaSpec {
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.preview",
		Fields: []runtimecfg.FieldSpec{
			{Key: "enabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "watermarkEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{
				Key:            "watermarkDeliveryMode",
				Type:           runtimecfg.TypeString,
				Default:        docpreview.WatermarkDeliveryTiered,
				Enum:           []string{docpreview.WatermarkDeliveryTiered, docpreview.WatermarkDeliveryServerAlways},
				HotReload:      true,
				DescriptionKey: "renderer.cfg_watermark_delivery_mode",
			},
			{Key: "imageWatermarkEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "watermarkTiled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "watermarkOnDownloadDefault", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
			{Key: "watermarkOpacity", Type: runtimecfg.TypeFloat, Default: 0.22, Min: ptr(0.05), Max: ptr(1.0), HotReload: true},
			{Key: "watermarkRotation", Type: runtimecfg.TypeInt, Default: -30, Min: ptr(-90), Max: ptr(90), HotReload: true},
			{Key: "watermarkFontSize", Type: runtimecfg.TypeInt, Default: 24, Min: ptr(8), Max: ptr(96), HotReload: true},
			{Key: "maxPages", Type: runtimecfg.TypeInt, Default: 200, Min: ptr(1), Max: ptr(2000), HotReload: true},
			{Key: "thumbnailMaxSize", Type: runtimecfg.TypeInt, Default: 320, Min: ptr(64), Max: ptr(1024), HotReload: true},
			{Key: "externalServiceUrl", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "externalServiceToken", Type: runtimecfg.TypeString, Default: "", Sensitive: true, HotReload: true},
			{Key: "externalTimeoutSeconds", Type: runtimecfg.TypeInt, Default: 60, Min: ptr(5), Max: ptr(600), HotReload: true},
			{Key: "allowedInternalCidrs", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "enableExternalFallback", Type: runtimecfg.TypeBool, Default: false, HotReload: true},
			{Key: "prewarmOnUpload", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "cjkFontPath", Type: runtimecfg.TypeString, Default: "", HotReload: true},
			{Key: "failClosedOnWatermarkError", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "artifactRetentionDays", Type: runtimecfg.TypeInt, Default: 30, Min: ptr(1), Max: ptr(365), HotReload: true},
			{Key: "artifactMaxBytes", Type: runtimecfg.TypeInt, Default: 0, Min: ptr(0), HotReload: true},
			{Key: "artifactEvictIntervalHours", Type: runtimecfg.TypeInt, Default: 6, Min: ptr(1), Max: ptr(168), HotReload: true},
			{Key: "pollTimeoutSeconds", Type: runtimecfg.TypeInt, Default: 120, Min: ptr(10), Max: ptr(600), HotReload: true, DescriptionKey: "renderer.cfg_poll_timeout_seconds"},
			{Key: "zipPreviewMaxMb", Type: runtimecfg.TypeInt, Default: 50, Min: ptr(1), Max: ptr(500), HotReload: true, DescriptionKey: "renderer.cfg_zip_preview_max_mb"},
			{Key: "csvPreviewMaxRows", Type: runtimecfg.TypeInt, Default: 500, Min: ptr(50), Max: ptr(5000), HotReload: true, DescriptionKey: "renderer.cfg_csv_preview_max_rows"},
			{
				Key:            "conversionStrategy",
				Type:           runtimecfg.TypeString,
				Default:        docpreview.StrategyExternalPreferred,
				Enum:           []string{docpreview.StrategyExternalPreferred, docpreview.StrategyExternalRequired, docpreview.StrategyLibreOfficeCLI, docpreview.StrategyBuiltinOnly, docpreview.StrategyClientOnly},
				HotReload:      true,
				DescriptionKey: "renderer.cfg_conversion_strategy",
			},
			{Key: "failoverToBuiltin", Type: runtimecfg.TypeBool, Default: true, HotReload: true, DescriptionKey: "renderer.cfg_failover_to_builtin"},
			{Key: "maxSourceSizeMb", Type: runtimecfg.TypeInt, Default: 64, Min: ptr(1), Max: ptr(512), HotReload: true, DescriptionKey: "renderer.cfg_max_source_size_mb"},
			{Key: "maxConcurrentConversions", Type: runtimecfg.TypeInt, Default: 4, Min: ptr(1), Max: ptr(32), HotReload: true, DescriptionKey: "renderer.cfg_max_concurrent_conversions"},
			{Key: "libreofficeBinPath", Type: runtimecfg.TypeString, Default: "", HotReload: true, DescriptionKey: "renderer.cfg_libreoffice_bin_path"},
			{
				Key:            "gotenbergApiVersion",
				Type:           runtimecfg.TypeString,
				Default:        "auto",
				Enum:           []string{"auto", "v8", "v9"},
				HotReload:      true,
				DescriptionKey: "renderer.cfg_gotenberg_api_version",
			},
			{Key: "gotenbergLandscapeSpreadsheets", Type: runtimecfg.TypeBool, Default: true, HotReload: true, DescriptionKey: "renderer.cfg_gotenberg_landscape_spreadsheets"},
			{Key: "gotenbergSinglePageSheets", Type: runtimecfg.TypeBool, Default: false, HotReload: true, DescriptionKey: "renderer.cfg_gotenberg_single_page_sheets"},
			{Key: "gotenbergNativeBookmarks", Type: runtimecfg.TypeBool, Default: true, HotReload: true, DescriptionKey: "renderer.cfg_gotenberg_native_bookmarks"},
			{
				Key:            "gotenbergPdfa",
				Type:           runtimecfg.TypeString,
				Default:        "",
				Enum:           []string{"", "PDF/A-1b", "PDF/A-2b", "PDF/A-3b"},
				HotReload:      true,
				DescriptionKey: "renderer.cfg_gotenberg_pdfa",
			},
			{Key: "gotenbergImageMaxDpi", Type: runtimecfg.TypeInt, Default: 150, Min: ptr(0), Max: ptr(600), HotReload: true, DescriptionKey: "renderer.cfg_gotenberg_image_max_dpi"},
			{Key: "gotenbergImageQuality", Type: runtimecfg.TypeInt, Default: 85, Min: ptr(0), Max: ptr(100), HotReload: true, DescriptionKey: "renderer.cfg_gotenberg_image_quality"},
			{
				Key:            "rasterizerDriver",
				Type:           runtimecfg.TypeString,
				Default:        docpreview.RasterDriverDisabled,
				Enum:           []string{docpreview.RasterDriverDisabled, docpreview.RasterDriverPDFToPPMCLI, docpreview.RasterDriverMuToolCLI, docpreview.RasterDriverHTTP},
				HotReload:      true,
				DescriptionKey: "renderer.cfg_rasterizer_driver",
			},
			{Key: "rasterizerBinPath", Type: runtimecfg.TypeString, Default: "", HotReload: true, DescriptionKey: "renderer.cfg_rasterizer_bin_path"},
			{Key: "rasterizerEndpoint", Type: runtimecfg.TypeString, Default: "", HotReload: true, DescriptionKey: "renderer.cfg_rasterizer_endpoint"},
			{Key: "rasterizerToken", Type: runtimecfg.TypeString, Default: "", Sensitive: true, HotReload: true, DescriptionKey: "renderer.cfg_rasterizer_token"},
			{Key: "rasterizerDpi", Type: runtimecfg.TypeInt, Default: 144, Min: ptr(72), Max: ptr(300), HotReload: true, DescriptionKey: "renderer.cfg_rasterizer_dpi"},
			{
				Key:            "secureRasterMode",
				Type:           runtimecfg.TypeString,
				Default:        docpreview.SecureRasterOff,
				Enum:           []string{docpreview.SecureRasterOff, docpreview.SecureRasterSensitivityDriven, docpreview.SecureRasterPreviewOnly, docpreview.SecureRasterAlways},
				HotReload:      true,
				DescriptionKey: "renderer.cfg_secure_raster_mode",
			},
			{
				Key:            "secureRasterFallbackPolicy",
				Type:           runtimecfg.TypeString,
				Default:        docpreview.SecureRasterFallbackPDF,
				Enum:           []string{docpreview.SecureRasterFallbackPDF, docpreview.SecureRasterFallbackFailClosed},
				HotReload:      true,
				DescriptionKey: "renderer.cfg_secure_raster_fallback_policy",
			},
			{
				Key:            "officeClientViewerMode",
				Type:           runtimecfg.TypeString,
				Default:        docpreview.ClientViewerDownloadAllowedOnly,
				Enum:           []string{docpreview.ClientViewerDisabled, docpreview.ClientViewerDownloadAllowedOnly, docpreview.ClientViewerAlwaysWithOverlay},
				HotReload:      true,
				DescriptionKey: "renderer.cfg_office_client_viewer_mode",
			},
			{Key: "officeClientMaxFileMb", Type: runtimecfg.TypeInt, Default: 25, Min: ptr(1), Max: ptr(100), HotReload: true, DescriptionKey: "renderer.cfg_office_client_max_file_mb"},
			{Key: "officeClientPrefer", Type: runtimecfg.TypeBool, Default: false, HotReload: true, DescriptionKey: "renderer.cfg_office_client_prefer"},
			{
				Key:            "defaultSpreadsheetView",
				Type:           runtimecfg.TypeString,
				Default:        "grid",
				Enum:           []string{"grid", "pdf"},
				HotReload:      true,
				DescriptionKey: "renderer.cfg_default_spreadsheet_view",
			},
			{
				Key:            "defaultPresentationView",
				Type:           runtimecfg.TypeString,
				Default:        "slides",
				Enum:           []string{"slides", "pdf"},
				HotReload:      true,
				DescriptionKey: "renderer.cfg_default_presentation_view",
			},
			{Key: "spreadsheetMaxFileMb", Type: runtimecfg.TypeInt, Default: 30, Min: ptr(1), Max: ptr(200), HotReload: true, DescriptionKey: "renderer.cfg_spreadsheet_max_file_mb"},
			{Key: "spreadsheetMaxRowsPerSheet", Type: runtimecfg.TypeInt, Default: 10000, Min: ptr(100), Max: ptr(100000), HotReload: true, DescriptionKey: "renderer.cfg_spreadsheet_max_rows_per_sheet"},
			{Key: "spreadsheetMaxCols", Type: runtimecfg.TypeInt, Default: 200, Min: ptr(10), Max: ptr(500), HotReload: true, DescriptionKey: "renderer.cfg_spreadsheet_max_cols"},
			{Key: "spreadsheetPageSize", Type: runtimecfg.TypeInt, Default: 200, Min: ptr(50), Max: ptr(1000), HotReload: true, DescriptionKey: "renderer.cfg_spreadsheet_page_size"},
			{Key: "hideHiddenSheetsOnPreviewOnly", Type: runtimecfg.TypeBool, Default: true, HotReload: true, DescriptionKey: "renderer.cfg_hide_hidden_sheets_on_preview_only"},
			{Key: "hideFormulasOnPreviewOnly", Type: runtimecfg.TypeBool, Default: true, HotReload: true, DescriptionKey: "renderer.cfg_hide_formulas_on_preview_only"},
			{Key: "enabledFormats", Type: runtimecfg.TypeString, Default: "", HotReload: true, DescriptionKey: "renderer.cfg_enabled_formats"},
			{Key: "disabledFormats", Type: runtimecfg.TypeString, Default: "", HotReload: true, DescriptionKey: "renderer.cfg_disabled_formats"},
			{Key: "emailBlockRemoteImages", Type: runtimecfg.TypeBool, Default: true, HotReload: true, DescriptionKey: "renderer.cfg_email_block_remote_images"},
			{Key: "cacheMaxAgeSeconds", Type: runtimecfg.TypeInt, Default: 300, Min: ptr(0), Max: ptr(86400), HotReload: true, DescriptionKey: "renderer.cfg_cache_max_age_seconds"},
			{Key: "watermarkedCacheMaxAgeSeconds", Type: runtimecfg.TypeInt, Default: 120, Min: ptr(0), Max: ptr(3600), HotReload: true, DescriptionKey: "renderer.cfg_watermarked_cache_max_age_seconds"},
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

func splitFormats(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		ext := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(p), "."))
		if ext != "" && !slices.Contains(out, ext) {
			out = append(out, ext)
		}
	}
	return out
}
