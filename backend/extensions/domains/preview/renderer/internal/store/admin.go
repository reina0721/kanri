package store

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/internal/config"
)

const (
	watermarkSampleWidth       = 640
	watermarkSampleHeight      = 360
	watermarkSampleDefaultText = "CONFIDENTIAL | Kanri Preview Sample"
	watermarkSampleMaxRunes    = 200
)

// GetAdminStatus returns runtime preview/OCR configuration state, artifact breakdowns,
// format support matrix, and cached artifact metrics.
func (s *Service) GetAdminStatus(ctx context.Context) (api.AdminPreviewStatus, error) {
	if s == nil {
		return api.AdminPreviewStatus{}, api.ErrUnavailable
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	ocrCfg := cfgpkg.LoadOCR(ctx, s.runtimeCfg)

	var artifactCount int64
	var artifactTotalBytes int64
	var failedCount int64
	var sheetSnapshotCount int64
	var rasterPageCount int64
	byEngine := make(map[string]int64)
	byStatus := make(map[string]int64)

	if s.handle != nil {
		st, err := s.ds()
		if err != nil {
			return api.AdminPreviewStatus{}, err
		}
		cur, err := st.Collection(colArtifacts).Find(ctx, datastore.All())
		if err != nil {
			return api.AdminPreviewStatus{}, err
		}
		defer func() {
			// Release preview artifact cursor after admin status metric aggregation completes.
			_ = cur.Close(ctx)
		}()
		for cur.Next(ctx) {
			var doc artifactDoc
			if err := cur.Decode(&doc); err != nil {
				continue
			}
			artifactCount++
			if doc.ArtifactSizeBytes > 0 {
				artifactTotalBytes += doc.ArtifactSizeBytes
			}
			statusKey := doc.Status
			if statusKey == "" {
				statusKey = "unknown"
			}
			byStatus[statusKey]++
			if doc.Status == api.StatusFailed {
				failedCount++
			}
			engKey := doc.ConverterEngine
			if engKey == "" {
				engKey = docpreview.EngineBuiltin
			}
			byEngine[engKey]++
			if doc.SheetSnapshotBlobHash != "" {
				sheetSnapshotCount++
			}
			if rMap := decodeRasterPagesMap(doc.RasterPagesJSON); len(rMap) > 0 {
				rasterPageCount += int64(len(rMap))
			}
		}
		if err := cur.Err(); err != nil {
			return api.AdminPreviewStatus{}, err
		}
	}

	var formatMatrix []docpreview.FormatSupportEntry
	if reporter, ok := s.engine.(docpreview.FormatSupportReporter); ok {
		formatMatrix = reporter.FormatSupportMatrix(ctx)
	}
	linearizerAvail := false
	if lr, ok := s.engine.(linearizerReporter); ok {
		linearizerAvail = lr.LinearizerAvailable()
	}

	return api.AdminPreviewStatus{
		Enabled:                cfg.Enabled,
		ExternalConfigured:     cfg.ExternalServiceURL != "",
		ExternalEnabled:        cfg.EnableExternalFallback && cfg.ExternalServiceURL != "",
		ExternalURL:            cfg.ExternalServiceURL,
		ConversionStrategy:     cfg.ConversionStrategy,
		LibreOfficeConfigured:  strings.TrimSpace(cfg.LibreOfficeBinPath) != "" || cfg.ConversionStrategy == docpreview.StrategyLibreOfficeCLI,
		LibreOfficeBinPath:     cfg.LibreOfficeBinPath,
		RasterizerDriver:       cfg.RasterizerDriver,
		SecureRasterMode:       cfg.SecureRasterMode,
		OfficeClientViewerMode: cfg.OfficeClientViewerMode,
		CJKFontConfigured:      cfg.CJKFontPath != "",
		WatermarkEnabled:       cfg.WatermarkEnabled,
		WatermarkDeliveryMode:  cfg.WatermarkDeliveryMode,
		WatermarkTiled:         cfg.WatermarkTiled,
		WatermarkOpacity:       cfg.WatermarkOpacity,
		WatermarkRotation:      cfg.WatermarkRotation,
		WatermarkFontSize:      cfg.WatermarkFontSize,
		GotenbergImageMaxDPI:   cfg.GotenbergImageMaxDPI,
		GotenbergImageQuality:  cfg.GotenbergImageQuality,
		CacheEnabled:           s.sheetCache != nil || s.pageCache != nil || s.metaCache != nil,
		LinearizerAvailable:    linearizerAvail,
		SheetSnapshotCount:     sheetSnapshotCount,
		RasterPageCount:        rasterPageCount,
		OCREnabled:             ocrCfg.Enabled && ocrCfg.Driver != "disabled",
		OCRDriver:              ocrCfg.Driver,
		ArtifactCount:          artifactCount,
		ArtifactTotalBytes:     artifactTotalBytes,
		FailedCount:            failedCount,
		ByEngine:               byEngine,
		ByStatus:               byStatus,
		FormatMatrix:           formatMatrix,
	}, nil
}

// ListFailedArtifacts returns failed preview artifact records ordered newest-first.
func (s *Service) ListFailedArtifacts(ctx context.Context, limit int) (api.FailedArtifactsPage, error) {
	if s == nil {
		return api.FailedArtifactsPage{}, api.ErrUnavailable
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	st, err := s.ds()
	if err != nil {
		return api.FailedArtifactsPage{}, err
	}
	docs, err := datastore.FindAll[artifactDoc](ctx, st.Collection(colArtifacts), datastore.Eq("status", api.StatusFailed))
	if err != nil {
		return api.FailedArtifactsPage{}, err
	}
	slices.SortFunc(docs, func(a, b artifactDoc) int {
		if a.UpdatedAt > b.UpdatedAt {
			return -1
		}
		if a.UpdatedAt < b.UpdatedAt {
			return 1
		}
		return strings.Compare(a.SourceSHA256, b.SourceSHA256)
	})
	total := int64(len(docs))
	if len(docs) > limit {
		docs = docs[:limit]
	}
	items := make([]api.ArtifactStatus, 0, len(docs))
	for _, d := range docs {
		items = append(items, toArtifactStatus(d))
	}
	return api.FailedArtifactsPage{Items: items, Total: total}, nil
}

// PurgeArtifacts deletes cached preview artifacts matching the requested scope
// (builtin_only, failed_only, or all) so blobs become eligible for GC and re-rendering.
func (s *Service) PurgeArtifacts(ctx context.Context, in api.PurgeArtifactsInput) (api.PurgeArtifactsResult, error) {
	if s == nil {
		return api.PurgeArtifactsResult{}, api.ErrUnavailable
	}
	scope := strings.ToLower(strings.TrimSpace(in.Scope))
	if scope == "" {
		scope = "builtin_only"
	}
	st, err := s.ds()
	if err != nil {
		return api.PurgeArtifactsResult{}, err
	}
	col := st.Collection(colArtifacts)
	var filter datastore.Filter
	switch scope {
	case "all":
		filter = datastore.All()
	case "failed_only":
		filter = datastore.Eq("status", api.StatusFailed)
	case "builtin_only":
		all, err := datastore.FindAll[artifactDoc](ctx, col, datastore.All())
		if err != nil {
			return api.PurgeArtifactsResult{}, err
		}
		keys := make([]string, 0)
		for _, doc := range all {
			if doc.ConverterEngine == "" || doc.ConverterEngine == docpreview.EngineBuiltin {
				keys = append(keys, doc.SourceSHA256)
			}
		}
		if len(keys) == 0 {
			return api.PurgeArtifactsResult{DeletedCount: 0}, nil
		}
		var deleted int64
		const chunkSize = 500
		// rtt-guard:bounded chunked 500-item batch delete for admin builtin artifact purge
		for start := 0; start < len(keys); start += chunkSize {
			chunk := keys[start:min(start+chunkSize, len(keys))]
			n, dErr := col.DeleteMany(ctx, datastore.In("sourceSha256", chunk...))
			if dErr != nil {
				return api.PurgeArtifactsResult{DeletedCount: deleted}, dErr
			}
			deleted += n
		}
		s.purgeL1Caches()
		return api.PurgeArtifactsResult{DeletedCount: deleted}, nil
	default:
		return api.PurgeArtifactsResult{}, api.ErrInvalidInput
	}

	deleted, err := col.DeleteMany(ctx, filter)
	if err != nil {
		return api.PurgeArtifactsResult{}, err
	}
	s.purgeL1Caches()
	return api.PurgeArtifactsResult{DeletedCount: deleted}, nil
}

// RetryFailedArtifacts resets failed conversion artifacts back to pending and re-enqueues them.
func (s *Service) RetryFailedArtifacts(ctx context.Context, in api.RetryFailedInput) (api.RetryFailedResult, error) {
	if s == nil {
		return api.RetryFailedResult{}, api.ErrUnavailable
	}
	limit := in.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	page, err := s.ListFailedArtifacts(ctx, limit)
	if err != nil {
		return api.RetryFailedResult{}, err
	}
	now := clock.Now(s.clock).UnixMilli()
	retried := 0
	for _, item := range page.Items {
		if item.SourceSHA256 == "" {
			continue
		}
		if s.enqueuer != nil {
			if err := s.EnqueueRender(ctx, item.SourceSHA256, item.SourceFilename, item.SourceMIMEType); err == nil {
				// Best-effort status reset to pending once job is queued.
				_ = s.upsertArtifact(ctx, artifactDoc{
					SourceSHA256:   item.SourceSHA256,
					Status:         api.StatusPending,
					SourceFilename: item.SourceFilename,
					SourceMIMEType: item.SourceMIMEType,
					UpdatedAt:      now,
				})
				retried++
			}
		} else {
			// Synchronous fallback when job queue is absent (single-process mode).
			_, _ = s.renderBlob(ctx, "", "", item.SourceSHA256, item.SourceFilename, item.SourceMIMEType, true)
			retried++
		}
	}
	return api.RetryFailedResult{RetriedCount: retried}, nil
}

// RunSmokeTest executes an end-to-end sample document conversion diagnostic via docpreview.SmokeTester.
func (s *Service) RunSmokeTest(ctx context.Context, in api.SmokeTestInput) (docpreview.SmokeTestResult, error) {
	if s == nil || s.engine == nil {
		return docpreview.SmokeTestResult{}, api.ErrUnavailable
	}
	tester, ok := s.engine.(docpreview.SmokeTester)
	if !ok {
		return docpreview.SmokeTestResult{}, api.ErrUnavailable
	}
	return tester.RunSmokeTest(ctx, docpreview.SmokeTestRequest{
		Format:   in.Format,
		Data:     in.Data,
		Filename: in.Filename,
	})
}

// ProbeExternal tests connectivity against a candidate or saved external converter (e.g. Gotenberg),
// inheriting saved externalServiceToken and omitted fields from preview.renderer settings.
func (s *Service) ProbeExternal(ctx context.Context, in api.ProbeExternalInput) (docpreview.ProbeResult, error) {
	if s == nil || s.engine == nil {
		return docpreview.ProbeResult{}, api.ErrUnavailable
	}
	prober, ok := s.engine.(docpreview.ExternalProber)
	if !ok {
		return docpreview.ProbeResult{}, api.ErrUnavailable
	}
	saved := cfgpkg.Load(ctx, s.runtimeCfg)
	effective := cfgpkg.ToConverterRuntimeSettings(saved)
	if u := strings.TrimRight(strings.TrimSpace(in.ExternalServiceURL), "/"); u != "" {
		effective.ExternalServiceURL = u
	}
	if tok := strings.TrimSpace(in.ExternalServiceToken); tok != "" {
		effective.ExternalServiceToken = tok
	}
	if in.ExternalTimeoutSeconds > 0 {
		effective.ExternalTimeoutSeconds = min(max(in.ExternalTimeoutSeconds, 5), 600)
	}
	if len(in.AllowedInternalCIDRs) > 0 {
		effective.AllowedInternalCIDRs = trimCIDRs(in.AllowedInternalCIDRs)
	}

	res, err := prober.ProbeExternal(ctx, effective)
	if err != nil {
		res.Healthy = false
		return res, err
	}
	return res, nil
}

// ProbeLibreOffice verifies local headless LibreOffice CLI health and version.
func (s *Service) ProbeLibreOffice(ctx context.Context, in api.ProbeLibreOfficeInput) (docpreview.ProbeResult, error) {
	if s == nil || s.engine == nil {
		return docpreview.ProbeResult{}, api.ErrUnavailable
	}
	prober, ok := s.engine.(docpreview.LibreOfficeProber)
	if !ok {
		return docpreview.ProbeResult{}, api.ErrUnavailable
	}
	saved := cfgpkg.Load(ctx, s.runtimeCfg)
	effective := cfgpkg.ToConverterRuntimeSettings(saved)
	if p := strings.TrimSpace(in.LibreOfficeBinPath); p != "" {
		effective.LibreOfficeBinPath = p
	}
	res, err := prober.ProbeLibreOffice(ctx, effective)
	if err != nil {
		res.Healthy = false
		return res, err
	}
	return res, nil
}

// ProbeRasterizer verifies PDF-to-image rasterizer health (pdftoppm, mutool, or HTTP).
func (s *Service) ProbeRasterizer(ctx context.Context, in api.ProbeRasterizerInput) (docpreview.ProbeResult, error) {
	if s == nil || s.engine == nil {
		return docpreview.ProbeResult{}, api.ErrUnavailable
	}
	rasterizer, ok := s.engine.(docpreview.PageRasterizer)
	if !ok {
		return docpreview.ProbeResult{}, api.ErrUnavailable
	}
	saved := cfgpkg.Load(ctx, s.runtimeCfg)
	effective := cfgpkg.ToConverterRuntimeSettings(saved)
	if d := strings.TrimSpace(in.Driver); d != "" {
		effective.RasterizerDriver = d
	}
	if b := strings.TrimSpace(in.BinPath); b != "" {
		effective.RasterizerBinPath = b
	}
	if ep := strings.TrimRight(strings.TrimSpace(in.Endpoint), "/"); ep != "" {
		effective.RasterizerEndpoint = ep
	}
	if tok := strings.TrimSpace(in.Token); tok != "" {
		effective.RasterizerToken = tok
	}
	if len(in.AllowedInternalCIDRs) > 0 {
		effective.AllowedInternalCIDRs = trimCIDRs(in.AllowedInternalCIDRs)
	}
	res, err := rasterizer.ProbeRasterizer(ctx, effective)
	if err != nil {
		res.Healthy = false
		return res, err
	}
	return res, nil
}

// ProbeOCR tests connectivity or local binary health against a candidate or saved OCR engine,
// inheriting saved apiToken and omitted fields from preview.ocr settings.
func (s *Service) ProbeOCR(ctx context.Context, in api.ProbeOCRInput) (docpreview.OCRProbeResult, error) {
	if s == nil || s.engine == nil {
		return docpreview.OCRProbeResult{}, api.ErrUnavailable
	}
	ocrCap, ok := s.engine.(docpreview.OCRCapability)
	if !ok {
		return docpreview.OCRProbeResult{}, api.ErrUnavailable
	}
	saved := cfgpkg.LoadOCR(ctx, s.runtimeCfg)
	effective := cfgpkg.ToConverterOCRSettings(saved)
	if d := strings.ToLower(strings.TrimSpace(in.Driver)); d != "" {
		effective.Driver = d
	}
	if ep := strings.TrimRight(strings.TrimSpace(in.Endpoint), "/"); ep != "" {
		effective.Endpoint = ep
	}
	if tok := strings.TrimSpace(in.APIToken); tok != "" {
		effective.APIToken = tok
	}
	if hf := strings.ToLower(strings.TrimSpace(in.HTTPFormat)); hf != "" {
		effective.HTTPFormat = hf
	}
	if in.AcceptsPDF != nil {
		effective.AcceptsPDF = *in.AcceptsPDF
	}
	if bin := strings.TrimSpace(in.TesseractBin); bin != "" {
		effective.TesseractBin = bin
	}
	if langs := strings.TrimSpace(in.Languages); langs != "" {
		effective.Languages = langs
	}
	if in.TimeoutSeconds > 0 {
		effective.TimeoutSeconds = min(max(in.TimeoutSeconds, 5), 300)
	}
	if len(in.AllowedInternalCIDRs) > 0 {
		effective.AllowedInternalCIDRs = trimCIDRs(in.AllowedInternalCIDRs)
	}

	res, err := ocrCap.ProbeOCR(ctx, effective)
	if err != nil {
		res.Healthy = false
		if res.Driver == "" {
			res.Driver = effective.Driver
		}
		return res, err
	}
	return res, nil
}

// GenerateWatermarkSample renders a clean 640x360 white document-card PNG and applies
// candidate or saved watermark parameters through docpreview.ImageWatermarker.
func (s *Service) GenerateWatermarkSample(ctx context.Context, in api.WatermarkSampleInput) (api.WatermarkSampleResult, error) {
	if s == nil || s.engine == nil {
		return api.WatermarkSampleResult{}, api.ErrUnavailable
	}
	watermarker, ok := s.engine.(docpreview.ImageWatermarker)
	if !ok {
		return api.WatermarkSampleResult{}, api.ErrUnavailable
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)

	text := strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(in.Text))
	if text == "" {
		text = watermarkSampleDefaultText
	}
	if utf8.RuneCountInString(text) > watermarkSampleMaxRunes {
		text = string([]rune(text)[:watermarkSampleMaxRunes])
	}

	opacity := cfg.WatermarkOpacity
	if in.Opacity != nil {
		if math.IsNaN(*in.Opacity) || math.IsInf(*in.Opacity, 0) || *in.Opacity <= 0 || *in.Opacity > 1 {
			return api.WatermarkSampleResult{}, api.ErrInvalidInput
		}
		opacity = *in.Opacity
	}

	rotation := cfg.WatermarkRotation
	if in.Rotation != nil {
		if *in.Rotation < -90 || *in.Rotation > 90 {
			return api.WatermarkSampleResult{}, api.ErrInvalidInput
		}
		rotation = *in.Rotation
	}

	fontSize := cfg.WatermarkFontSize
	if in.FontSize != nil {
		if *in.FontSize < 8 || *in.FontSize > 96 {
			return api.WatermarkSampleResult{}, api.ErrInvalidInput
		}
		fontSize = *in.FontSize
	}

	tiled := cfg.WatermarkTiled
	if in.Tiled != nil {
		tiled = *in.Tiled
	}

	basePNG, err := renderSampleDocumentCardPNG(watermarkSampleWidth, watermarkSampleHeight)
	if err != nil {
		return api.WatermarkSampleResult{}, api.ErrUnavailable
	}

	wmRes, err := watermarker.WatermarkImage(ctx, docpreview.ImageWatermarkRequest{
		Data:     basePNG,
		MIMEType: "image/png",
		Filename: "watermark-sample.png",
		Text:     text,
		Opacity:  opacity,
		Rotation: rotation,
		FontSize: fontSize,
		Tiled:    tiled,
	})
	if err != nil || len(wmRes.Data) == 0 {
		return api.WatermarkSampleResult{}, api.ErrUnavailable
	}

	outMIME := strings.TrimSpace(wmRes.MIMEType)
	if outMIME == "" {
		outMIME = "image/png"
	}
	w, h := watermarkSampleWidth, watermarkSampleHeight
	if imgCfg, _, decErr := image.DecodeConfig(bytes.NewReader(wmRes.Data)); decErr == nil && imgCfg.Width > 0 && imgCfg.Height > 0 {
		w, h = imgCfg.Width, imgCfg.Height
	}
	return api.WatermarkSampleResult{
		MIMEType: outMIME,
		PNGBytes: wmRes.Data,
		Width:    w,
		Height:   h,
		Text:     text,
	}, nil
}

func renderSampleDocumentCardPNG(width, height int) ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, width, height))

	// Soft neutral canvas background framing a crisp white document card.
	canvasBg := color.RGBA{R: 244, G: 246, B: 250, A: 255}
	cardBg := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	borderCol := color.RGBA{R: 222, G: 228, B: 237, A: 255}
	accentCol := color.RGBA{R: 59, G: 130, B: 246, A: 255}
	titleCol := color.RGBA{R: 203, G: 213, B: 225, A: 255}
	lineCol := color.RGBA{R: 226, G: 232, B: 240, A: 255}
	blockBg := color.RGBA{R: 248, G: 250, B: 252, A: 255}

	draw.Draw(img, img.Bounds(), &image.Uniform{C: canvasBg}, image.Point{}, draw.Src)

	cardRect := image.Rect(24, 18, width-24, height-18)
	draw.Draw(img, cardRect, &image.Uniform{C: borderCol}, image.Point{}, draw.Src)
	inner := image.Rect(cardRect.Min.X+1, cardRect.Min.Y+1, cardRect.Max.X-1, cardRect.Max.Y-1)
	draw.Draw(img, inner, &image.Uniform{C: cardBg}, image.Point{}, draw.Src)

	// Top accent bar and document title placeholders.
	draw.Draw(img, image.Rect(inner.Min.X, inner.Min.Y, inner.Max.X, inner.Min.Y+5), &image.Uniform{C: accentCol}, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(56, 46, 280, 62), &image.Uniform{C: titleCol}, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(56, 72, 200, 82), &image.Uniform{C: lineCol}, image.Point{}, draw.Src)

	// Simulated document paragraph lines.
	lineWidths := []int{520, 496, 510, 420}
	for i, lw := range lineWidths {
		y := 108 + i*20
		draw.Draw(img, image.Rect(56, y, 56+lw, y+9), &image.Uniform{C: lineCol}, image.Point{}, draw.Src)
	}

	// Simulated inset table / summary panel.
	panel := image.Rect(56, 202, width-56, 286)
	draw.Draw(img, panel, &image.Uniform{C: borderCol}, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(panel.Min.X+1, panel.Min.Y+1, panel.Max.X-1, panel.Max.Y-1), &image.Uniform{C: blockBg}, image.Point{}, draw.Src)
	for row := 0; row < 2; row++ {
		y := 222 + row*28
		draw.Draw(img, image.Rect(76, y, 220, y+10), &image.Uniform{C: lineCol}, image.Point{}, draw.Src)
		draw.Draw(img, image.Rect(256, y, 420, y+10), &image.Uniform{C: lineCol}, image.Point{}, draw.Src)
		draw.Draw(img, image.Rect(452, y, 552, y+10), &image.Uniform{C: lineCol}, image.Point{}, draw.Src)
	}

	// Footer line.
	draw.Draw(img, image.Rect(56, 308, 340, 316), &image.Uniform{C: lineCol}, image.Point{}, draw.Src)

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func trimCIDRs(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
