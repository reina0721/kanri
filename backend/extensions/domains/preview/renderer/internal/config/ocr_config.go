package config

import (
	"context"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const OCRNamespace = "preview.ocr"

type OCRSettings struct {
	Enabled                 bool
	Driver                  string
	Endpoint                string
	APIToken                string
	HTTPFormat              string
	AcceptsPDF              bool
	TesseractBin            string
	Languages               string
	TimeoutSeconds          int
	MaxFileSizeMB           int
	MaxPages                int
	MinTextCharsForFallback int
	AllowedInternalCIDRs    []string
	AutoIndexImages         bool
	AutoFallbackScannedPDF  bool
}

type rawOCRSettings struct {
	Enabled                 bool     `json:"enabled"`
	Driver                  string   `json:"driver"`
	Endpoint                string   `json:"endpoint"`
	APIToken                string   `json:"apiToken"`
	HTTPFormat              string   `json:"httpFormat"`
	AcceptsPDF              bool     `json:"acceptsPdf"`
	TesseractBin            string   `json:"tesseractBin"`
	Languages               string   `json:"languages"`
	TimeoutSeconds          int      `json:"timeoutSeconds"`
	MaxFileSizeMB           int      `json:"maxFileSizeMb"`
	MaxPages                int      `json:"maxPages"`
	MinTextCharsForFallback int      `json:"minTextCharsForFallback"`
	AllowedInternalCIDRs    []string `json:"allowedInternalCidrs"`
	AutoIndexImages         bool     `json:"autoIndexImages"`
	AutoFallbackScannedPDF  bool     `json:"autoFallbackScannedPdf"`
}

func OCRDefaults() OCRSettings {
	return OCRSettings{
		Enabled:                 false,
		Driver:                  "disabled",
		Endpoint:                "",
		APIToken:                "",
		HTTPFormat:              "multipart",
		AcceptsPDF:              false,
		TesseractBin:            "tesseract",
		Languages:               "chi_sim+eng",
		TimeoutSeconds:          30,
		MaxFileSizeMB:           25,
		MaxPages:                20,
		MinTextCharsForFallback: 20,
		AllowedInternalCIDRs:    []string{},
		AutoIndexImages:         true,
		AutoFallbackScannedPDF:  true,
	}
}

func LoadOCR(ctx context.Context, reader runtimecfg.Reader) OCRSettings {
	d := OCRDefaults()
	raw := rawOCRSettings{
		Enabled:                 d.Enabled,
		Driver:                  d.Driver,
		Endpoint:                d.Endpoint,
		APIToken:                d.APIToken,
		HTTPFormat:              d.HTTPFormat,
		AcceptsPDF:              d.AcceptsPDF,
		TesseractBin:            d.TesseractBin,
		Languages:               d.Languages,
		TimeoutSeconds:          d.TimeoutSeconds,
		MaxFileSizeMB:           d.MaxFileSizeMB,
		MaxPages:                d.MaxPages,
		MinTextCharsForFallback: d.MinTextCharsForFallback,
		AllowedInternalCIDRs:    []string{},
		AutoIndexImages:         d.AutoIndexImages,
		AutoFallbackScannedPDF:  d.AutoFallbackScannedPDF,
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, OCRNamespace, raw)

	driver := strings.ToLower(strings.TrimSpace(loaded.Driver))
	switch driver {
	case "disabled", "http", "tesseract_cli":
	default:
		driver = d.Driver
	}

	httpFormat := strings.ToLower(strings.TrimSpace(loaded.HTTPFormat))
	switch httpFormat {
	case "multipart", "json_base64":
	default:
		httpFormat = d.HTTPFormat
	}

	tesseractBin := strings.TrimSpace(loaded.TesseractBin)
	if tesseractBin == "" {
		tesseractBin = d.TesseractBin
	}

	languages := strings.TrimSpace(loaded.Languages)
	if languages == "" {
		languages = d.Languages
	}

	out := OCRSettings{
		Enabled:                 loaded.Enabled,
		Driver:                  driver,
		Endpoint:                strings.TrimRight(strings.TrimSpace(loaded.Endpoint), "/"),
		APIToken:                strings.TrimSpace(loaded.APIToken),
		HTTPFormat:              httpFormat,
		AcceptsPDF:              loaded.AcceptsPDF,
		TesseractBin:            tesseractBin,
		Languages:               languages,
		TimeoutSeconds:          loaded.TimeoutSeconds,
		MaxFileSizeMB:           loaded.MaxFileSizeMB,
		MaxPages:                loaded.MaxPages,
		MinTextCharsForFallback: loaded.MinTextCharsForFallback,
		AllowedInternalCIDRs:    cleanStringList(loaded.AllowedInternalCIDRs),
		AutoIndexImages:         loaded.AutoIndexImages,
		AutoFallbackScannedPDF:  loaded.AutoFallbackScannedPDF,
	}
	if out.TimeoutSeconds < 5 || out.TimeoutSeconds > 300 {
		out.TimeoutSeconds = d.TimeoutSeconds
	}
	if out.MaxFileSizeMB < 1 || out.MaxFileSizeMB > 200 {
		out.MaxFileSizeMB = d.MaxFileSizeMB
	}
	if out.MaxPages < 1 || out.MaxPages > 200 {
		out.MaxPages = d.MaxPages
	}
	if out.MinTextCharsForFallback < 0 || out.MinTextCharsForFallback > 500 {
		out.MinTextCharsForFallback = d.MinTextCharsForFallback
	}
	return out
}

func ToConverterOCRSettings(s OCRSettings) docpreview.OCRRuntimeSettings {
	return docpreview.OCRRuntimeSettings{
		Enabled:                 s.Enabled,
		Driver:                  s.Driver,
		Endpoint:                s.Endpoint,
		APIToken:                s.APIToken,
		HTTPFormat:              s.HTTPFormat,
		AcceptsPDF:              s.AcceptsPDF,
		TesseractBin:            s.TesseractBin,
		Languages:               s.Languages,
		TimeoutSeconds:          s.TimeoutSeconds,
		MaxFileSizeMB:           s.MaxFileSizeMB,
		MaxPages:                s.MaxPages,
		MinTextCharsForFallback: s.MinTextCharsForFallback,
		AllowedInternalCIDRs:    s.AllowedInternalCIDRs,
		AutoIndexImages:         s.AutoIndexImages,
		AutoFallbackScannedPDF:  s.AutoFallbackScannedPDF,
	}
}

func OCRSchema() runtimecfg.SchemaSpec {
	minTimeout := 5.0
	maxTimeout := 300.0
	minFileMB := 1.0
	maxFileMB := 200.0
	minPages := 1.0
	maxPages := 200.0
	minFallbackChars := 0.0
	maxFallbackChars := 500.0
	return runtimecfg.SchemaSpec{
		Namespace: OCRNamespace,
		Owner:     "domains.preview",
		Fields: []runtimecfg.FieldSpec{
			{Key: "enabled", Type: runtimecfg.TypeBool, Default: false, HotReload: true, DescriptionKey: "renderer.ocr_cfg_enabled"},
			{Key: "driver", Type: runtimecfg.TypeString, Default: "disabled", Enum: []string{"disabled", "http", "tesseract_cli"}, HotReload: true, DescriptionKey: "renderer.ocr_cfg_driver"},
			{Key: "endpoint", Type: runtimecfg.TypeString, Default: "", HotReload: true, DescriptionKey: "renderer.ocr_cfg_endpoint"},
			{Key: "apiToken", Type: runtimecfg.TypeString, Default: "", Sensitive: true, HotReload: true, DescriptionKey: "renderer.ocr_cfg_api_token"},
			{Key: "httpFormat", Type: runtimecfg.TypeString, Default: "multipart", Enum: []string{"multipart", "json_base64"}, HotReload: true, DescriptionKey: "renderer.ocr_cfg_http_format"},
			{Key: "acceptsPdf", Type: runtimecfg.TypeBool, Default: false, HotReload: true, DescriptionKey: "renderer.ocr_cfg_accepts_pdf"},
			{Key: "tesseractBin", Type: runtimecfg.TypeString, Default: "tesseract", HotReload: true, DescriptionKey: "renderer.ocr_cfg_tesseract_bin"},
			{Key: "languages", Type: runtimecfg.TypeString, Default: "chi_sim+eng", HotReload: true, DescriptionKey: "renderer.ocr_cfg_languages"},
			{Key: "timeoutSeconds", Type: runtimecfg.TypeInt, Default: 30, Min: &minTimeout, Max: &maxTimeout, HotReload: true, DescriptionKey: "renderer.ocr_cfg_timeout_seconds"},
			{Key: "maxFileSizeMb", Type: runtimecfg.TypeInt, Default: 25, Min: &minFileMB, Max: &maxFileMB, HotReload: true, DescriptionKey: "renderer.ocr_cfg_max_file_size_mb"},
			{Key: "maxPages", Type: runtimecfg.TypeInt, Default: 20, Min: &minPages, Max: &maxPages, HotReload: true, DescriptionKey: "renderer.ocr_cfg_max_pages"},
			{Key: "minTextCharsForFallback", Type: runtimecfg.TypeInt, Default: 20, Min: &minFallbackChars, Max: &maxFallbackChars, HotReload: true, DescriptionKey: "renderer.ocr_cfg_min_text_chars_for_fallback"},
			{Key: "allowedInternalCidrs", Type: runtimecfg.TypeStringList, Default: []string{}, HotReload: true, DescriptionKey: "renderer.ocr_cfg_allowed_internal_cidrs"},
			{Key: "autoIndexImages", Type: runtimecfg.TypeBool, Default: true, HotReload: true, DescriptionKey: "renderer.ocr_cfg_auto_index_images"},
			{Key: "autoFallbackScannedPdf", Type: runtimecfg.TypeBool, Default: true, HotReload: true, DescriptionKey: "renderer.ocr_cfg_auto_fallback_scanned_pdf"},
		},
	}
}

func cleanStringList(items []string) []string {
	if len(items) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
