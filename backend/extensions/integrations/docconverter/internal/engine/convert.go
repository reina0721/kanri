package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/sony/gobreaker/v2"
	"github.com/xuri/excelize/v2"
)

// SafeHTTPClient structurally matches outboundhttp.SafeHTTPClient with zero cross-leaf imports.
type SafeHTTPClient interface {
	DoWithPolicy(req *http.Request, allowedCIDRs []string, allowHTTPForAllowed bool) (*http.Response, error)
}

var (
	_ docpreview.Engine                    = (*Engine)(nil)
	_ docpreview.ImageWatermarker          = (*Engine)(nil)
	_ docpreview.ExternalProber            = (*Engine)(nil)
	_ docpreview.LibreOfficeProber         = (*Engine)(nil)
	_ docpreview.SpreadsheetInspector      = (*Engine)(nil)
	_ docpreview.SpreadsheetSnapshotter    = (*Engine)(nil)
	_ docpreview.SlideInspector            = (*Engine)(nil)
	_ docpreview.PageRasterizer            = (*Engine)(nil)
	_ docpreview.DocumentMetadataInspector = (*Engine)(nil)
	_ docpreview.SmokeTester               = (*Engine)(nil)
	_ docpreview.FormatSupportReporter     = (*Engine)(nil)
)

type Engine struct {
	httpClient                  SafeHTTPClient
	fallbackURL                 string
	fallbackTok                 string
	defaultAllowedInternalCIDRs []string
	defaultCJKFontPath          string
	loadSettings       func(ctx context.Context) docpreview.RuntimeSettings
	loadOCRSettings    func(ctx context.Context) docpreview.OCRRuntimeSettings
	ocrProviders       []docpreview.OCRProvider

	convSemMu  sync.Mutex
	convSem    chan struct{}
	convSemCap int

	cbMu           sync.Mutex
	gotenbergCB    *gobreaker.CircuitBreaker[[]byte]
	gotenbergCBURL string

	verMu                sync.RWMutex
	detectedGotenbergVer map[string]string
	tileCache            *watermarkTileCache
}

