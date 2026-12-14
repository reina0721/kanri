package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	_ "golang.org/x/image/webp"
)

func resolveRasterizerBinary(driver, configured string) (string, error) {
	configured = strings.TrimSpace(configured)
	if configured != "" {
		if lp, err := exec.LookPath(configured); err == nil {
			return lp, nil
		}
		if fi, err := os.Stat(configured); err == nil && !fi.IsDir() {
			return configured, nil
		}
		return "", fmt.Errorf("%w: rasterizer binary not found at %s", docpreview.ErrConverterUnavailable, configured)
	}
	var candidates []string
	switch driver {
	case docpreview.RasterDriverPDFToPPMCLI:
		candidates = []string{"pdftoppm", "pdftoppm.exe"}
	case docpreview.RasterDriverMuToolCLI:
		candidates = []string{"mutool", "mutool.exe"}
	default:
		return "", fmt.Errorf("%w: unsupported rasterizer driver %q", docpreview.ErrConverterUnavailable, driver)
	}
	for _, c := range candidates {
		if lp, err := exec.LookPath(c); err == nil {
			return lp, nil
		}
	}
	return "", fmt.Errorf("%w: %s binary not found in PATH", docpreview.ErrConverterUnavailable, driver)
}

// RasterizerAvailable reports whether an active PDF-to-raster backend (CLI or HTTP) is ready.
func (e *Engine) RasterizerAvailable(ctx context.Context) bool {
	cfg := e.effectiveSettings(ctx)
	switch strings.ToLower(strings.TrimSpace(cfg.RasterizerDriver)) {
	case docpreview.RasterDriverPDFToPPMCLI, docpreview.RasterDriverMuToolCLI:
		_, err := resolveRasterizerBinary(cfg.RasterizerDriver, cfg.RasterizerBinPath)
		return err == nil
	case docpreview.RasterDriverHTTP:
		return strings.TrimSpace(cfg.RasterizerEndpoint) != "" && e.httpClient != nil
	default:
		return false
	}
}

// RasterizePDFPage renders one 1-based PDF page into a raster PNG/WebP image
// via the configured rasterizer backend (pdftoppm CLI, mutool CLI, or safe HTTP service).
func (e *Engine) RasterizePDFPage(ctx context.Context, req docpreview.RasterPageRequest) (res docpreview.RasterPageResult, retErr error) {
	defer recoverEnginePanic("RasterizePDFPage", &retErr)

	if ctx == nil {
		ctx = context.Background()
	}
	if len(req.PDF) == 0 || req.Page < 1 {
		return docpreview.RasterPageResult{}, errors.New("invalid rasterize request")
	}
	cfg := e.effectiveSettings(ctx)
	dpi := req.DPI
	if dpi <= 0 {
		dpi = cfg.RasterizerDPI
	}
	if dpi < 72 {
		dpi = 72
	}
	if dpi > 300 {
		dpi = 300
	}

	driver := strings.ToLower(strings.TrimSpace(cfg.RasterizerDriver))
	switch driver {
	case docpreview.RasterDriverPDFToPPMCLI:
		return e.rasterizeViaPDFToPPM(ctx, cfg, req.PDF, req.Page, dpi)
	case docpreview.RasterDriverMuToolCLI:
		return e.rasterizeViaMuTool(ctx, cfg, req.PDF, req.Page, dpi)
	case docpreview.RasterDriverHTTP:
		return e.rasterizeViaHTTP(ctx, cfg, req.PDF, req.Page, dpi)
	default:
		return docpreview.RasterPageResult{}, fmt.Errorf("%w: rasterizer driver disabled", docpreview.ErrConverterUnavailable)
	}
}

