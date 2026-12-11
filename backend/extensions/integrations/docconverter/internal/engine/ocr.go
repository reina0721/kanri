package engine

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"os/exec"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	pdfapi "github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
)

const (
	defaultOCRTimeoutSeconds = 30
	defaultOCRMaxFileSizeMB  = 25
	defaultOCRMaxPages       = 20
	defaultOCRMinTextChars   = 20
	defaultOCRLanguages      = "chi_sim+eng"
)

func normalizeOCRSettings(cfg docpreview.OCRRuntimeSettings) docpreview.OCRRuntimeSettings {
	cfg.Driver = strings.ToLower(strings.TrimSpace(cfg.Driver))
	if cfg.Driver == "" {
		cfg.Driver = "disabled"
	}
	cfg.Endpoint = strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	cfg.APIToken = strings.TrimSpace(cfg.APIToken)
	cfg.HTTPFormat = strings.ToLower(strings.TrimSpace(cfg.HTTPFormat))
	if cfg.HTTPFormat == "" {
		cfg.HTTPFormat = "multipart"
	}
	cfg.TesseractBin = strings.TrimSpace(cfg.TesseractBin)
	if cfg.TesseractBin == "" {
		cfg.TesseractBin = "tesseract"
	}
	cfg.Languages = strings.TrimSpace(cfg.Languages)
	if cfg.Languages == "" {
		cfg.Languages = defaultOCRLanguages
	}
	if cfg.TimeoutSeconds <= 0 {
		cfg.TimeoutSeconds = defaultOCRTimeoutSeconds
	}
	if cfg.MaxFileSizeMB <= 0 {
		cfg.MaxFileSizeMB = defaultOCRMaxFileSizeMB
	}
	if cfg.MaxPages <= 0 {
		cfg.MaxPages = defaultOCRMaxPages
	}
	if cfg.MinTextCharsForFallback <= 0 {
		cfg.MinTextCharsForFallback = defaultOCRMinTextChars
	}
	return cfg
}

func isOCRImageFormat(mimeType, filename string) bool {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if idx := strings.IndexByte(mt, ';'); idx >= 0 {
		mt = strings.TrimSpace(mt[:idx])
	}
	switch mt {
	case "image/png", "image/jpeg", "image/jpg", "image/webp", "image/tiff", "image/bmp":
		return true
	}
	switch strings.ToLower(path.Ext(filename)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".tif", ".tiff", ".bmp":
		return true
	default:
		return false
	}
}

func isPDFFormat(mimeType, filename string) bool {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if idx := strings.IndexByte(mt, ';'); idx >= 0 {
		mt = strings.TrimSpace(mt[:idx])
	}
	return mt == "application/pdf" || strings.EqualFold(path.Ext(filename), ".pdf")
}