func New(httpClient SafeHTTPClient, fallbackURL, fallbackTok string, loadSettings func(ctx context.Context) docpreview.RuntimeSettings) *Engine {
	return &Engine{
		httpClient:           httpClient,
		fallbackURL:          strings.TrimRight(strings.TrimSpace(fallbackURL), "/"),
		fallbackTok:          strings.TrimSpace(fallbackTok),
		loadSettings:         loadSettings,
		detectedGotenbergVer: make(map[string]string),
		tileCache:            newWatermarkTileCache(),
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

// SetDefaultAllowedInternalCIDRs configures an optional static fallback internal CIDR allowlist
// when runtimecfg preview.renderer.allowedInternalCidrs is unset (e.g. Docker Compose gotenberg).
func (e *Engine) SetDefaultAllowedInternalCIDRs(cidrs []string) {
	if e == nil {
		return
	}
	if len(cidrs) == 0 {
		e.defaultAllowedInternalCIDRs = nil
		return
	}
	out := make([]string, 0, len(cidrs))
	for _, c := range cidrs {
		if trimmed := strings.TrimSpace(c); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	e.defaultAllowedInternalCIDRs = out
}

// SetDefaultCJKFontPath configures an optional static fallback TTF font path when
// runtimecfg preview.renderer.cjkFontPath is unset.
func (e *Engine) SetDefaultCJKFontPath(p string) {
	if e != nil {
		e.defaultCJKFontPath = strings.TrimSpace(p)
	}
}

func (e *Engine) SupportsConvert(mimeType, filename string) bool {
	ext := cleanExt(filename)
	mt := cleanMIME(mimeType)
	switch ext {
	case ".pdf",
		".docx", ".docm", ".dotx", ".doc", ".odt", ".rtf", ".wps",
		".xlsx", ".xlsm", ".xltx", ".xls", ".ods", ".et",
		".pptx", ".pptm", ".ppsx", ".potx", ".ppt", ".odp", ".dps":
		return true
	}
	return mt == "application/pdf" ||
		strings.Contains(mt, "wordprocessingml") ||
		strings.Contains(mt, "spreadsheetml") ||
		strings.Contains(mt, "presentationml") ||
		mt == "application/msword" ||
		mt == "application/vnd.ms-excel" ||
		mt == "application/vnd.ms-powerpoint" ||
		mt == "application/vnd.oasis.opendocument.text" ||
		mt == "application/vnd.oasis.opendocument.spreadsheet" ||
		mt == "application/vnd.oasis.opendocument.presentation" ||
		mt == "application/rtf" || mt == "text/rtf" ||
		mt == "application/kswps" || mt == "application/kset" || mt == "application/ksdps"
}

func (e *Engine) acquireConversionSlot(ctx context.Context, limit int) (func(), error) {
	if limit <= 0 {
		limit = 4
	}
	if limit > 32 {
		limit = 32
	}
	e.convSemMu.Lock()
	if e.convSem == nil || e.convSemCap != limit {
		e.convSem = make(chan struct{}, limit)
		e.convSemCap = limit
	}
	ch := e.convSem
	e.convSemMu.Unlock()

	select {
	case ch <- struct{}{}:
		return func() { <-ch }, nil
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, docpreview.ErrConversionTimeout
		}
		return nil, ctx.Err()
	}
}

func recoverEnginePanic(op string, errp *error) {
	if r := recover(); r != nil {
		*errp = fmt.Errorf("%w: %s panicked (%T)", docpreview.ErrConversionFailed, op, r)
	}
}

// LinearizerAvailable reports whether qpdf is installed for Fast Web View PDF linearization.
func (e *Engine) LinearizerAvailable() bool {
	return QPDFAvailable()
}

func (e *Engine) ConvertToPDF(ctx context.Context, req docpreview.ConvertRequest) (res docpreview.ConvertResult, retErr error) {
	defer func() {
		if r := recover(); r != nil {
			retErr = fmt.Errorf("%w: ConvertToPDF panicked (%T)", docpreview.ErrConversionFailed, r)
			res = docpreview.ConvertResult{ErrorCode: docpreview.ErrorCodeConversionFailed}
		}
	}()
	if ctx == nil {
		ctx = context.Background()
	}
	if len(req.Data) == 0 {
		return docpreview.ConvertResult{ErrorCode: docpreview.ErrorCodeCorruptedArchive}, docpreview.ErrCorruptedArchive
	}

	cfg := e.effectiveSettings(ctx)
	profileHash := cfg.RenderProfileHash()
	maxSourceBytes := req.MaxSourceBytes
	if maxSourceBytes <= 0 && cfg.MaxSourceSizeMB > 0 {
		maxSourceBytes = int64(cfg.MaxSourceSizeMB) << 20
	}
	if maxSourceBytes > 0 && int64(len(req.Data)) > maxSourceBytes {
		return docpreview.ConvertResult{ErrorCode: docpreview.ErrorCodeFileTooLarge}, docpreview.ErrFileTooLarge
	}

	if detectPasswordProtected(req.Data, req.MIMEType, req.Filename) {
		return docpreview.ConvertResult{
			ErrorCode: docpreview.ErrorCodePasswordProtected,
			Metadata: docpreview.DocumentMeta{
				FormatGroup:       ClassifyFormatGroup(req.MIMEType, req.Filename),
				PasswordProtected: true,
			},
		}, docpreview.ErrPasswordProtected
	}

	ext := cleanExt(req.Filename)
	mt := cleanMIME(req.MIMEType)
	meta, _ := e.InspectDocumentMeta(ctx, req.Data, req.MIMEType, req.Filename)

	// Native PDF pass-through with text extraction and page counting.
	if ext == ".pdf" || mt == "application/pdf" {
		pages, err := PageCount(ctx, req.Data)
		if err != nil {
			pages = 1
		}
		meta.PageCount = pages
		txt, _ := ExtractText(req.Data, req.MIMEType, req.Filename)
		return docpreview.ConvertResult{
			PDF:               req.Data,
			PageCount:         pages,
			ExtractedText:     txt,
			Engine:            docpreview.EngineBuiltin,
			EngineVersion:     "native-pdf",
			RenderProfileHash: profileHash,
			Metadata:          meta,
		}, nil
	}

	release, err := e.acquireConversionSlot(ctx, cfg.MaxConcurrentConversions)
	if err != nil {
		return docpreview.ConvertResult{ErrorCode: docpreview.ClassifyErrorCode(err)}, err
	}
	defer release()

	strategy := effectiveConversionStrategy(cfg)
	var lastExternalErr error

	switch strategy {
	case docpreview.StrategyExternalRequired:
		if cfg.ExternalServiceURL == "" || e.httpClient == nil {
			err := fmt.Errorf("%w: external_required strategy requires configured Gotenberg endpoint", docpreview.ErrConverterUnavailable)
			return docpreview.ConvertResult{ErrorCode: docpreview.ClassifyErrorCode(err)}, err
		}
		pdfBytes, ver, err := e.convertViaExternalService(ctx, cfg, req)
		if err != nil || len(pdfBytes) == 0 {
			if err == nil {
				err = errors.New("external converter returned empty pdf")
			}
			return docpreview.ConvertResult{ErrorCode: docpreview.ClassifyErrorCode(err)}, err
		}
		return e.finalizeConvertedPDF(ctx, req, pdfBytes, docpreview.EngineGotenberg, ver, profileHash, meta), nil

	case docpreview.StrategyExternalPreferred:
		if cfg.ExternalServiceURL != "" && e.httpClient != nil {
			pdfBytes, ver, err := e.convertViaExternalService(ctx, cfg, req)
			if err == nil && len(pdfBytes) > 0 {
				return e.finalizeConvertedPDF(ctx, req, pdfBytes, docpreview.EngineGotenberg, ver, profileHash, meta), nil
			}
			lastExternalErr = err
		}
		if cfg.LibreOfficeBinPath != "" {
			if pdfBytes, ver, err := e.convertViaLibreOfficeCLI(ctx, cfg, req); err == nil && len(pdfBytes) > 0 {
				return e.finalizeConvertedPDF(ctx, req, pdfBytes, docpreview.EngineLibreOfficeCLI, ver, profileHash, meta), nil
			}
		}
		if lastExternalErr != nil && !cfg.FailoverToBuiltin {
			return docpreview.ConvertResult{ErrorCode: docpreview.ClassifyErrorCode(lastExternalErr)}, lastExternalErr
		}

	case docpreview.StrategyLibreOfficeCLI:
		pdfBytes, ver, err := e.convertViaLibreOfficeCLI(ctx, cfg, req)
		if err == nil && len(pdfBytes) > 0 {
			return e.finalizeConvertedPDF(ctx, req, pdfBytes, docpreview.EngineLibreOfficeCLI, ver, profileHash, meta), nil
		}
		lastExternalErr = err
		if !cfg.FailoverToBuiltin {
			if lastExternalErr == nil {
				lastExternalErr = docpreview.ErrConverterUnavailable
			}
			return docpreview.ConvertResult{ErrorCode: docpreview.ClassifyErrorCode(lastExternalErr)}, lastExternalErr
		}

	case docpreview.StrategyBuiltinOnly:
		// Proceed directly to structured pure-Go builtin renderer.

	case docpreview.StrategyClientOnly:
		return docpreview.ConvertResult{ErrorCode: docpreview.ErrorCodeClientOnly}, docpreview.ErrUnsupportedFormat
	}

	// Pure-Go zero-dependency structured PDF rendering fallback.
	txt, err := ExtractText(req.Data, req.MIMEType, req.Filename)
	if err != nil {
		return docpreview.ConvertResult{ErrorCode: docpreview.ClassifyErrorCode(err)}, err
	}
	pdfBytes, err := renderStructuredBuiltinPDF(req.Data, req.MIMEType, req.Filename, txt, req.MaxPages, cfg.CJKFontPath)
	if err != nil {
		return docpreview.ConvertResult{ErrorCode: docpreview.ClassifyErrorCode(err)}, err
	}
	pdfBytes = LinearizePDF(ctx, pdfBytes)
	pages, pErr := PageCount(ctx, pdfBytes)
	if pErr != nil {
		pages = 1
	}
	meta.PageCount = pages
	return docpreview.ConvertResult{
		PDF:               pdfBytes,
		PageCount:         pages,
		ExtractedText:     txt,
		Engine:            docpreview.EngineBuiltin,
		EngineVersion:     "builtin-v3",
		RenderProfileHash: profileHash,
		Metadata:          meta,
	}, nil
}

func effectiveConversionStrategy(cfg docpreview.RuntimeSettings) string {
	switch strings.ToLower(strings.TrimSpace(cfg.ConversionStrategy)) {
	case docpreview.StrategyExternalPreferred:
		return docpreview.StrategyExternalPreferred
	case docpreview.StrategyExternalRequired:
		return docpreview.StrategyExternalRequired
	case docpreview.StrategyLibreOfficeCLI:
		return docpreview.StrategyLibreOfficeCLI
	case docpreview.StrategyBuiltinOnly:
		return docpreview.StrategyBuiltinOnly
	case docpreview.StrategyClientOnly:
		return docpreview.StrategyClientOnly
	}
	if cfg.EnableExternalFallback && cfg.ExternalServiceURL != "" {
		return docpreview.StrategyExternalPreferred
	}
	return docpreview.StrategyBuiltinOnly
}

func (e *Engine) finalizeConvertedPDF(
	ctx context.Context,
	req docpreview.ConvertRequest,
	pdfBytes []byte,
	engineName, engineVersion, profileHash string,
	meta docpreview.DocumentMeta,
) docpreview.ConvertResult {
	pdfBytes = LinearizePDF(ctx, pdfBytes)
	pages, pErr := PageCount(ctx, pdfBytes)
	if pErr != nil {
		pages = 1
	}
	meta.PageCount = pages
	txt, _ := ExtractText(req.Data, req.MIMEType, req.Filename)
	if txt == "" {
		txt, _ = ExtractText(pdfBytes, "application/pdf", req.Filename+".pdf")
	}
	return docpreview.ConvertResult{
		PDF:               pdfBytes,
		PageCount:         pages,
		ExtractedText:     txt,
		Engine:            engineName,
		EngineVersion:     engineVersion,
		RenderProfileHash: profileHash,
		Metadata:          meta,
	}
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
	return watermarkImageWithFont(ctx, req, cfg.CJKFontPath, e.tileCache)
}

func (e *Engine) GenerateThumbnail(ctx context.Context, req docpreview.ThumbnailRequest) (docpreview.ThumbnailResult, error) {
	return e.generateThumbnailWithRasterizer(ctx, req)
}

func (e *Engine) ExtractText(ctx context.Context, data []byte, mimeType, filename string) (string, error) {
	res, err := e.ExtractTextWithOCR(ctx, data, mimeType, filename)
	return res.Text, err
}

// ProbeExternal checks connectivity, LibreOffice submodule health, and version of Gotenberg.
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
			Engine:     docpreview.EngineGotenberg,
			Message:    "external conversion service url not configured",
		}, nil
	}
	if e.httpClient == nil {
		err := errors.New("outbound safe http client unavailable")
		return docpreview.ProbeResult{Configured: true, Healthy: false, Engine: docpreview.EngineGotenberg, Message: err.Error()}, err
	}
	timeout := time.Duration(min(cfg.ExternalTimeoutSeconds, 15)) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, cfg.ExternalServiceURL+"/health", nil)
	if err != nil {
		return docpreview.ProbeResult{Configured: true, Healthy: false, Engine: docpreview.EngineGotenberg, Message: err.Error()}, err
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
			Engine:     docpreview.EngineGotenberg,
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
	submodules := make(map[string]string)

	if len(body) > 0 {
		var parsed struct {
			Status  string `json:"status"`
			Version string `json:"version"`
			Details map[string]struct {
				Status string `json:"status"`
			} `json:"details"`
		}
		if json.Unmarshal(body, &parsed) == nil {
			version = strings.TrimSpace(parsed.Version)
			if parsed.Status != "" {
				msg = parsed.Status
				if !strings.EqualFold(parsed.Status, "up") && !strings.EqualFold(parsed.Status, "ok") {
					healthy = false
				}
			}
			for modName, mod := range parsed.Details {
				st := strings.TrimSpace(mod.Status)
				if st != "" {
					submodules[modName] = st
				}
			}
			if loStatus, ok := submodules["libreoffice"]; ok && !strings.EqualFold(loStatus, "up") && !strings.EqualFold(loStatus, "ok") {
				healthy = false
				msg = "gotenberg libreoffice submodule status: " + loStatus
			}
		}
	}

	// Gotenberg 8/9 exposes plain-text version on GET /version when omitted from /health.
	if healthy && version == "" {
		if v := e.fetchGotenbergVersion(reqCtx, cfg); v != "" {
			version = v
		}
	}
	if version != "" {
		e.recordGotenbergVersion(cfg.ExternalServiceURL, version)
	}

	if !healthy && msg == "ok" {
		msg = fmt.Sprintf("external converter returned status %d", resp.StatusCode)
	}
	if len(submodules) == 0 {
		submodules = nil
	}
	res := docpreview.ProbeResult{
		Configured: true,
		Healthy:    healthy,
		StatusCode: resp.StatusCode,
		LatencyMs:  latency,
		Engine:     docpreview.EngineGotenberg,
		Version:    version,
		Message:    msg,
		Submodules: submodules,
	}
	if !healthy {
		return res, errors.New(msg)
	}
	return res, nil
}

