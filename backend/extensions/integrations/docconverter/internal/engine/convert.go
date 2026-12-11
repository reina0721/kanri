package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
)

// SafeHTTPClient structurally matches outboundhttp.SafeHTTPClient with zero cross-leaf imports.
type SafeHTTPClient interface {
	DoWithPolicy(req *http.Request, allowedCIDRs []string, allowHTTPForAllowed bool) (*http.Response, error)
}

type Engine struct {
	httpClient         SafeHTTPClient
	fallbackURL        string
	fallbackTok        string
	defaultCJKFontPath string
	loadSettings       func(ctx context.Context) docpreview.RuntimeSettings
	loadOCRSettings    func(ctx context.Context) docpreview.OCRRuntimeSettings
	ocrProviders       []docpreview.OCRProvider
}

func New(httpClient SafeHTTPClient, fallbackURL, fallbackTok string, loadSettings func(ctx context.Context) docpreview.RuntimeSettings) *Engine {
	return &Engine{
		httpClient:   httpClient,
		fallbackURL:  strings.TrimRight(strings.TrimSpace(fallbackURL), "/"),
		fallbackTok:  strings.TrimSpace(fallbackTok),
		loadSettings: loadSettings,
	}
}

// SetOCR configures optional OCR runtime settings loader and passively contributed OCR providers.
func (e *Engine) SetOCR(loadSettings func(ctx context.Context) docpreview.OCRRuntimeSettings, providers []docpreview.OCRProvider) {
	if e == nil {
		return
	}
	e.loadOCRSettings = loadSettings
	e.ocrProviders = providers
}

// SetDefaultCJKFontPath configures an optional static fallback TTF font path when
// runtimecfg preview.renderer.cjkFontPath is unset.
func (e *Engine) SetDefaultCJKFontPath(p string) {
	if e != nil {
		e.defaultCJKFontPath = strings.TrimSpace(p)
	}
}

func (e *Engine) SupportsConvert(mimeType, filename string) bool {
	ext := strings.ToLower(path.Ext(filename))
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	switch ext {
	case ".pdf", ".docx", ".doc", ".xlsx", ".xls", ".pptx", ".ppt", ".odt", ".ods", ".odp", ".rtf":
		return true
	}
	return mt == "application/pdf" ||
		strings.Contains(mt, "wordprocessingml") ||
		strings.Contains(mt, "spreadsheetml") ||
		strings.Contains(mt, "presentationml") ||
		mt == "application/msword" ||
		mt == "application/vnd.ms-excel" ||
		mt == "application/vnd.ms-powerpoint" ||
		mt == "application/rtf"
}

func (e *Engine) ConvertToPDF(ctx context.Context, req docpreview.ConvertRequest) (docpreview.ConvertResult, error) {
	if len(req.Data) == 0 {
		return docpreview.ConvertResult{}, errors.New("empty document input")
	}
	ext := strings.ToLower(path.Ext(req.Filename))
	mt := strings.ToLower(strings.TrimSpace(req.MIMEType))

	// Native PDF pass-through with text extraction and page counting.
	if ext == ".pdf" || mt == "application/pdf" {
		pages, err := PageCount(ctx, req.Data)
		if err != nil {
			pages = 1
		}
		txt, _ := ExtractText(req.Data, req.MIMEType, req.Filename)
		return docpreview.ConvertResult{
			PDF:           req.Data,
			PageCount:     pages,
			ExtractedText: txt,
		}, nil
	}

	// Prefer configured external high-fidelity document conversion service (e.g. Gotenberg) when enabled.
	cfg := e.effectiveSettings(ctx)
	if cfg.EnableExternalFallback && cfg.ExternalServiceURL != "" && e.httpClient != nil {
		if pdfBytes, err := e.convertViaExternalService(ctx, cfg, req); err == nil && len(pdfBytes) > 0 {
			pages, pErr := PageCount(ctx, pdfBytes)
			if pErr != nil {
				pages = 1
			}
			txt, _ := ExtractText(req.Data, req.MIMEType, req.Filename)
			if txt == "" {
				txt, _ = ExtractText(pdfBytes, "application/pdf", req.Filename+".pdf")
			}
			return docpreview.ConvertResult{
				PDF:           pdfBytes,
				PageCount:     pages,
				ExtractedText: txt,
			}, nil
		}
	}

	// Pure-Go built-in PDF rendering fallback: extract structured text and render clean paginated PDF via fpdf.
	txt, err := ExtractText(req.Data, req.MIMEType, req.Filename)
	if err != nil {
		return docpreview.ConvertResult{}, err
	}
	pdfBytes, err := renderTextToPDF(req.Filename, txt, req.MaxPages, cfg.CJKFontPath)
	if err != nil {
		return docpreview.ConvertResult{}, err
	}
	pages, pErr := PageCount(ctx, pdfBytes)
	if pErr != nil {
		pages = 1
	}
	return docpreview.ConvertResult{
		PDF:           pdfBytes,
		PageCount:     pages,
		ExtractedText: txt,
	}, nil
}