func (e *Engine) rasterizeViaPDFToPPM(ctx context.Context, cfg docpreview.RuntimeSettings, pdfBytes []byte, page, dpi int) (docpreview.RasterPageResult, error) {
	binPath, err := resolveRasterizerBinary(docpreview.RasterDriverPDFToPPMCLI, cfg.RasterizerBinPath)
	if err != nil {
		return docpreview.RasterPageResult{}, err
	}
	tmpDir, err := os.MkdirTemp("", "kanri-pdftoppm-*")
	if err != nil {
		return docpreview.RasterPageResult{}, err
	}
	defer func() {
		// Remove ephemeral pdftoppm scratch directory after page rasterization finishes.
		_ = os.RemoveAll(tmpDir)
	}()
	inPath := filepath.Join(tmpDir, "in.pdf")
	outPrefix := filepath.Join(tmpDir, "out")
	if err := os.WriteFile(inPath, pdfBytes, 0o600); err != nil {
		return docpreview.RasterPageResult{}, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	args := []string{
		"-png",
		"-r", strconv.Itoa(dpi),
		"-f", strconv.Itoa(page),
		"-l", strconv.Itoa(page),
		"-singlefile",
		inPath,
		outPrefix,
	}
	var stderrBuf bytes.Buffer
	cmd := exec.CommandContext(reqCtx, binPath, args...)
	cmd.Stderr = &stderrBuf
	if err := cmd.Run(); err != nil {
		if errors.Is(reqCtx.Err(), context.DeadlineExceeded) {
			return docpreview.RasterPageResult{}, docpreview.ErrConversionTimeout
		}
		return docpreview.RasterPageResult{}, fmt.Errorf("pdftoppm failed: %w (%s)", err, trimRunes(stderrBuf.String(), 200))
	}
	return readRasterOutputFile(outPrefix + ".png")
}

func (e *Engine) rasterizeViaMuTool(ctx context.Context, cfg docpreview.RuntimeSettings, pdfBytes []byte, page, dpi int) (docpreview.RasterPageResult, error) {
	binPath, err := resolveRasterizerBinary(docpreview.RasterDriverMuToolCLI, cfg.RasterizerBinPath)
	if err != nil {
		return docpreview.RasterPageResult{}, err
	}
	tmpDir, err := os.MkdirTemp("", "kanri-mutool-*")
	if err != nil {
		return docpreview.RasterPageResult{}, err
	}
	defer func() {
		// Remove ephemeral mutool scratch directory after page rasterization finishes.
		_ = os.RemoveAll(tmpDir)
	}()
	inPath := filepath.Join(tmpDir, "in.pdf")
	outPath := filepath.Join(tmpDir, "out.png")
	if err := os.WriteFile(inPath, pdfBytes, 0o600); err != nil {
		return docpreview.RasterPageResult{}, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	args := []string{
		"draw",
		"-F", "png",
		"-r", strconv.Itoa(dpi),
		"-o", outPath,
		inPath,
		strconv.Itoa(page),
	}
	var stderrBuf bytes.Buffer
	cmd := exec.CommandContext(reqCtx, binPath, args...)
	cmd.Stderr = &stderrBuf
	if err := cmd.Run(); err != nil {
		if errors.Is(reqCtx.Err(), context.DeadlineExceeded) {
			return docpreview.RasterPageResult{}, docpreview.ErrConversionTimeout
		}
		return docpreview.RasterPageResult{}, fmt.Errorf("mutool failed: %w (%s)", err, trimRunes(stderrBuf.String(), 200))
	}
	return readRasterOutputFile(outPath)
}

func readRasterOutputFile(path string) (docpreview.RasterPageResult, error) {
	f, err := os.Open(path)
	if err != nil {
		return docpreview.RasterPageResult{}, err
	}
	defer func() {
		// Release file descriptor after reading rasterized page output.
		_ = f.Close()
	}()
	raw, err := io.ReadAll(io.LimitReader(f, 32<<20))
	if err != nil {
		return docpreview.RasterPageResult{}, err
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return docpreview.RasterPageResult{}, fmt.Errorf("invalid rasterized page image: %w", err)
	}
	mimeType := "image/png"
	if format == "jpeg" {
		mimeType = "image/jpeg"
	} else if format == "webp" {
		mimeType = "image/webp"
	}
	return docpreview.RasterPageResult{
		Data:     raw,
		MIMEType: mimeType,
		Width:    cfg.Width,
		Height:   cfg.Height,
	}, nil
}

func (e *Engine) rasterizeViaHTTP(ctx context.Context, cfg docpreview.RuntimeSettings, pdfBytes []byte, page, dpi int) (docpreview.RasterPageResult, error) {
	ep := strings.TrimRight(strings.TrimSpace(cfg.RasterizerEndpoint), "/")
	if ep == "" || e.httpClient == nil {
		return docpreview.RasterPageResult{}, fmt.Errorf("%w: rasterizer http endpoint unavailable", docpreview.ErrConverterUnavailable)
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "document.pdf")
	if err != nil {
		return docpreview.RasterPageResult{}, err
	}
	if _, err := part.Write(pdfBytes); err != nil {
		return docpreview.RasterPageResult{}, err
	}
	if err := mw.WriteField("page", strconv.Itoa(page)); err != nil {
		return docpreview.RasterPageResult{}, err
	}
	if err := mw.WriteField("dpi", strconv.Itoa(dpi)); err != nil {
		return docpreview.RasterPageResult{}, err
	}
	if err := mw.Close(); err != nil {
		return docpreview.RasterPageResult{}, err
	}

	timeout := time.Duration(cfg.ExternalTimeoutSeconds) * time.Second
	if timeout <= 0 || timeout > 45*time.Second {
		timeout = 30 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, ep+"/render", &body)
	if err != nil {
		return docpreview.RasterPageResult{}, err
	}
	httpReq.Header.Set("Content-Type", mw.FormDataContentType())
	if tok := strings.TrimSpace(cfg.RasterizerToken); tok != "" {
		httpReq.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := e.httpClient.DoWithPolicy(httpReq, cfg.AllowedInternalCIDRs, true)
	if err != nil {
		return docpreview.RasterPageResult{}, err
	}
	defer func() {
		// Release HTTP response body after reading rasterized page image.
		_ = resp.Body.Close()
	}()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return docpreview.RasterPageResult{}, fmt.Errorf("rasterizer http service returned status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return docpreview.RasterPageResult{}, err
	}
	imgCfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return docpreview.RasterPageResult{}, fmt.Errorf("invalid rasterizer http image: %w", err)
	}
	mimeType := "image/png"
	switch format {
	case "jpeg":
		mimeType = "image/jpeg"
	case "webp":
		mimeType = "image/webp"
	}
	return docpreview.RasterPageResult{
		Data:     raw,
		MIMEType: mimeType,
		Width:    imgCfg.Width,
		Height:   imgCfg.Height,
	}, nil
}

// ProbeRasterizer verifies availability and latency of the configured PDF rasterizer.
func (e *Engine) ProbeRasterizer(ctx context.Context, candidate docpreview.RuntimeSettings) (docpreview.ProbeResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	active := e.effectiveSettings(ctx)
	cfg := active
	if d := strings.ToLower(strings.TrimSpace(candidate.RasterizerDriver)); d != "" {
		cfg.RasterizerDriver = d
	}
	if b := strings.TrimSpace(candidate.RasterizerBinPath); b != "" {
		cfg.RasterizerBinPath = b
	}
	endpointChanged := false
	if ep := strings.TrimRight(strings.TrimSpace(candidate.RasterizerEndpoint), "/"); ep != "" {
		endpointChanged = ep != active.RasterizerEndpoint
		cfg.RasterizerEndpoint = ep
	}
	if endpointChanged {
		// Never forward saved rasterizer bearer token to a different candidate endpoint.
		cfg.RasterizerToken = ""
	}
	if tok := strings.TrimSpace(candidate.RasterizerToken); tok != "" {
		cfg.RasterizerToken = tok
	}
	if len(candidate.AllowedInternalCIDRs) > 0 {
		cfg.AllowedInternalCIDRs = candidate.AllowedInternalCIDRs
	}

	start := time.Now()
	driver := strings.ToLower(strings.TrimSpace(cfg.RasterizerDriver))
	if driver == "" || driver == docpreview.RasterDriverDisabled {
		return docpreview.ProbeResult{
			Configured: false,
			Healthy:    false,
			LatencyMs:  time.Since(start).Milliseconds(),
			Engine:     docpreview.RasterDriverDisabled,
			Message:    "rasterizer driver disabled",
		}, nil
	}

	switch driver {
	case docpreview.RasterDriverPDFToPPMCLI, docpreview.RasterDriverMuToolCLI:
		binPath, err := resolveRasterizerBinary(driver, cfg.RasterizerBinPath)
		if err != nil {
			return docpreview.ProbeResult{
				Configured: true,
				Healthy:    false,
				LatencyMs:  time.Since(start).Milliseconds(),
				Engine:     driver,
				Message:    err.Error(),
			}, err
		}
		reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		flag := "-v"
		if driver == docpreview.RasterDriverMuToolCLI {
			flag = "-v"
		}
		out, runErr := exec.CommandContext(reqCtx, binPath, flag).CombinedOutput()
		latency := time.Since(start).Milliseconds()
		ver := strings.TrimSpace(string(out))
		// mutool -v exits 0; pdftoppm -v writes version to stderr and exits 0.
		if runErr != nil && ver == "" {
			return docpreview.ProbeResult{
				Configured: true,
				Healthy:    false,
				LatencyMs:  latency,
				Engine:     driver,
				Message:    runErr.Error(),
			}, runErr
		}
		firstLine := strings.Split(ver, "\n")[0]
		return docpreview.ProbeResult{
			Configured: true,
			Healthy:    true,
			LatencyMs:  latency,
			Engine:     driver,
			Version:    trimRunes(strings.TrimSpace(firstLine), 120),
			Message:    "ok",
		}, nil

	case docpreview.RasterDriverHTTP:
		if cfg.RasterizerEndpoint == "" {
			return docpreview.ProbeResult{
				Configured: false,
				Healthy:    false,
				LatencyMs:  time.Since(start).Milliseconds(),
				Engine:     driver,
				Message:    "rasterizer http endpoint not configured",
			}, nil
		}
		if e.httpClient == nil {
			err := errors.New("outbound safe http client unavailable")
			return docpreview.ProbeResult{Configured: true, Healthy: false, Engine: driver, Message: err.Error()}, err
		}
		reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, cfg.RasterizerEndpoint+"/health", nil)
		if err != nil {
			return docpreview.ProbeResult{Configured: true, Healthy: false, Engine: driver, Message: err.Error()}, err
		}
		if cfg.RasterizerToken != "" {
			req.Header.Set("Authorization", "Bearer "+cfg.RasterizerToken)
		}
		resp, err := e.httpClient.DoWithPolicy(req, cfg.AllowedInternalCIDRs, true)
		if err != nil {
			return docpreview.ProbeResult{
				Configured: true,
				Healthy:    false,
				LatencyMs:  time.Since(start).Milliseconds(),
				Engine:     driver,
				Message:    err.Error(),
			}, err
		}
		defer func() {
			// Release rasterizer health response body after reading status.
			_ = resp.Body.Close()
		}()
		latency := time.Since(start).Milliseconds()
		healthy := resp.StatusCode >= 200 && resp.StatusCode < 300
		msg := "ok"
		if !healthy {
			msg = fmt.Sprintf("rasterizer returned status %d", resp.StatusCode)
		}
		var retErr error
		if !healthy {
			retErr = errors.New(msg)
		}
		return docpreview.ProbeResult{
			Configured: true,
			Healthy:    healthy,
			StatusCode: resp.StatusCode,
			LatencyMs:  latency,
			Engine:     driver,
			Message:    msg,
		}, retErr
	default:
		err := fmt.Errorf("unknown rasterizer driver: %s", driver)
		return docpreview.ProbeResult{Configured: false, Healthy: false, Engine: driver, Message: err.Error()}, err
	}
}