// ExtractTextWithOCR runs native text extraction and, when configured, falls back to
// passive or built-in OCR engines for images and scanned PDFs with sparse embedded text.
func (e *Engine) ExtractTextWithOCR(ctx context.Context, data []byte, mimeType, filename string) (docpreview.OCRResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	baseText, baseErr := ExtractText(data, mimeType, filename)
	cfg := e.effectiveOCRSettings(ctx)
	if !cfg.Enabled || cfg.Driver == "disabled" {
		return docpreview.OCRResult{Text: baseText}, baseErr
	}
	if len(data) == 0 {
		return docpreview.OCRResult{Text: baseText}, baseErr
	}
	maxBytes := int64(cfg.MaxFileSizeMB) * 1024 * 1024
	if maxBytes > 0 && int64(len(data)) > maxBytes {
		return docpreview.OCRResult{Text: baseText}, baseErr
	}

	isImage := isOCRImageFormat(mimeType, filename)
	isPDF := isPDFFormat(mimeType, filename)
	if isImage && !cfg.AutoIndexImages {
		return docpreview.OCRResult{Text: baseText}, baseErr
	}
	if !isImage && !isPDF {
		return docpreview.OCRResult{Text: baseText}, baseErr
	}
	if isPDF {
		if !cfg.AutoFallbackScannedPDF {
			return docpreview.OCRResult{Text: baseText}, baseErr
		}
		if utf8.RuneCountInString(strings.TrimSpace(baseText)) >= cfg.MinTextCharsForFallback {
			return docpreview.OCRResult{Text: baseText}, baseErr
		}
	}

	// 1. Prefer any passively contributed OCRProvider matching this driver (highest priority first).
	if prov, ok := e.pickOCRProvider(cfg.Driver); ok {
		res, err := prov.Engine.Recognize(ctx, docpreview.OCRRequest{
			Data:     data,
			MIMEType: mimeType,
			Filename: filename,
			MaxPages: cfg.MaxPages,
		}, cfg)
		if err == nil {
			res.Text = trimRunes(strings.TrimSpace(res.Text), maxExtractedRunes)
			if res.Engine == "" {
				res.Engine = prov.ID
			}
			res.UsedOCR = true
			return res, nil
		}
		if baseText != "" {
			return docpreview.OCRResult{Text: baseText}, nil
		}
		return docpreview.OCRResult{}, err
	}

	// 2. Built-in zero-CGO OCR drivers ("http" and "tesseract_cli").
	res, err := e.runBuiltinOCR(ctx, docpreview.OCRRequest{
		Data:     data,
		MIMEType: mimeType,
		Filename: filename,
		MaxPages: cfg.MaxPages,
	}, cfg)
	if err != nil {
		if baseText != "" {
			return docpreview.OCRResult{Text: baseText}, nil
		}
		return docpreview.OCRResult{}, err
	}
	res.Text = trimRunes(strings.TrimSpace(res.Text), maxExtractedRunes)
	res.UsedOCR = true
	return res, nil
}

// ProbeOCR verifies OCR driver connectivity or local binary availability using candidate or active settings.
func (e *Engine) ProbeOCR(ctx context.Context, candidate docpreview.OCRRuntimeSettings) (docpreview.OCRProbeResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	active := e.effectiveOCRSettings(ctx)
	cfg := active
	endpointChanged := false
	if d := strings.ToLower(strings.TrimSpace(candidate.Driver)); d != "" {
		cfg.Driver = d
	}
	if ep := strings.TrimRight(strings.TrimSpace(candidate.Endpoint), "/"); ep != "" {
		endpointChanged = ep != active.Endpoint
		cfg.Endpoint = ep
	}
	if endpointChanged {
		// Never forward saved OCR API token to a different candidate endpoint.
		cfg.APIToken = ""
	}
	if strings.TrimSpace(candidate.APIToken) != "" {
		cfg.APIToken = strings.TrimSpace(candidate.APIToken)
	}
	if strings.TrimSpace(candidate.HTTPFormat) != "" {
		cfg.HTTPFormat = strings.ToLower(strings.TrimSpace(candidate.HTTPFormat))
	}
	if strings.TrimSpace(candidate.TesseractBin) != "" {
		cfg.TesseractBin = strings.TrimSpace(candidate.TesseractBin)
	}
	if strings.TrimSpace(candidate.Languages) != "" {
		cfg.Languages = strings.TrimSpace(candidate.Languages)
	}
	if candidate.TimeoutSeconds > 0 {
		cfg.TimeoutSeconds = candidate.TimeoutSeconds
	}
	if len(candidate.AllowedInternalCIDRs) > 0 {
		cfg.AllowedInternalCIDRs = candidate.AllowedInternalCIDRs
	}
	cfg.AcceptsPDF = candidate.AcceptsPDF || cfg.AcceptsPDF
	cfg = normalizeOCRSettings(cfg)

	start := time.Now()
	if cfg.Driver == "disabled" {
		return docpreview.OCRProbeResult{
			Driver:    "disabled",
			Healthy:   false,
			LatencyMs: time.Since(start).Milliseconds(),
			Message:   "ocr driver is disabled",
		}, nil
	}

	if prov, ok := e.pickOCRProvider(cfg.Driver); ok {
		return prov.Engine.Probe(ctx, cfg)
	}

	samplePNG, err := syntheticProbePNG()
	if err != nil {
		return docpreview.OCRProbeResult{Driver: cfg.Driver, Healthy: false, Message: err.Error()}, err
	}

	switch cfg.Driver {
	case "http":
		if cfg.Endpoint == "" {
			err := errors.New("ocr http endpoint is required")
			return docpreview.OCRProbeResult{Driver: "http", Healthy: false, Message: err.Error()}, err
		}
		res, recErr := e.recognizeHTTP(ctx, docpreview.OCRRequest{
			Data:     samplePNG,
			MIMEType: "image/png",
			Filename: "probe.png",
		}, cfg)
		if recErr != nil {
			return docpreview.OCRProbeResult{
				Driver:    "http",
				Healthy:   false,
				LatencyMs: time.Since(start).Milliseconds(),
				Message:   recErr.Error(),
			}, recErr
		}
		return docpreview.OCRProbeResult{
			Driver:    "http",
			Healthy:   true,
			LatencyMs: time.Since(start).Milliseconds(),
			SampleOut: trimRunes(res.Text, 120),
			Message:   "ok",
		}, nil
	case "tesseract_cli":
		probeCtx, cancel := context.WithTimeout(ctx, time.Duration(cfg.TimeoutSeconds)*time.Second)
		defer cancel()
		verOut, verErr := exec.CommandContext(probeCtx, cfg.TesseractBin, "--version").CombinedOutput()
		if verErr != nil {
			return docpreview.OCRProbeResult{
				Driver:    "tesseract_cli",
				Healthy:   false,
				LatencyMs: time.Since(start).Milliseconds(),
				Message:   fmt.Sprintf("tesseract unavailable: %v", verErr),
			}, verErr
		}
		firstLine := strings.TrimSpace(strings.SplitN(string(verOut), "\n", 2)[0])
		if _, recErr := e.recognizeTesseractCLI(probeCtx, samplePNG, cfg); recErr != nil {
			return docpreview.OCRProbeResult{
				Driver:    "tesseract_cli",
				Healthy:   false,
				LatencyMs: time.Since(start).Milliseconds(),
				Message:   recErr.Error(),
			}, recErr
		}
		return docpreview.OCRProbeResult{
			Driver:    "tesseract_cli",
			Healthy:   true,
			LatencyMs: time.Since(start).Milliseconds(),
			SampleOut: firstLine,
			Message:   firstLine,
		}, nil
	default:
		err := errors.New("unsupported ocr driver: " + cfg.Driver)
		return docpreview.OCRProbeResult{Driver: cfg.Driver, Healthy: false, Message: err.Error()}, err
	}
}