func (e *Engine) fetchGotenbergVersion(ctx context.Context, cfg docpreview.RuntimeSettings) string {
	vCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(vCtx, http.MethodGet, cfg.ExternalServiceURL+"/version", nil)
	if err != nil {
		return ""
	}
	if cfg.ExternalServiceToken != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.ExternalServiceToken)
	}
	resp, err := e.httpClient.DoWithPolicy(req, cfg.AllowedInternalCIDRs, true)
	if err != nil {
		return ""
	}
	defer func() {
		// Release Gotenberg version response body after reading bounded version string.
		_ = resp.Body.Close()
	}()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ""
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 128))
	if err != nil {
		return ""
	}
	ver := strings.TrimSpace(string(raw))
	if strings.HasPrefix(ver, "{") || strings.Contains(ver, "<") {
		return ""
	}
	return ver
}

func (e *Engine) recordGotenbergVersion(endpoint, version string) {
	if endpoint == "" || version == "" {
		return
	}
	e.verMu.Lock()
	if e.detectedGotenbergVer == nil {
		e.detectedGotenbergVer = make(map[string]string)
	}
	e.detectedGotenbergVer[endpoint] = version
	e.verMu.Unlock()
}

func (e *Engine) cachedGotenbergVersion(endpoint string) string {
	e.verMu.RLock()
	defer e.verMu.RUnlock()
	if e.detectedGotenbergVer == nil {
		return ""
	}
	return e.detectedGotenbergVer[endpoint]
}

