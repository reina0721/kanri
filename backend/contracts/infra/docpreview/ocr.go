package docpreview

import "context"

// OCRRequest describes an image or scanned PDF payload for text recognition.
type OCRRequest struct {
	Data     []byte
	MIMEType string
	Filename string
	MaxPages int
}

// OCRResult holds extracted OCR text and engine diagnostics.
type OCRResult struct {
	Text           string
	Engine         string
	PagesProcessed int
	UsedOCR        bool
}

// OCRRuntimeSettings carries console-editable OCR driver configuration.
type OCRRuntimeSettings struct {
	Enabled                 bool
	Driver                  string // "disabled" | "http" | "tesseract_cli"
	Endpoint                string
	APIToken                string
	HTTPFormat              string // "multipart" | "json_base64"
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

// OCRProbeResult reports health, latency, and diagnostics for an OCR engine.
type OCRProbeResult struct {
	Driver    string
	Healthy   bool
	LatencyMs int64
	SampleOut string
	Message   string
}

// OCREngine is an optional text recognition backend contributed passively via
// "docconverter.ocr-provider@1" or implemented by built-in converter drivers.
type OCREngine interface {
	Recognize(ctx context.Context, req OCRRequest, cfg OCRRuntimeSettings) (OCRResult, error)
	Probe(ctx context.Context, cfg OCRRuntimeSettings) (OCRProbeResult, error)
}

// OCRProvider is contributed passively to slot "docconverter.ocr-provider@1".
type OCRProvider struct {
	ID       string
	Priority int
	Driver   string // Optional driver name filter; empty matches any enabled driver.
	Engine   OCREngine
}

// OCRProviderSink collects passive OCR providers during assembly.
type OCRProviderSink interface {
	AddOCRProvider(OCRProvider) error
}

// OCRSettingsProvider is contributed passively by domains/preview/renderer to slot
// "docconverter.ocr-settings-provider@1" to hot-reload OCR settings.
type OCRSettingsProvider struct {
	ID   string
	Load func(ctx context.Context) (OCRRuntimeSettings, bool, error)
}

// OCRSettingsProviderSink collects passive OCR settings providers during assembly.
type OCRSettingsProviderSink interface {
	AddOCRSettingsProvider(OCRSettingsProvider) error
}

// OCRCapability is an optional capability on docconverter.engine@1 allowing callers
// to explicitly probe OCR or invoke OCR extraction with metadata.
type OCRCapability interface {
	ExtractTextWithOCR(ctx context.Context, data []byte, mimeType, filename string) (OCRResult, error)
	ProbeOCR(ctx context.Context, cfg OCRRuntimeSettings) (OCRProbeResult, error)
}