func (e *Engine) pickOCRProvider(driver string) (docpreview.OCRProvider, bool) {
	if e == nil || len(e.ocrProviders) == 0 {
		return docpreview.OCRProvider{}, false
	}
	var matched []docpreview.OCRProvider
	for _, p := range e.ocrProviders {
		if p.Engine == nil {
			continue
		}
		if p.Driver == "" || strings.EqualFold(p.Driver, driver) {
			matched = append(matched, p)
		}
	}
	if len(matched) == 0 {
		return docpreview.OCRProvider{}, false
	}
	slices.SortFunc(matched, func(a, b docpreview.OCRProvider) int {
		if a.Priority != b.Priority {
			return b.Priority - a.Priority // higher priority first
		}
		return strings.Compare(a.ID, b.ID)
	})
	return matched[0], true
}

func (e *Engine) effectiveOCRSettings(ctx context.Context) docpreview.OCRRuntimeSettings {
	var out docpreview.OCRRuntimeSettings
	if e != nil && e.loadOCRSettings != nil {
		out = e.loadOCRSettings(ctx)
	}
	return normalizeOCRSettings(out)
}

func (e *Engine) runBuiltinOCR(ctx context.Context, req docpreview.OCRRequest, cfg docpreview.OCRRuntimeSettings) (docpreview.OCRResult, error) {
	if isPDFFormat(req.MIMEType, req.Filename) {
		if cfg.Driver == "http" && cfg.AcceptsPDF {
			res, err := e.recognizeHTTP(ctx, req, cfg)
			if err == nil {
				res.Engine = "http"
				return res, nil
			}
			return docpreview.OCRResult{}, err
		}
		return e.recognizeScannedPDF(ctx, req, cfg)
	}
	switch cfg.Driver {
	case "http":
		res, err := e.recognizeHTTP(ctx, req, cfg)
		res.Engine = "http"
		return res, err
	case "tesseract_cli":
		txt, err := e.recognizeTesseractCLI(ctx, req.Data, cfg)
		return docpreview.OCRResult{Text: txt, Engine: "tesseract_cli", PagesProcessed: 1}, err
	default:
		return docpreview.OCRResult{}, errors.New("unsupported ocr driver: " + cfg.Driver)
	}
}