func (e *Engine) ExtractPagePDF(ctx context.Context, pdfBytes []byte, page int) ([]byte, error) {
	return ExtractPagePDF(ctx, pdfBytes, page)
}

func (e *Engine) PageCount(ctx context.Context, pdfBytes []byte) (int, error) {
	return PageCount(ctx, pdfBytes)
}

func (e *Engine) effectiveSettings(ctx context.Context) docpreview.RuntimeSettings {
	out := docpreview.RuntimeSettings{
		ExternalServiceURL:             e.fallbackURL,
		ExternalServiceToken:           e.fallbackTok,
		ExternalTimeoutSeconds:         60,
		AllowedInternalCIDRs:           e.defaultAllowedInternalCIDRs,
		EnableExternalFallback:         e.fallbackURL != "",
		CJKFontPath:                    e.defaultCJKFontPath,
		ConversionStrategy:             docpreview.StrategyExternalPreferred,
		FailoverToBuiltin:              true,
		MaxSourceSizeMB:                64,
		MaxConcurrentConversions:       4,
		GotenbergAPIVersion:            "auto",
		GotenbergLandscapeSpreadsheets: true,
		GotenbergSinglePageSheets:      false,
		GotenbergNativeBookmarks:       true,
		RasterizerDriver:               docpreview.RasterDriverDisabled,
		RasterizerDPI:                  150,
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
		if strings.TrimSpace(loaded.ConversionStrategy) != "" {
			out.ConversionStrategy = strings.TrimSpace(loaded.ConversionStrategy)
			out.FailoverToBuiltin = loaded.FailoverToBuiltin
			out.GotenbergLandscapeSpreadsheets = loaded.GotenbergLandscapeSpreadsheets
			out.GotenbergSinglePageSheets = loaded.GotenbergSinglePageSheets
			out.GotenbergNativeBookmarks = loaded.GotenbergNativeBookmarks
		} else if !loaded.EnableExternalFallback && out.ExternalServiceURL == "" {
			out.ConversionStrategy = docpreview.StrategyBuiltinOnly
		}
		if loaded.MaxSourceSizeMB > 0 {
			out.MaxSourceSizeMB = loaded.MaxSourceSizeMB
		}
		if loaded.MaxConcurrentConversions > 0 {
			out.MaxConcurrentConversions = loaded.MaxConcurrentConversions
		}
		if strings.TrimSpace(loaded.LibreOfficeBinPath) != "" {
			out.LibreOfficeBinPath = strings.TrimSpace(loaded.LibreOfficeBinPath)
		}
		if strings.TrimSpace(loaded.GotenbergAPIVersion) != "" {
			out.GotenbergAPIVersion = strings.TrimSpace(loaded.GotenbergAPIVersion)
		}
		if strings.TrimSpace(loaded.GotenbergPDFA) != "" {
			out.GotenbergPDFA = strings.TrimSpace(loaded.GotenbergPDFA)
		}
		if loaded.GotenbergImageMaxDPI > 0 {
			out.GotenbergImageMaxDPI = loaded.GotenbergImageMaxDPI
		}
		if loaded.GotenbergImageQuality > 0 {
			out.GotenbergImageQuality = loaded.GotenbergImageQuality
		}
		if strings.TrimSpace(loaded.RasterizerDriver) != "" {
			out.RasterizerDriver = strings.TrimSpace(loaded.RasterizerDriver)
		}
		if strings.TrimSpace(loaded.RasterizerBinPath) != "" {
			out.RasterizerBinPath = strings.TrimSpace(loaded.RasterizerBinPath)
		}
		if strings.TrimSpace(loaded.RasterizerEndpoint) != "" {
			out.RasterizerEndpoint = strings.TrimRight(strings.TrimSpace(loaded.RasterizerEndpoint), "/")
		}
		if strings.TrimSpace(loaded.RasterizerToken) != "" {
			out.RasterizerToken = strings.TrimSpace(loaded.RasterizerToken)
		}
		if loaded.RasterizerDPI > 0 {
			out.RasterizerDPI = loaded.RasterizerDPI
		}
		if len(loaded.EnabledFormats) > 0 {
			out.EnabledFormats = loaded.EnabledFormats
		}
		if len(loaded.DisabledFormats) > 0 {
			out.DisabledFormats = loaded.DisabledFormats
		}
	}
	return out
}