func (e *Engine) WatermarkPDF(ctx context.Context, req docpreview.WatermarkRequest) ([]byte, error) {
	cfg := e.effectiveSettings(ctx)
	return WatermarkPDFWithFont(ctx, req, cfg.CJKFontPath)
}

func (e *Engine) SupportsImageWatermark(mimeType, filename string) bool {
	return SupportsImageWatermark(mimeType, filename)
}

func (e *Engine) WatermarkImage(ctx context.Context, req docpreview.ImageWatermarkRequest) (docpreview.ImageWatermarkResult, error) {
	cfg := e.effectiveSettings(ctx)
	return WatermarkImageWithFont(ctx, req, cfg.CJKFontPath)
}

func (e *Engine) GenerateThumbnail(_ context.Context, req docpreview.ThumbnailRequest) (docpreview.ThumbnailResult, error) {
	return GenerateThumbnail(req)
}

func (e *Engine) ExtractText(ctx context.Context, data []byte, mimeType, filename string) (string, error) {
	res, err := e.ExtractTextWithOCR(ctx, data, mimeType, filename)
	return res.Text, err
}

// ProbeExternal checks connectivity and health of an external document conversion service (e.g. Gotenberg).
func (e *Engine) ProbeExternal(ctx context.Context, candidate docpreview.RuntimeSettings) (docpreview.ProbeResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	active := e.effectiveSettings(ctx)
	cfg := active
	endpointChanged := false
	if ep := strings.TrimRight(strings.TrimSpace(candidate.ExternalServiceURL), "/"); ep != "" {
		endpointChanged = ep != active.ExternalServiceURL
		cfg.ExternalServiceURL = ep
	}
	if endpointChanged {
		// Never forward saved bearer token to a different candidate endpoint.
		cfg.ExternalServiceToken = ""
	}
	if strings.TrimSpace(candidate.ExternalServiceToken) != "" {
		cfg.ExternalServiceToken = strings.TrimSpace(candidate.ExternalServiceToken)
	}
	if candidate.ExternalTimeoutSeconds > 0 {
		cfg.ExternalTimeoutSeconds = candidate.ExternalTimeoutSeconds
	}
	if len(candidate.AllowedInternalCIDRs) > 0 {
		cfg.AllowedInternalCIDRs = candidate.AllowedInternalCIDRs
	}
	start := time.Now()
	if cfg.ExternalServiceURL == "" {
		return docpreview.ProbeResult{
			Configured: false,
			Healthy:    false,
			LatencyMs:  time.Since(start).Milliseconds(),
			Message:    "external conversion service url not configured",
		}, nil
	}
	if e.httpClient == nil {
		err := errors.New("outbound safe http client unavailable")
		return docpreview.ProbeResult{Configured: true, Healthy: false, Message: err.Error()}, err
	}
	timeout := time.Duration(min(cfg.ExternalTimeoutSeconds, 15)) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, cfg.ExternalServiceURL+"/health", nil)
	if err != nil {
		return docpreview.ProbeResult{Configured: true, Healthy: false, Message: err.Error()}, err
	}
	if cfg.ExternalServiceToken != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.ExternalServiceToken)
	}
	resp, err := e.httpClient.DoWithPolicy(req, cfg.AllowedInternalCIDRs, true)
	if err != nil {
		return docpreview.ProbeResult{
			Configured: true,
			Healthy:    false,
			LatencyMs:  time.Since(start).Milliseconds(),
			Message:    err.Error(),
		}, err
	}
	defer func() {
		// Release Gotenberg health response body after status and JSON inspection.
		_ = resp.Body.Close()
	}()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	latency := time.Since(start).Milliseconds()
	healthy := resp.StatusCode >= 200 && resp.StatusCode < 300
	msg := "ok"
	version := ""
	if len(body) > 0 {
		var parsed struct {
			Status  string `json:"status"`
			Version string `json:"version"`
		}
		if json.Unmarshal(body, &parsed) == nil {
			version = parsed.Version
			if parsed.Status != "" {
				msg = parsed.Status
				if !strings.EqualFold(parsed.Status, "up") && !strings.EqualFold(parsed.Status, "ok") {
					healthy = false
				}
			}
		}
	}
	if !healthy && msg == "ok" {
		msg = fmt.Sprintf("external converter returned status %d", resp.StatusCode)
	}
	if !healthy {
		return docpreview.ProbeResult{
			Configured: true,
			Healthy:    false,
			StatusCode: resp.StatusCode,
			LatencyMs:  latency,
			Version:    version,
			Message:    msg,
		}, errors.New(msg)
	}
	return docpreview.ProbeResult{
		Configured: true,
		Healthy:    true,
		StatusCode: resp.StatusCode,
		LatencyMs:  latency,
		Version:    version,
		Message:    msg,
	}, nil
}