func (e *Engine) recognizeScannedPDF(ctx context.Context, req docpreview.OCRRequest, cfg docpreview.OCRRuntimeSettings) (docpreview.OCRResult, error) {
	maxPages := req.MaxPages
	if maxPages <= 0 || maxPages > cfg.MaxPages {
		maxPages = cfg.MaxPages
	}
	totalPages, err := PageCount(ctx, req.Data)
	if err != nil || totalPages <= 0 {
		totalPages = 1
	}
	limit := min(totalPages, maxPages)
	selected := make([]string, 0, limit)
	for i := 1; i <= limit; i++ {
		selected = append(selected, strconv.Itoa(i))
	}
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	pageImages, err := pdfapi.ExtractImagesRaw(ctx, bytes.NewReader(req.Data), selected, conf)
	if err != nil && len(pageImages) == 0 {
		return docpreview.OCRResult{}, err
	}

	var sb strings.Builder
	processed := 0
	for pageIdx, imgMap := range pageImages {
		if ctx.Err() != nil {
			return docpreview.OCRResult{}, ctx.Err()
		}
		if len(imgMap) == 0 {
			continue
		}
		objIDs := make([]int, 0, len(imgMap))
		for id := range imgMap {
			objIDs = append(objIDs, id)
		}
		slices.Sort(objIDs)
		pageHadOCR := false
		for _, id := range objIDs {
			img := imgMap[id]
			if img.Thumb || (img.Width > 0 && img.Height > 0 && img.Width < 32 && img.Height < 32) {
				continue
			}
			rawImg, readErr := io.ReadAll(io.LimitReader(img, 32<<20))
			if readErr != nil || len(rawImg) == 0 {
				continue
			}
			ext := strings.ToLower(strings.TrimPrefix(img.FileType, "."))
			mime := "image/png"
			switch ext {
			case "jpg", "jpeg":
				mime = "image/jpeg"
			case "tif", "tiff":
				mime = "image/tiff"
			case "webp":
				mime = "image/webp"
			}
			var pageText string
			var ocrErr error
			switch cfg.Driver {
			case "http":
				var r docpreview.OCRResult
				r, ocrErr = e.recognizeHTTP(ctx, docpreview.OCRRequest{
					Data:     rawImg,
					MIMEType: mime,
					Filename: fmt.Sprintf("page-%d-%d.%s", pageIdx+1, id, ext),
				}, cfg)
				pageText = r.Text
			case "tesseract_cli":
				pageText, ocrErr = e.recognizeTesseractCLI(ctx, rawImg, cfg)
			}
			if ocrErr != nil {
				continue
			}
			pageText = strings.TrimSpace(pageText)
			if pageText != "" {
				if sb.Len() > 0 {
					sb.WriteByte('\n')
				}
				sb.WriteString(pageText)
				pageHadOCR = true
			}
			if sb.Len() >= maxExtractedRunes*4 {
				break
			}
		}
		if pageHadOCR {
			processed++
		}
	}
	return docpreview.OCRResult{
		Text:           sb.String(),
		Engine:         cfg.Driver,
		PagesProcessed: processed,
	}, nil
}