func (e *Engine) circuitBreakerFor(endpoint string) *gobreaker.CircuitBreaker[[]byte] {
	e.cbMu.Lock()
	defer e.cbMu.Unlock()
	if e.gotenbergCB == nil || e.gotenbergCBURL != endpoint {
		e.gotenbergCBURL = endpoint
		e.gotenbergCB = gobreaker.NewCircuitBreaker[[]byte](gobreaker.Settings{
			Name:        "gotenberg:" + endpoint,
			MaxRequests: 2,
			Interval:    30 * time.Second,
			Timeout:     20 * time.Second,
			ReadyToTrip: func(counts gobreaker.Counts) bool {
				return counts.ConsecutiveFailures >= 5
			},
			IsSuccessful: func(err error) bool {
				if err == nil {
					return true
				}
				// Client-document errors (4xx, encrypted, corrupted) should not trip the service circuit breaker.
				return errors.Is(err, docpreview.ErrPasswordProtected) ||
					errors.Is(err, docpreview.ErrCorruptedArchive) ||
					errors.Is(err, docpreview.ErrUnsupportedFormat)
			},
		})
	}
	return e.gotenbergCB
}

func (e *Engine) resolveGotenbergAPIVersion(cfg docpreview.RuntimeSettings) (apiVer, detectedVer string) {
	detectedVer = e.cachedGotenbergVersion(cfg.ExternalServiceURL)
	switch strings.ToLower(strings.TrimSpace(cfg.GotenbergAPIVersion)) {
	case "v9":
		return "v9", detectedVer
	case "v8":
		return "v8", detectedVer
	default:
		trimmed := strings.TrimPrefix(strings.ToLower(detectedVer), "v")
		if strings.HasPrefix(trimmed, "9.") {
			return "v9", detectedVer
		}
		return "v8", detectedVer
	}
}