func (e *Engine) ExtractPagePDF(ctx context.Context, pdfBytes []byte, page int) ([]byte, error) {
	return ExtractPagePDF(ctx, pdfBytes, page)
}

func (e *Engine) PageCount(ctx context.Context, pdfBytes []byte) (int, error) {
	return PageCount(ctx, pdfBytes)
}

func (e *Engine) effectiveSettings(ctx context.Context) docpreview.RuntimeSettings {
	out := docpreview.RuntimeSettings{
		ExternalServiceURL:     e.fallbackURL,
		ExternalServiceToken:   e.fallbackTok,
		ExternalTimeoutSeconds: 60,
		EnableExternalFallback: e.fallbackURL != "",
		CJKFontPath:            e.defaultCJKFontPath,
	}
	if e.loadSettings != nil {
		loaded := e.loadSettings(ctx)
		if strings.TrimSpace(loaded.ExternalServiceURL) != "" {
			out.ExternalServiceURL = strings.TrimRight(strings.TrimSpace(loaded.ExternalServiceURL), "/")
		}
		if strings.TrimSpace(loaded.ExternalServiceToken) != "" {
			out.ExternalServiceToken = strings.TrimSpace(loaded.ExternalServiceToken)
		}
		if loaded.ExternalTimeoutSeconds > 0 {
			out.ExternalTimeoutSeconds = loaded.ExternalTimeoutSeconds
		}
		if len(loaded.AllowedInternalCIDRs) > 0 {
			out.AllowedInternalCIDRs = loaded.AllowedInternalCIDRs
		}
		if strings.TrimSpace(loaded.CJKFontPath) != "" {
			out.CJKFontPath = strings.TrimSpace(loaded.CJKFontPath)
		}
		out.EnableExternalFallback = loaded.EnableExternalFallback
	}
	return out
}

func (e *Engine) convertViaExternalService(ctx context.Context, cfg docpreview.RuntimeSettings, req docpreview.ConvertRequest) ([]byte, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	filename := strings.TrimSpace(req.Filename)
	if filename == "" {
		filename = "document.bin"
	}
	part, err := mw.CreateFormFile("files", path.Base(filename))
	if err != nil {
		return nil, err
	}
	if _, err := part.Write(req.Data); err != nil {
		return nil, err
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}
	timeout := time.Duration(cfg.ExternalTimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	endpoint := cfg.ExternalServiceURL + "/forms/libreoffice/convert"
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, &body)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", mw.FormDataContentType())
	if cfg.ExternalServiceToken != "" {
		httpReq.Header.Set("Authorization", "Bearer "+cfg.ExternalServiceToken)
	}
	resp, err := e.httpClient.DoWithPolicy(httpReq, cfg.AllowedInternalCIDRs, true)
	if err != nil {
		return nil, err
	}
	defer func() {
		// Release HTTP response body after reading converted PDF stream.
		_ = resp.Body.Close()
	}()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, errors.New("external document converter returned non-2xx status")
	}
	return io.ReadAll(io.LimitReader(resp.Body, 128<<20))
}

func renderTextToPDF(filename, text string, maxPages int, cjkFontPath string) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(15, 18, 15)
	pdf.SetAutoPageBreak(true, 18)

	useUTF8 := false
	if ttfBytes, _ := resolveCJKFont(cjkFontPath); len(ttfBytes) > 0 {
		pdf.AddUTF8FontFromBytes(cjkFontAlias, "", ttfBytes)
		if pdf.Ok() {
			useUTF8 = true
		} else {
			// Reset PDF builder if the discovered font could not be parsed by fpdf.
			pdf = fpdf.New("P", "mm", "A4", "")
			pdf.SetMargins(15, 18, 15)
			pdf.SetAutoPageBreak(true, 18)
		}
	}

	pdf.AddPage()
	clean := sanitizeASCII
	if useUTF8 {
		clean = sanitizeUTF8
		pdf.SetFont(cjkFontAlias, "", 13)
	} else {
		pdf.SetFont("Helvetica", "B", 13)
	}
	title := clean(filename)
	if title == "" {
		title = "Document Preview"
	}
	pdf.MultiCell(0, 7, title, "", "L", false)
	pdf.Ln(3)
	if useUTF8 {
		pdf.SetFont(cjkFontAlias, "", 10)
	} else {
		pdf.SetFont("Helvetica", "", 10)
	}
	if strings.TrimSpace(text) == "" {
		text = "(No extractable text preview available)"
	}
	lines := strings.Split(text, "\n")
	for _, line := range lines {
		if maxPages > 0 && pdf.PageNo() > maxPages {
			break
		}
		pdf.MultiCell(0, 5.2, clean(line), "", "L", false)
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func sanitizeUTF8(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteString("    ")
		case r == '\r':
			continue
		case r < 32:
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func sanitizeASCII(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\t' {
			b.WriteString("    ")
		} else if r >= 32 && r <= 126 {
			b.WriteRune(r)
		} else if r >= 160 {
			b.WriteByte(' ')
		}
	}
	return b.String()
}