func (e *Engine) recognizeHTTP(ctx context.Context, req docpreview.OCRRequest, cfg docpreview.OCRRuntimeSettings) (docpreview.OCRResult, error) {
	if e.httpClient == nil {
		return docpreview.OCRResult{}, errors.New("outbound safe http client unavailable")
	}
	if cfg.Endpoint == "" {
		return docpreview.OCRResult{}, errors.New("ocr http endpoint not configured")
	}
	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var httpReq *http.Request
	var err error
	filename := strings.TrimSpace(req.Filename)
	if filename == "" {
		filename = "document.png"
	}

	if cfg.HTTPFormat == "json_base64" {
		payload, _ := json.Marshal(map[string]any{
			"filename":  path.Base(filename),
			"mimeType":  req.MIMEType,
			"languages": cfg.Languages,
			"image":     base64.StdEncoding.EncodeToString(req.Data),
		})
		httpReq, err = http.NewRequestWithContext(reqCtx, http.MethodPost, cfg.Endpoint, bytes.NewReader(payload))
		if err != nil {
			return docpreview.OCRResult{}, err
		}
		httpReq.Header.Set("Content-Type", "application/json")
	} else {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		part, pErr := mw.CreateFormFile("file", path.Base(filename))
		if pErr != nil {
			return docpreview.OCRResult{}, pErr
		}
		if _, wErr := part.Write(req.Data); wErr != nil {
			return docpreview.OCRResult{}, wErr
		}
		if cfg.Languages != "" {
			_ = mw.WriteField("languages", cfg.Languages)
		}
		if closeErr := mw.Close(); closeErr != nil {
			return docpreview.OCRResult{}, closeErr
		}
		httpReq, err = http.NewRequestWithContext(reqCtx, http.MethodPost, cfg.Endpoint, &body)
		if err != nil {
			return docpreview.OCRResult{}, err
		}
		httpReq.Header.Set("Content-Type", mw.FormDataContentType())
	}
	if cfg.APIToken != "" {
		httpReq.Header.Set("Authorization", "Bearer "+cfg.APIToken)
	}
	resp, err := e.httpClient.DoWithPolicy(httpReq, cfg.AllowedInternalCIDRs, true)
	if err != nil {
		return docpreview.OCRResult{}, err
	}
	defer func() {
		// Release OCR HTTP response body after reading extracted text.
		_ = resp.Body.Close()
	}()
	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return docpreview.OCRResult{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return docpreview.OCRResult{}, fmt.Errorf("ocr service returned status %d", resp.StatusCode)
	}
	return docpreview.OCRResult{
		Text:           parseHTTPOCRResponse(rawBody),
		Engine:         "http",
		PagesProcessed: 1,
	}, nil
}

func parseHTTPOCRResponse(raw []byte) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ""
	}
	if trimmed[0] != '{' && trimmed[0] != '[' {
		return string(trimmed)
	}
	var obj map[string]any
	if err := json.Unmarshal(trimmed, &obj); err == nil {
		if s, ok := obj["text"].(string); ok {
			return s
		}
		if s, ok := obj["result"].(string); ok {
			return s
		}
		if data, ok := obj["data"].(map[string]any); ok {
			if s, ok := data["text"].(string); ok {
				return s
			}
		}
		// PaddleOCR / RapidOCR list of lines format: {"results": [{"text": "..."}]}
		if list, ok := obj["results"].([]any); ok {
			var lines []string
			for _, item := range list {
				if m, ok := item.(map[string]any); ok {
					if s, ok := m["text"].(string); ok && strings.TrimSpace(s) != "" {
						lines = append(lines, strings.TrimSpace(s))
					}
				}
			}
			if len(lines) > 0 {
				return strings.Join(lines, "\n")
			}
		}
		// OCR.space compatible format: {"ParsedResults": [{"ParsedText": "..."}]}
		if list, ok := obj["ParsedResults"].([]any); ok {
			var lines []string
			for _, item := range list {
				if m, ok := item.(map[string]any); ok {
					if s, ok := m["ParsedText"].(string); ok && strings.TrimSpace(s) != "" {
						lines = append(lines, strings.TrimSpace(s))
					}
				}
			}
			if len(lines) > 0 {
				return strings.Join(lines, "\n")
			}
		}
	}
	return ""
}

func (e *Engine) recognizeTesseractCLI(ctx context.Context, imgBytes []byte, cfg docpreview.OCRRuntimeSettings) (string, error) {
	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	args := []string{"stdin", "stdout"}
	if cfg.Languages != "" {
		args = append(args, "-l", cfg.Languages)
	}
	cmd := exec.CommandContext(runCtx, cfg.TesseractBin, args...)
	cmd.Stdin = bytes.NewReader(imgBytes)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return "", fmt.Errorf("tesseract failed: %w: %s", err, msg)
		}
		return "", fmt.Errorf("tesseract failed: %w", err)
	}
	return strings.TrimSpace(stdout.String()), nil
}

func syntheticProbePNG() ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, 32, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 32; x++ {
			img.Set(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