func (e *Engine) convertViaExternalService(ctx context.Context, cfg docpreview.RuntimeSettings, req docpreview.ConvertRequest) ([]byte, string, error) {
	apiVer, detectedVer := e.resolveGotenbergAPIVersion(cfg)
	cb := e.circuitBreakerFor(cfg.ExternalServiceURL)
	pdfBytes, err := cb.Execute(func() ([]byte, error) {
		return e.doGotenbergConvert(ctx, cfg, req, apiVer)
	})
	if err != nil {
		if errors.Is(err, gobreaker.ErrOpenState) || errors.Is(err, gobreaker.ErrTooManyRequests) {
			return nil, detectedVer, fmt.Errorf("%w: gotenberg circuit breaker open", docpreview.ErrConverterUnavailable)
		}
		return nil, detectedVer, err
	}
	verLabel := detectedVer
	if verLabel == "" {
		verLabel = "gotenberg-" + apiVer
	}
	return pdfBytes, verLabel, nil
}

func (e *Engine) doGotenbergConvert(ctx context.Context, cfg docpreview.RuntimeSettings, req docpreview.ConvertRequest, apiVer string) ([]byte, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	filename := strings.TrimSpace(req.Filename)
	if filename == "" {
		filename = "document.bin"
	}
	part, err := mw.CreateFormFile("files", "document"+safeInputExt(filename))
	if err != nil {
		return nil, err
	}
	if _, err := part.Write(req.Data); err != nil {
		return nil, err
	}

	group := ClassifyFormatGroup(req.MIMEType, req.Filename)
	if group == FormatGroupSpreadsheet {
		if cfg.GotenbergLandscapeSpreadsheets {
			if err := mw.WriteField("landscape", "true"); err != nil {
				return nil, err
			}
		}
		if cfg.GotenbergSinglePageSheets {
			if err := mw.WriteField("singlePageSheets", "true"); err != nil {
				return nil, err
			}
		}
	}
	if cfg.GotenbergNativeBookmarks {
		if err := mw.WriteField("exportBookmarks", "true"); err != nil {
			return nil, err
		}
		if apiVer == "v9" {
			if err := mw.WriteField("exportOutline", "true"); err != nil {
				return nil, err
			}
		}
	}
	if pdfa := strings.TrimSpace(cfg.GotenbergPDFA); pdfa != "" {
		if apiVer == "v9" && strings.EqualFold(pdfa, "PDF/A-1b") {
			pdfa = "PDF/A-2b"
		}
		if err := mw.WriteField("pdfa", pdfa); err != nil {
			return nil, err
		}
	}
	if cfg.GotenbergImageMaxDPI > 0 {
		dpiStr := fmt.Sprintf("%d", cfg.GotenbergImageMaxDPI)
		if apiVer == "v9" {
			if err := mw.WriteField("nativeReduceImageResolution", "true"); err != nil {
				return nil, err
			}
			if err := mw.WriteField("nativeMaxImageResolution", dpiStr); err != nil {
				return nil, err
			}
		} else {
			if err := mw.WriteField("reduceImageResolution", "true"); err != nil {
				return nil, err
			}
			if err := mw.WriteField("maxImageResolution", dpiStr); err != nil {
				return nil, err
			}
		}
	}
	if cfg.GotenbergImageQuality > 0 && cfg.GotenbergImageQuality <= 100 {
		qStr := fmt.Sprintf("%d", cfg.GotenbergImageQuality)
		if apiVer == "v9" {
			if err := mw.WriteField("nativeLosslessImageCompression", "false"); err != nil {
				return nil, err
			}
			if err := mw.WriteField("nativeQuality", qStr); err != nil {
				return nil, err
			}
		} else {
			if err := mw.WriteField("losslessImageCompression", "false"); err != nil {
				return nil, err
			}
			if err := mw.WriteField("quality", qStr); err != nil {
				return nil, err
			}
		}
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
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(reqCtx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("%w: %v", docpreview.ErrConversionTimeout, err)
		}
		return nil, fmt.Errorf("%w: %v", docpreview.ErrConverterUnavailable, err)
	}
	defer func() {
		// Release HTTP response body after reading converted PDF stream.
		_ = resp.Body.Close()
	}()
	if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		msg := strings.ToLower(string(errBody))
		if strings.Contains(msg, "password") || strings.Contains(msg, "encrypt") {
			return nil, docpreview.ErrPasswordProtected
		}
		return nil, fmt.Errorf("%w: gotenberg rejected document (%d)", docpreview.ErrCorruptedArchive, resp.StatusCode)
	}
	if resp.StatusCode == http.StatusGatewayTimeout || resp.StatusCode == http.StatusRequestTimeout {
		return nil, docpreview.ErrConversionTimeout
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%w: external document converter returned status %d", docpreview.ErrConverterUnavailable, resp.StatusCode)
	}
	pdfBytes, err := io.ReadAll(io.LimitReader(resp.Body, 128<<20))
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		return nil, fmt.Errorf("%w: external converter returned non-pdf payload", docpreview.ErrConverterUnavailable)
	}
	return pdfBytes, nil
}

