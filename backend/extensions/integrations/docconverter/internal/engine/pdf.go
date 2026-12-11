package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	pdfapi "github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
)

// WatermarkPDF burns a dynamic server-side diagonal watermark onto every page
// of a PDF stream in memory using pdfcpu.
func WatermarkPDF(ctx context.Context, req docpreview.WatermarkRequest) ([]byte, error) {
	return WatermarkPDFWithFont(ctx, req, "")
}

// WatermarkPDFWithFont burns a diagonal watermark onto every page of a PDF stream,
// loading a TrueType CJK font into an isolated pdfcpu font store when text contains non-ASCII runes.
func WatermarkPDFWithFont(ctx context.Context, req docpreview.WatermarkRequest, cjkFontPath string) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(req.PDF) == 0 {
		return nil, errors.New("empty pdf input")
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return req.PDF, nil
	}
	opacity := req.Opacity
	if opacity <= 0 || opacity > 1 {
		opacity = 0.25
	}
	rot := req.Rotation
	if rot == 0 {
		rot = -35
	}
	fontSize := req.FontSize
	if fontSize < 8 || fontSize > 96 {
		fontSize = 28
	}
	// Sanitize commas and newlines so pdfcpu descriptor parsing cannot be altered.
	safeText := strings.NewReplacer("\r", " ", "\n", " ", ",", " ").Replace(text)

	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	fontName := "Helvetica"
	if containsNonASCII(safeText) {
		cjkConf, resolvedFont, ok := preparePDFCPUConfigWithCJKFont(ctx, cjkFontPath)
		if !ok {
			// Fail closed rather than silently corrupting non-ASCII watermarks with Helvetica.
			return nil, ErrCJKFontUnavailable
		}
		conf = cjkConf
		fontName = resolvedFont
	}

	positions := []string{"c"}
	if req.Tiled {
		positions = []string{"tl", "c", "br"}
	}
	cur := req.PDF
	for _, pos := range positions {
		desc := fmt.Sprintf("font:%s, points:%d, scale:0.8 abs, rot:%d, op:%.2f, fillc:#666666, pos:%s", fontName, fontSize, rot, opacity, pos)
		wm, err := pdfapi.TextWatermark(ctx, safeText, desc, true, false, types.POINTS, conf)
		if err != nil {
			return nil, err
		}
		var out bytes.Buffer
		if err := pdfapi.AddWatermarks(ctx, bytes.NewReader(cur), &out, nil, wm, conf); err != nil {
			return nil, err
		}
		cur = out.Bytes()
	}
	return cur, nil
}

// PageCount returns the number of pages in a PDF byte slice.
func PageCount(ctx context.Context, pdfBytes []byte) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(pdfBytes) == 0 {
		return 0, errors.New("empty pdf input")
	}
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	return pdfapi.PageCount(ctx, bytes.NewReader(pdfBytes), conf)
}

// ExtractPagePDF extracts a single 1-based page from a PDF into a standalone PDF slice.
func ExtractPagePDF(ctx context.Context, pdfBytes []byte, page int) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(pdfBytes) == 0 || page < 1 {
		return nil, errors.New("invalid pdf page request")
	}
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	var out bytes.Buffer
	if err := pdfapi.Trim(ctx, bytes.NewReader(pdfBytes), &out, []string{strconv.Itoa(page)}, conf); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
