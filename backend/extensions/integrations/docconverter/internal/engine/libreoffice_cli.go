package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
)

func resolveLibreOfficeBinary(configured string) (string, error) {
	configured = strings.TrimSpace(configured)
	if configured != "" {
		if lp, err := exec.LookPath(configured); err == nil {
			return lp, nil
		}
		if fi, err := os.Stat(configured); err == nil && !fi.IsDir() {
			return configured, nil
		}
		return "", fmt.Errorf("%w: libreoffice binary not found at %s", docpreview.ErrConverterUnavailable, configured)
	}
	for _, candidate := range []string{"soffice", "libreoffice", "soffice.exe"} {
		if lp, err := exec.LookPath(candidate); err == nil {
			return lp, nil
		}
	}
	return "", fmt.Errorf("%w: libreoffice binary not found in PATH", docpreview.ErrConverterUnavailable)
}

func safeInputExt(filename string) string {
	ext := strings.ToLower(path.Ext(strings.TrimSpace(filename)))
	if len(ext) < 2 || len(ext) > 12 || ext[0] != '.' {
		return ".bin"
	}
	for i := 1; i < len(ext); i++ {
		c := ext[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')) {
			return ".bin"
		}
	}
	return ext
}

// convertViaLibreOfficeCLI invokes a local headless LibreOffice process with an
// isolated per-job UserInstallation profile directory and strict timeout bounds.
func (e *Engine) convertViaLibreOfficeCLI(ctx context.Context, cfg docpreview.RuntimeSettings, req docpreview.ConvertRequest) ([]byte, string, error) {
	binPath, err := resolveLibreOfficeBinary(cfg.LibreOfficeBinPath)
	if err != nil {
		return nil, "", err
	}
	tmpDir, err := os.MkdirTemp("", "kanri-lo-*")
	if err != nil {
		return nil, "", err
	}
	defer func() {
		// Remove ephemeral LibreOffice profile and conversion scratch directory after job exits.
		_ = os.RemoveAll(tmpDir)
	}()

	profileDir := filepath.Join(tmpDir, "profile")
	outDir := filepath.Join(tmpDir, "out")
	if err := os.MkdirAll(profileDir, 0o700); err != nil {
		return nil, "", err
	}
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return nil, "", err
	}

	inPath := filepath.Join(tmpDir, "input"+safeInputExt(req.Filename))
	if err := os.WriteFile(inPath, req.Data, 0o600); err != nil {
		return nil, "", err
	}

	timeout := time.Duration(cfg.ExternalTimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	profileURI := "file:///" + strings.TrimPrefix(filepath.ToSlash(profileDir), "/")
	args := []string{
		"--headless",
		"--nologo",
		"--nofirststartwizard",
		"--norestore",
		"--nolockcheck",
		"--nodefault",
		"-env:UserInstallation=" + profileURI,
		"--convert-to", "pdf",
		"--outdir", outDir,
		inPath,
	}
	cmd := exec.CommandContext(reqCtx, binPath, args...)
	cmd.Dir = tmpDir
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf
	if err := cmd.Run(); err != nil {
		if errors.Is(reqCtx.Err(), context.DeadlineExceeded) {
			return nil, "", fmt.Errorf("%w: libreoffice cli timed out", docpreview.ErrConversionTimeout)
		}
		detail := strings.TrimSpace(stderrBuf.String())
		if detail != "" {
			return nil, "", fmt.Errorf("libreoffice cli failed: %w (%s)", err, trimRunes(detail, 240))
		}
		return nil, "", fmt.Errorf("libreoffice cli failed: %w", err)
	}

	pdfPath := filepath.Join(outDir, "input.pdf")
	f, err := os.Open(pdfPath)
	if err != nil {
		// Fallback: locate the first .pdf file emitted into outDir.
		entries, rErr := os.ReadDir(outDir)
		if rErr != nil {
			return nil, "", err
		}
		for _, ent := range entries {
			if !ent.IsDir() && strings.EqualFold(filepath.Ext(ent.Name()), ".pdf") {
				f, err = os.Open(filepath.Join(outDir, ent.Name()))
				break
			}
		}
		if err != nil || f == nil {
			return nil, "", errors.New("libreoffice cli produced no pdf artifact")
		}
	}
	defer func() {
		// Release file descriptor after reading bounded PDF output.
		_ = f.Close()
	}()
	pdfBytes, err := io.ReadAll(io.LimitReader(f, 128<<20))
	if err != nil {
		return nil, "", err
	}
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		return nil, "", errors.New("libreoffice cli output is not a valid pdf")
	}
	return pdfBytes, filepath.Base(binPath), nil
}

// ProbeLibreOffice checks whether a local headless LibreOffice binary is available and executable.
func (e *Engine) ProbeLibreOffice(ctx context.Context, candidate docpreview.RuntimeSettings) (docpreview.ProbeResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	active := e.effectiveSettings(ctx)
	binCfg := strings.TrimSpace(candidate.LibreOfficeBinPath)
	if binCfg == "" {
		binCfg = strings.TrimSpace(active.LibreOfficeBinPath)
	}
	start := time.Now()
	binPath, err := resolveLibreOfficeBinary(binCfg)
	if err != nil {
		return docpreview.ProbeResult{
			Configured: binCfg != "",
			Healthy:    false,
			LatencyMs:  time.Since(start).Milliseconds(),
			Engine:     docpreview.EngineLibreOfficeCLI,
			Message:    err.Error(),
		}, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, runErr := exec.CommandContext(reqCtx, binPath, "--version").CombinedOutput()
	latency := time.Since(start).Milliseconds()
	ver := strings.TrimSpace(string(out))
	if runErr != nil {
		msg := runErr.Error()
		if ver != "" {
			msg = ver
		}
		return docpreview.ProbeResult{
			Configured: true,
			Healthy:    false,
			LatencyMs:  latency,
			Engine:     docpreview.EngineLibreOfficeCLI,
			Message:    trimRunes(msg, 240),
		}, runErr
	}
	return docpreview.ProbeResult{
		Configured: true,
		Healthy:    true,
		LatencyMs:  latency,
		Engine:     docpreview.EngineLibreOfficeCLI,
		Version:    trimRunes(ver, 120),
		Message:    "ok",
	}, nil
}