// RunSmokeTest executes an end-to-end sample document conversion diagnostic using either
// caller-supplied sample bytes or a generated CJK + table/slide sample matching the requested format.
func (e *Engine) RunSmokeTest(ctx context.Context, req docpreview.SmokeTestRequest) (docpreview.SmokeTestResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	format := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(req.Format), "."))
	if format == "" {
		format = "docx"
	}
	data := req.Data
	filename := strings.TrimSpace(req.Filename)
	mimeType := ""

	if len(data) == 0 {
		var err error
		switch format {
		case "xlsx":
			filename = "smoke-test.xlsx"
			mimeType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
			data, err = buildSampleXLSX()
		case "pptx":
			filename = "smoke-test.pptx"
			mimeType = "application/vnd.openxmlformats-officedocument.presentationml.presentation"
			data, err = buildSamplePPTX()
		default:
			format = "docx"
			filename = "smoke-test.docx"
			mimeType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
			data, err = buildSampleDOCX()
		}
		if err != nil {
			return docpreview.SmokeTestResult{
				Format:   format,
				Filename: filename,
				Healthy:  false,
				Message:  err.Error(),
			}, err
		}
	} else {
		if filename == "" {
			filename = "smoke-test." + format
		}
	}

	start := time.Now()
	convRes, err := e.ConvertToPDF(ctx, docpreview.ConvertRequest{
		Data:     data,
		Filename: filename,
		MIMEType: mimeType,
		MaxPages: 20,
	})
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return docpreview.SmokeTestResult{
			Format:    format,
			Filename:  filename,
			Healthy:   false,
			Engine:    convRes.Engine,
			LatencyMs: latency,
			ErrorCode: docpreview.ClassifyErrorCode(err),
			Message:   err.Error(),
		}, nil
	}

	cfg := e.effectiveSettings(ctx)
	var warnings []string
	if convRes.Engine == docpreview.EngineBuiltin && effectiveConversionStrategy(cfg) != docpreview.StrategyBuiltinOnly {
		warnings = append(warnings, "fell back to built-in pure-Go renderer; external high-fidelity engine was unavailable")
	}

	var previewPNG []byte
	if thumb, tErr := e.GenerateThumbnail(ctx, docpreview.ThumbnailRequest{
		Data:        data,
		Filename:    filename,
		MIMEType:    mimeType,
		RenderedPDF: convRes.PDF,
		MaxWidth:    480,
		MaxHeight:   360,
	}); tErr == nil {
		previewPNG = thumb.Data
	}

	return docpreview.SmokeTestResult{
		Format:               format,
		Filename:             filename,
		Healthy:              true,
		Engine:               convRes.Engine,
		EngineVersion:        convRes.EngineVersion,
		LatencyMs:            latency,
		PageCount:            convRes.PageCount,
		PDFSizeBytes:         int64(len(convRes.PDF)),
		ExtractedTextSnippet: trimRunes(strings.TrimSpace(convRes.ExtractedText), 400),
		PreviewPNG:           previewPNG,
		Message:              "ok",
		Warnings:             warnings,
	}, nil
}

