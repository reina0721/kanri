package engine

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

var (
	qpdfOnce sync.Once
	qpdfPath string
)

// QPDFAvailable reports whether the optional qpdf CLI is available on PATH for Fast Web View PDF linearization.
func QPDFAvailable() bool {
	qpdfOnce.Do(func() {
		if p, err := exec.LookPath("qpdf"); err == nil {
			qpdfPath = p
		}
	})
	return qpdfPath != ""
}

// LinearizePDF rewrites pdfBytes into a Fast Web View (linearized) PDF using qpdf when available.
// If qpdf is not installed or fails, original pdfBytes are returned untouched.
func LinearizePDF(ctx context.Context, pdfBytes []byte) []byte {
	if len(pdfBytes) == 0 || !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) || !QPDFAvailable() {
		return pdfBytes
	}
	if ctx == nil {
		ctx = context.Background()
	}
	tmpDir, err := os.MkdirTemp("", "kanri-qpdf-*")
	if err != nil {
		return pdfBytes
	}
	defer func() {
		// Best-effort scratch directory cleanup after qpdf finishes; failure does not affect linearized bytes.
		_ = os.RemoveAll(tmpDir)
	}()
	inPath := filepath.Join(tmpDir, "in.pdf")
	outPath := filepath.Join(tmpDir, "out.pdf")
	if err := os.WriteFile(inPath, pdfBytes, 0o600); err != nil {
		return pdfBytes
	}
	runCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, qpdfPath, "--linearize", inPath, outPath)
	if err := cmd.Run(); err != nil {
		return pdfBytes
	}
	lin, err := os.ReadFile(outPath)
	if err != nil || len(lin) == 0 || !bytes.HasPrefix(lin, []byte("%PDF-")) {
		return pdfBytes
	}
	return lin
}