func buildSampleDOCX() ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		"_rels/.rels":         `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/document.xml": `<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` +
			`<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Kanri Office Preview Smoke Test / 预览冒烟测试</w:t></w:r></w:p>` +
			`<w:p><w:r><w:t>Read-only rendering validation with 中文、日本語、한국어 and table layout.</w:t></w:r></w:p>` +
			`<w:tbl><w:tr><w:tc><w:p><w:r><w:t>Metric</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Value</w:t></w:r></w:p></w:tc></w:tr>` +
			`<w:tr><w:tc><w:p><w:r><w:t>Engine Check</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>PASS</w:t></w:r></w:p></w:tc></w:tr></w:tbl>` +
			`</w:body></w:document>`,
	}
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(w, content); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func buildSampleXLSX() ([]byte, error) {
	f := excelize.NewFile()
	defer func() {
		// Release in-memory sample workbook after serializing to buffer.
		_ = f.Close()
	}()
	sheet := f.GetSheetName(0)
	_ = f.SetSheetName(sheet, "Summary")
	_ = f.SetCellValue("Summary", "A1", "Quarter")
	_ = f.SetCellValue("Summary", "B1", "Revenue / 营收")
	_ = f.SetCellValue("Summary", "C1", "Status")
	_ = f.SetCellValue("Summary", "A2", "Q1")
	_ = f.SetCellValue("Summary", "B2", 125000)
	_ = f.SetCellValue("Summary", "C2", "Verified")
	_ = f.SetCellValue("Summary", "A3", "Q2")
	_ = f.SetCellValue("Summary", "B3", 148500)
	_ = f.SetCellValue("Summary", "C3", "Verified")
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func buildSamplePPTX() ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/ppt/presentation.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"/><Override PartName="/ppt/slides/slide1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slide+xml"/><Override PartName="/ppt/notesSlides/notesSlide1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.notesSlide+xml"/></Types>`,
		"_rels/.rels":         `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="ppt/presentation.xml"/></Relationships>`,
		"ppt/presentation.xml": `<?xml version="1.0" encoding="UTF-8"?><p:presentation xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"><p:sldSz cx="12192000" cy="6858000"/></p:presentation>`,
		"ppt/slides/slide1.xml": `<?xml version="1.0" encoding="UTF-8"?><p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree>` +
			`<p:sp><p:nvSpPr><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:r><a:t>Kanri Presentation Smoke Test / 演示文稿测试</a:t></a:r></a:p></p:txBody></p:sp>` +
			`<p:sp><p:nvSpPr><p:nvPr/></p:nvSpPr><p:txBody><a:p><a:r><a:t>Read-only 16:9 slide verification</a:t></a:r></a:p></p:txBody></p:sp>` +
			`</p:spTree></p:cSld></p:sld>`,
		"ppt/slides/_rels/slide1.xml.rels": `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/notesSlide" Target="../notesSlides/notesSlide1.xml"/></Relationships>`,
		"ppt/notesSlides/notesSlide1.xml":  `<?xml version="1.0" encoding="UTF-8"?><p:notes xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>Speaker note for smoke test verification.</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:notes>`,
	}
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(w, content); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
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
