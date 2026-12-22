package store

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/internal/config"
)

var _ api.DocumentRangeReader = (*Service)(nil)

type resolvedTarget struct {
	Node           NodeDetail
	BlobHash       string
	Filename       string
	MIMEType       string
	SizeBytes      int64
	CanDownload    bool
	ForceWatermark bool
	ForceRaster    bool
}

func (s *Service) resolveNodeTarget(ctx context.Context, spaceID, nodeID, accountID string, superAdmin bool, versionNo int64) (resolvedTarget, error) {
	if s.metadata == nil {
		return resolvedTarget{}, api.ErrUnavailable
	}
	node, err := s.metadata.GetNodeDetail(ctx, spaceID, nodeID)
	if err != nil {
		return resolvedTarget{}, err
	}
	if !node.Exists || node.Kind != "file" || node.BlobHash == "" {
		return resolvedTarget{}, api.ErrNotFound
	}
	canDownload := superAdmin
	if !superAdmin {
		if s.acl == nil {
			return resolvedTarget{}, api.ErrForbidden
		}
		dec, err := s.acl.Evaluate(ctx, ACLEvaluateInput{
			SpaceID:     spaceID,
			NodeID:      nodeID,
			AncestorIDs: node.AncestorIDs,
			AccountID:   accountID,
			SuperAdmin:  false,
		})
		if err != nil {
			return resolvedTarget{}, api.ErrForbidden
		}
		if !slices.Contains(dec.Capabilities, "preview") {
			return resolvedTarget{}, api.ErrForbidden
		}
		if versionNo > 0 && !slices.Contains(dec.Capabilities, "history_view") {
			return resolvedTarget{}, api.ErrForbidden
		}
		canDownload = slices.Contains(dec.Capabilities, "download")
	}

	target := resolvedTarget{
		Node:        node,
		BlobHash:    node.BlobHash,
		Filename:    node.Name,
		MIMEType:    node.MIMEType,
		SizeBytes:   node.SizeBytes,
		CanDownload: canDownload,
	}

	if versionNo > 0 && versionNo != node.CurrentVersionNo {
		vReader, ok := s.metadata.(versionDetailReader)
		if !ok {
			return resolvedTarget{}, api.ErrUnavailable
		}
		ver, err := vReader.GetNodeVersionDetail(ctx, spaceID, nodeID, versionNo)
		if err != nil {
			return resolvedTarget{}, err
		}
		if !ver.Exists || ver.BlobHash == "" {
			return resolvedTarget{}, api.ErrNotFound
		}
		target.BlobHash = ver.BlobHash
		target.SizeBytes = ver.SizeBytes
		if ver.MIMEType != "" {
			target.MIMEType = ver.MIMEType
		}
		if ver.Name != "" {
			target.Filename = ver.Name
		}
	}

	// Evaluate sensitivity label overrides (forceWatermark, disableDownload, forceRasterPreview).
	if s.sensitivity != nil {
		if lReader, ok := s.metadata.(sensitivityLabelIDsReader); ok {
			if labelIDs, err := lReader.GetNodeSensitivityLabelIDs(ctx, spaceID, nodeID); err == nil && len(labelIDs) > 0 {
				if pol, pErr := s.sensitivity.ResolveEffectivePolicy(ctx, labelIDs); pErr == nil {
					if pol.ForceWatermark {
						target.ForceWatermark = true
					}
					if pol.DisableDownload {
						target.CanDownload = false
					}
				}
				if rp, ok := s.sensitivity.(rasterPolicyResolver); ok {
					if reqRaster, rErr := rp.RequiresRasterPreview(ctx, labelIDs); rErr == nil && reqRaster {
						target.ForceRaster = true
					}
				}
			}
		}
	}

	return target, nil
}

func isRasterEnforced(cfg cfgpkg.Settings, canDownload, labelForceRaster bool) bool {
	switch cfg.SecureRasterMode {
	case docpreview.SecureRasterAlways:
		return true
	case docpreview.SecureRasterPreviewOnly:
		return !canDownload
	case docpreview.SecureRasterSensitivityDriven:
		return labelForceRaster
	default:
		return false
	}
}

func (s *Service) spaceWatermarkEnabled(ctx context.Context, spaceID string) bool {
	if s.metadata == nil || strings.TrimSpace(spaceID) == "" {
		return false
	}
	brief, err := s.metadata.GetSpaceBrief(ctx, spaceID)
	return err == nil && brief.Exists && brief.WatermarkEnabled
}

func (s *Service) resolveDeliveryMode(ctx context.Context, cfg cfgpkg.Settings, target resolvedTarget, spaceWM bool) (string, bool) {
	rasterEnforced := isRasterEnforced(cfg, target.CanDownload, target.ForceRaster)
	if rasterEnforced {
		if rasterizer, ok := s.engine.(docpreview.PageRasterizer); ok && rasterizer.RasterizerAvailable(ctx) {
			return docpreview.DeliveryModePagedRaster, true
		}
		if cfg.SecureRasterFallbackPolicy == docpreview.SecureRasterFallbackFailClosed {
			return docpreview.DeliveryModePagedRaster, true
		}
	}
	wmActive := cfg.WatermarkEnabled && (spaceWM || target.ForceWatermark)
	if wmActive {
		serverBurnRequired := cfg.WatermarkDeliveryMode == docpreview.WatermarkDeliveryServerAlways ||
			!target.CanDownload ||
			target.ForceWatermark
		if serverBurnRequired {
			return docpreview.DeliveryModePagedPDF, rasterEnforced
		}
	}
	return docpreview.DeliveryModePDFRange, rasterEnforced
}

func (s *Service) GetNodePreviewStatusVersion(ctx context.Context, spaceID, nodeID, accountID string, superAdmin bool, versionNo int64) (api.ArtifactStatus, error) {
	target, err := s.resolveNodeTarget(ctx, spaceID, nodeID, accountID, superAdmin, versionNo)
	if err != nil {
		return api.ArtifactStatus{}, err
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	spaceWM := cfg.WatermarkEnabled && s.spaceWatermarkEnabled(ctx, spaceID)
	deliveryMode, rasterEnforced := s.resolveDeliveryMode(ctx, cfg, target, spaceWM)
	if !cfg.IsFormatAllowed(target.Filename) {
		return api.ArtifactStatus{
			SourceSHA256:   target.BlobHash,
			Status:         api.StatusUnsupported,
			ErrorCode:      "format_disabled",
			SourceFilename: target.Filename,
			SourceMIMEType: target.MIMEType,
			RasterEnforced: rasterEnforced,
			DeliveryMode:   deliveryMode,
		}, nil
	}
	art, found, err := s.getArtifact(ctx, target.BlobHash)
	if err != nil {
		return api.ArtifactStatus{}, err
	}
	if found {
		st := toArtifactStatus(art)
		st.RasterEnforced = rasterEnforced
		st.DeliveryMode = deliveryMode
		return st, nil
	}
	if cfg.ConversionStrategy == docpreview.StrategyClientOnly && !isPDF(target.MIMEType, target.Filename) {
		return api.ArtifactStatus{
			SourceSHA256:   target.BlobHash,
			Status:         api.StatusUnsupported,
			ErrorCode:      docpreview.ErrorCodeClientOnly,
			SourceFilename: target.Filename,
			SourceMIMEType: target.MIMEType,
			RasterEnforced: rasterEnforced,
			DeliveryMode:   deliveryMode,
		}, nil
	}
	if s.engine != nil && !s.engine.SupportsConvert(target.MIMEType, target.Filename) {
		return api.ArtifactStatus{
			SourceSHA256:   target.BlobHash,
			Status:         api.StatusUnsupported,
			SourceFilename: target.Filename,
			SourceMIMEType: target.MIMEType,
			RasterEnforced: rasterEnforced,
			DeliveryMode:   deliveryMode,
		}, nil
	}
	return api.ArtifactStatus{
		SourceSHA256:   target.BlobHash,
		Status:         api.StatusPending,
		SourceFilename: target.Filename,
		SourceMIMEType: target.MIMEType,
		RasterEnforced: rasterEnforced,
		DeliveryMode:   deliveryMode,
	}, nil
}

func (s *Service) TriggerNodeRenderVersion(ctx context.Context, spaceID, nodeID, accountID string, superAdmin, force bool, versionNo int64) (api.ArtifactStatus, error) {
	target, err := s.resolveNodeTarget(ctx, spaceID, nodeID, accountID, superAdmin, versionNo)
	if err != nil {
		return api.ArtifactStatus{}, err
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled || s.engine == nil {
		return api.ArtifactStatus{}, api.ErrUnavailable
	}
	spaceWM := cfg.WatermarkEnabled && s.spaceWatermarkEnabled(ctx, spaceID)
	deliveryMode, rasterEnforced := s.resolveDeliveryMode(ctx, cfg, target, spaceWM)
	if !cfg.IsFormatAllowed(target.Filename) {
		return api.ArtifactStatus{
			SourceSHA256:   target.BlobHash,
			Status:         api.StatusUnsupported,
			ErrorCode:      "format_disabled",
			RasterEnforced: rasterEnforced,
			DeliveryMode:   deliveryMode,
		}, api.ErrFormatDisabled
	}
	if cfg.ConversionStrategy == docpreview.StrategyClientOnly && !isPDF(target.MIMEType, target.Filename) && !strings.HasPrefix(strings.ToLower(target.MIMEType), "image/") && !isOCRImage(target.MIMEType, target.Filename) {
		return api.ArtifactStatus{
			SourceSHA256:   target.BlobHash,
			Status:         api.StatusUnsupported,
			ErrorCode:      docpreview.ErrorCodeClientOnly,
			SourceFilename: target.Filename,
			SourceMIMEType: target.MIMEType,
			RasterEnforced: rasterEnforced,
			DeliveryMode:   deliveryMode,
		}, nil
	}
	if !s.engine.SupportsConvert(target.MIMEType, target.Filename) && !strings.HasPrefix(strings.ToLower(target.MIMEType), "image/") && !isOCRImage(target.MIMEType, target.Filename) {
		return api.ArtifactStatus{
			SourceSHA256:   target.BlobHash,
			Status:         api.StatusUnsupported,
			RasterEnforced: rasterEnforced,
			DeliveryMode:   deliveryMode,
		}, nil
	}
	var existing artifactDoc
	var existingFound bool
	if !force {
		if art, found, err := s.getArtifact(ctx, target.BlobHash); err == nil && found {
			existing = art
			existingFound = true
			if art.Status == api.StatusReady && !shouldUpgradeBuiltinArtifact(art, cfg, target.MIMEType, target.Filename) && !s.needsOCRForArtifact(ctx, target.MIMEType, target.Filename, art) {
				st := toArtifactStatus(art)
				st.RasterEnforced = rasterEnforced
				st.DeliveryMode = deliveryMode
				return st, nil
			}
			if shouldUpgradeBuiltinArtifact(art, cfg, target.MIMEType, target.Filename) {
				force = true
			}
		}
	}
	if s.enqueuer != nil && !force {
		if err := s.EnqueueRenderForNode(ctx, spaceID, nodeID, target.BlobHash, target.Filename, target.MIMEType); err == nil {
			if existingFound && existing.Status == api.StatusReady {
				st := toArtifactStatus(existing)
				st.RasterEnforced = rasterEnforced
				st.DeliveryMode = deliveryMode
				return st, nil
			}
			now := clock.Now(s.clock).UnixMilli()
			// Non-destructive pending update preserves any previously cached hashes.
			_ = s.markArtifactPending(ctx, target.BlobHash, target.Filename, target.MIMEType, now)
			return api.ArtifactStatus{
				SourceSHA256:   target.BlobHash,
				Status:         api.StatusPending,
				RasterEnforced: rasterEnforced,
				DeliveryMode:   deliveryMode,
				UpdatedAt:      now,
			}, nil
		}
	}
	st, err := s.renderBlob(ctx, spaceID, nodeID, target.BlobHash, target.Filename, target.MIMEType, force)
	st.RasterEnforced = rasterEnforced
	st.DeliveryMode = deliveryMode
	return st, err
}

// OpenNodePreviewDocumentRange streams the cached converted PDF directly via HTTP 206 Range
// when deliveryMode == pdf_range. Fails closed with ErrForbidden if server-side per-page
// watermarking or rasterization is required for the caller.
func (s *Service) OpenNodePreviewDocumentRange(
	ctx context.Context,
	spaceID, nodeID, accountID string,
	superAdmin bool,
	versionNo int64,
	rangeStart, rangeEnd *int64,
) (api.PreviewDocumentStream, error) {
	target, err := s.resolveNodeTarget(ctx, spaceID, nodeID, accountID, superAdmin, versionNo)
	if err != nil {
		return api.PreviewDocumentStream{}, err
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled || s.engine == nil || s.blobs == nil {
		return api.PreviewDocumentStream{}, api.ErrUnavailable
	}
	if !cfg.IsFormatAllowed(target.Filename) {
		return api.PreviewDocumentStream{}, api.ErrFormatDisabled
	}
	spaceWM := cfg.WatermarkEnabled && s.spaceWatermarkEnabled(ctx, spaceID)
	deliveryMode, _ := s.resolveDeliveryMode(ctx, cfg, target, spaceWM)
	if deliveryMode != docpreview.DeliveryModePDFRange {
		return api.PreviewDocumentStream{}, api.ErrForbidden
	}
	allowCache := target.CanDownload && !target.ForceWatermark
	return s.openDocumentRange(ctx, cfg, spaceID, nodeID, target.BlobHash, target.Filename, target.MIMEType, allowCache, rangeStart, rangeEnd)
}

// OpenBlobPreviewDocumentRange streams a cached converted PDF directly via HTTP 206 Range
// for authorized share sessions where server-side watermarking and rasterization are not required.
func (s *Service) OpenBlobPreviewDocumentRange(
	ctx context.Context,
	sha256, filename, mimeType string,
	allowPublicCache bool,
	rangeStart, rangeEnd *int64,
) (api.PreviewDocumentStream, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled || s.engine == nil || s.blobs == nil {
		return api.PreviewDocumentStream{}, api.ErrUnavailable
	}
	if !cfg.IsFormatAllowed(filename) {
		return api.PreviewDocumentStream{}, api.ErrFormatDisabled
	}
	return s.openDocumentRange(ctx, cfg, "", "", sha256, filename, mimeType, allowPublicCache, rangeStart, rangeEnd)
}

func (s *Service) openDocumentRange(
	ctx context.Context,
	cfg cfgpkg.Settings,
	spaceID, nodeID, sourceSHA, filename, mimeType string,
	allowCache bool,
	rangeStart, rangeEnd *int64,
) (api.PreviewDocumentStream, error) {
	pdfBlobHash := sourceSHA
	if !isPDF(mimeType, filename) {
		if !s.engine.SupportsConvert(mimeType, filename) {
			return api.PreviewDocumentStream{}, api.ErrUnsupportedFormat
		}
		st, err := s.ensureRendered(ctx, spaceID, nodeID, sourceSHA, filename, mimeType, false)
		if err != nil {
			return api.PreviewDocumentStream{}, err
		}
		if st.PDFBlobHash == "" {
			return api.PreviewDocumentStream{}, api.ErrUnavailable
		}
		pdfBlobHash = st.PDFBlobHash
	}

	cacheCtrl := "private, no-store"
	if allowCache {
		cacheCtrl = "private, max-age=300, must-revalidate"
	}

	if opener, ok := s.blobs.(blobRangeOpener); ok {
		var offset, length int64
		if rangeStart != nil {
			offset = *rangeStart
			if rangeEnd != nil && *rangeEnd >= offset {
				length = *rangeEnd - offset + 1
			}
		}
		rc, info, err := opener.OpenBlobRange(ctx, pdfBlobHash, offset, length)
		if err != nil {
			return api.PreviewDocumentStream{}, err
		}
		total := info.SizeBytes
		if rangeStart != nil {
			if offset >= total {
				// Invalid range offset; close unopened/unused blob stream before returning error.
				_ = rc.Close()
				return api.PreviewDocumentStream{}, api.ErrInvalidInput
			}
			end := total - 1
			if rangeEnd != nil && *rangeEnd < end {
				end = *rangeEnd
			}
			if end < offset {
				// Invalid range bounds; close blob stream before returning error.
				_ = rc.Close()
				return api.PreviewDocumentStream{}, api.ErrInvalidInput
			}
			return api.PreviewDocumentStream{
				Body:          rc,
				BlobSHA256:    pdfBlobHash,
				ContentType:   "application/pdf",
				TotalSize:     total,
				ContentRange:  fmt.Sprintf("bytes %d-%d/%d", offset, end, total),
				ContentLength: end - offset + 1,
				Partial:       true,
				CacheControl:  cacheCtrl,
			}, nil
		}
		return api.PreviewDocumentStream{
			Body:          rc,
			BlobSHA256:    pdfBlobHash,
			ContentType:   "application/pdf",
			TotalSize:     total,
			ContentLength: total,
			Partial:       false,
			CacheControl:  cacheCtrl,
		}, nil
	}

	// Fallback for in-memory test stubs that do not implement BlobRangeOpener.
	maxRead := max(cfg.MaxSourceBytes(), 128<<20)
	raw, _, err := s.blobs.ReadBounded(ctx, pdfBlobHash, maxRead)
	if err != nil {
		return api.PreviewDocumentStream{}, err
	}
	total := int64(len(raw))
	if rangeStart != nil {
		start := *rangeStart
		if start < 0 || start >= total {
			return api.PreviewDocumentStream{}, api.ErrInvalidInput
		}
		end := total - 1
		if rangeEnd != nil && *rangeEnd < end {
			end = *rangeEnd
		}
		if end < start {
			return api.PreviewDocumentStream{}, api.ErrInvalidInput
		}
		slice := raw[start : end+1]
		return api.PreviewDocumentStream{
			Body:          io.NopCloser(bytes.NewReader(slice)),
			BlobSHA256:    pdfBlobHash,
			ContentType:   "application/pdf",
			TotalSize:     total,
			ContentRange:  fmt.Sprintf("bytes %d-%d/%d", start, end, total),
			ContentLength: int64(len(slice)),
			Partial:       true,
			CacheControl:  cacheCtrl,
		}, nil
	}
	return api.PreviewDocumentStream{
		Body:          io.NopCloser(bytes.NewReader(raw)),
		BlobSHA256:    pdfBlobHash,
		ContentType:   "application/pdf",
		TotalSize:     total,
		ContentLength: total,
		Partial:       false,
		CacheControl:  cacheCtrl,
	}, nil
}

func (s *Service) GetNodePreviewPageEx(ctx context.Context, spaceID, nodeID string, actor api.WatermarkActor, superAdmin bool, page int, opts api.PreviewPageOptions) (api.PreviewPageResult, error) {
	if page < 1 {
		return api.PreviewPageResult{}, api.ErrInvalidInput
	}
	target, err := s.resolveNodeTarget(ctx, spaceID, nodeID, actor.AccountID, superAdmin, opts.VersionNo)
	if err != nil {
		return api.PreviewPageResult{}, err
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled || s.engine == nil || s.blobs == nil {
		return api.PreviewPageResult{}, api.ErrUnavailable
	}
	if !cfg.IsFormatAllowed(target.Filename) {
		return api.PreviewPageResult{}, api.ErrFormatDisabled
	}

	watermarkText := ""
	if cfg.WatermarkEnabled {
		brief, err := s.metadata.GetSpaceBrief(ctx, spaceID)
		if err != nil {
			return api.PreviewPageResult{}, err
		}
		if !brief.Exists {
			return api.PreviewPageResult{}, api.ErrNotFound
		}
		if brief.WatermarkEnabled || target.ForceWatermark {
			if s.watermarks == nil {
				return api.PreviewPageResult{}, api.ErrUnavailable
			}
			watermarkText = s.watermarks.RenderViewerWatermark(ctx, brief.WatermarkTemplate, brief.Name, target.Filename, actor.AccountID, actor.UID, actor.ClientIP, clock.Now(s.clock))
		}
	}

	rasterRequired := isRasterEnforced(cfg, target.CanDownload, target.ForceRaster)
	format := strings.ToLower(strings.TrimSpace(opts.Format))
	if format == "" {
		format = "auto"
	}
	return s.renderPageFromBlob(ctx, cfg, spaceID, nodeID, target.BlobHash, target.Filename, target.MIMEType, page, watermarkText, rasterRequired, format)
}

func (s *Service) renderPageFromBlob(
	ctx context.Context,
	cfg cfgpkg.Settings,
	spaceID, nodeID, sourceSHA, filename, mimeType string,
	page int,
	watermarkText string,
	rasterRequired bool,
	format string,
) (api.PreviewPageResult, error) {
	pdfBlobHash := sourceSHA
	if !isPDF(mimeType, filename) {
		if !s.engine.SupportsConvert(mimeType, filename) {
			return api.PreviewPageResult{}, api.ErrUnsupportedFormat
		}
		st, err := s.ensureRendered(ctx, spaceID, nodeID, sourceSHA, filename, mimeType, false)
		if err != nil {
			return api.PreviewPageResult{}, err
		}
		if st.PDFBlobHash == "" {
			return api.PreviewPageResult{}, api.ErrUnavailable
		}
		pdfBlobHash = st.PDFBlobHash
	}

	wantRaster := format == "image" || (format != "pdf" && rasterRequired)
	wmKey := "none"
	if watermarkText != "" && cfg.WatermarkEnabled {
		wmKey = shortHashString(fmt.Sprintf("%s|%.2f|%d|%d|%t", watermarkText, cfg.WatermarkOpacity, cfg.WatermarkRotation, cfg.WatermarkFontSize, cfg.WatermarkTiled))
	}
	pageCacheKey := fmt.Sprintf("%s|%d|%s|%t|%d|%s", pdfBlobHash, page, format, wantRaster, cfg.RasterizerDPI, wmKey)

	if s.pageCache != nil {
		if cached, ok := s.pageCache.Get(ctx, pageCacheKey); ok {
			if res, ok := cached.(api.PreviewPageResult); ok && len(res.Data) > 0 {
				return res, nil
			}
		}
	}

	loadPage := func(workCtx context.Context) (api.PreviewPageResult, error) {
		maxRead := max(cfg.MaxSourceBytes(), 128<<20)

		if wantRaster {
			baseImg, baseMIME, rErr := s.getOrRasterizeBasePage(workCtx, cfg, sourceSHA, pdfBlobHash, page, maxRead)
			if rErr == nil && len(baseImg) > 0 {
				imgBytes := baseImg
				imgMIME := baseMIME
				if imgMIME == "" {
					imgMIME = "image/png"
				}
				watermarked := false
				if watermarkText != "" && cfg.WatermarkEnabled {
					imgWM, wmOK := s.engine.(docpreview.ImageWatermarker)
					if !wmOK {
						return api.PreviewPageResult{}, api.ErrUnavailable
					}
					wmRes, wmErr := imgWM.WatermarkImage(workCtx, docpreview.ImageWatermarkRequest{
						Data:     imgBytes,
						MIMEType: imgMIME,
						Filename: "page.png",
						Text:     watermarkText,
						Opacity:  cfg.WatermarkOpacity,
						Rotation: cfg.WatermarkRotation,
						FontSize: cfg.WatermarkFontSize,
						Tiled:    cfg.WatermarkTiled,
					})
					if wmErr != nil || len(wmRes.Data) == 0 {
						return api.PreviewPageResult{}, api.ErrUnavailable
					}
					imgBytes = wmRes.Data
					if wmRes.MIMEType != "" {
						imgMIME = wmRes.MIMEType
					}
					watermarked = true
				}
				return api.PreviewPageResult{
					Data:        imgBytes,
					MIMEType:    imgMIME,
					Watermarked: watermarked,
					Rasterized:  true,
				}, nil
			}
			if format == "image" || (rasterRequired && cfg.SecureRasterFallbackPolicy == docpreview.SecureRasterFallbackFailClosed) {
				return api.PreviewPageResult{}, api.ErrUnavailable
			}
		}

		pdfBytes, _, err := s.blobs.ReadBounded(workCtx, pdfBlobHash, maxRead)
		if err != nil {
			return api.PreviewPageResult{}, err
		}
		pageBytes, err := s.engine.ExtractPagePDF(workCtx, pdfBytes, page)
		if err != nil {
			return api.PreviewPageResult{}, api.ErrNotFound
		}
		watermarked := false
		if watermarkText != "" && cfg.WatermarkEnabled {
			wm, err := s.engine.WatermarkPDF(workCtx, docpreview.WatermarkRequest{
				PDF:      pageBytes,
				Text:     watermarkText,
				Opacity:  cfg.WatermarkOpacity,
				Rotation: cfg.WatermarkRotation,
				FontSize: cfg.WatermarkFontSize,
				Tiled:    cfg.WatermarkTiled,
			})
			if err != nil || len(wm) == 0 {
				return api.PreviewPageResult{}, api.ErrUnavailable
			}
			pageBytes, watermarked = wm, true
		}
		return api.PreviewPageResult{
			Data:        pageBytes,
			MIMEType:    "application/pdf",
			Watermarked: watermarked,
			Rasterized:  false,
		}, nil
	}

	if s.pageCache != nil {
		return hotcache.Load(ctx, s.pageCache, pageCacheKey, func(loadCtx context.Context) (api.PreviewPageResult, int64, time.Duration, error) {
			res, err := loadPage(loadCtx)
			if err != nil {
				return api.PreviewPageResult{}, 0, 0, err
			}
			return res, int64(len(res.Data)) + 128, 0, nil
		})
	}
	return loadPage(ctx)
}

// getOrRasterizeBasePage returns a clean (unwatermarked) rasterized PNG for (pdfBlobHash, dpi, page),
// checking L2 CAS storage first and coalescing concurrent rasterizations via singleflight so
// pdftoppm/mutool runs at most once per page across all users.
func (s *Service) getOrRasterizeBasePage(ctx context.Context, cfg cfgpkg.Settings, sourceSHA, pdfBlobHash string, page int, maxRead int64) ([]byte, string, error) {
	rasterizer, ok := s.engine.(docpreview.PageRasterizer)
	if !ok || !rasterizer.RasterizerAvailable(ctx) {
		return nil, "", api.ErrUnavailable
	}
	dpi := cfg.RasterizerDPI
	if dpi < 72 || dpi > 300 {
		dpi = 144
	}
	slotKey := fmt.Sprintf("%d:%d", dpi, page)
	sfKey := fmt.Sprintf("%s|%s", pdfBlobHash, slotKey)

	type rasterOut struct {
		data []byte
		mime string
	}
	out, err := hotcache.Load(ctx, s.rasterCache, sfKey, func(loadCtx context.Context) (rasterOut, int64, time.Duration, error) {
		workCtx, cancel := context.WithTimeout(context.WithoutCancel(loadCtx), 45*time.Second)
		defer cancel()

		// L2 CAS check via persisted artifact rasterPagesJson map.
		if art, found, aErr := s.getArtifact(workCtx, sourceSHA); aErr == nil && found {
			if m := decodeRasterPagesMap(art.RasterPagesJSON); m != nil {
				if cachedHash := m[slotKey]; cachedHash != "" {
					if raw, info, rErr := s.blobs.ReadBounded(workCtx, cachedHash, 24<<20); rErr == nil && len(raw) > 0 {
						mt := info.MIMEType
						if mt == "" {
							mt = "image/png"
						}
						return rasterOut{data: raw, mime: mt}, int64(len(raw)) + 64, 0, nil
					}
				}
			}
		}

		pdfBytes, _, err := s.blobs.ReadBounded(workCtx, pdfBlobHash, maxRead)
		if err != nil {
			return rasterOut{}, 0, 0, err
		}
		rasterRes, rErr := rasterizer.RasterizePDFPage(workCtx, docpreview.RasterPageRequest{
			PDF:  pdfBytes,
			Page: page,
			DPI:  dpi,
		})
		if rErr != nil || len(rasterRes.Data) == 0 {
			if rErr == nil {
				rErr = api.ErrUnavailable
			}
			return rasterOut{}, 0, 0, rErr
		}
		mt := rasterRes.MIMEType
		if mt == "" {
			mt = "image/png"
		}
		// Persist clean base raster PNG in CAS so future viewers (with any watermark text) skip rasterization.
		now := clock.Now(s.clock).UnixMilli()
		if putInfo, pErr := s.blobs.PutBytes(workCtx, rasterRes.Data, mt, "system:preview", now); pErr == nil && putInfo.SHA256 != "" {
			s.recordRasterPageHash(workCtx, sourceSHA, slotKey, putInfo.SHA256, putInfo.SizeBytes, now)
		}
		return rasterOut{data: rasterRes.Data, mime: mt}, int64(len(rasterRes.Data)) + 64, 0, nil
	})
	if err != nil {
		return nil, "", err
	}
	return out.data, out.mime, nil
}

func (s *Service) recordRasterPageHash(ctx context.Context, sourceSHA, slotKey, pngBlobHash string, pngBytes, now int64) {
	st, err := s.ds()
	if err != nil {
		return
	}
	art, found, err := s.getArtifact(ctx, sourceSHA)
	if err != nil || !found {
		return
	}
	m := decodeRasterPagesMap(art.RasterPagesJSON)
	if m == nil {
		m = make(map[string]string)
	}
	if m[slotKey] == pngBlobHash {
		return
	}
	// Bound per-document cached raster map to prevent unbounded metadata growth.
	if len(m) >= 500 {
		return
	}
	m[slotKey] = pngBlobHash
	encoded := encodeRasterPagesMap(m)
	if encoded == "" {
		return
	}
	_, _ = st.Collection(colArtifacts).UpdateOne(
		ctx,
		datastore.Eq("sourceSha256", sourceSHA),
		datastore.NewUpdate().
			Set("rasterPagesJson", encoded).
			Set("artifactSizeBytes", art.ArtifactSizeBytes+pngBytes).
			Set("lastAccessedAt", now),
	)
}

func (s *Service) GetNodePreviewMeta(ctx context.Context, spaceID, nodeID, accountID string, superAdmin bool, versionNo int64) (docpreview.DocumentMeta, error) {
	target, err := s.resolveNodeTarget(ctx, spaceID, nodeID, accountID, superAdmin, versionNo)
	if err != nil {
		return docpreview.DocumentMeta{}, err
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled || s.engine == nil || s.blobs == nil {
		return docpreview.DocumentMeta{}, api.ErrUnavailable
	}
	if !cfg.IsFormatAllowed(target.Filename) {
		return docpreview.DocumentMeta{}, api.ErrFormatDisabled
	}
	metaKey := "docmeta:" + target.BlobHash
	if s.metaCache != nil {
		if cached, ok := s.metaCache.Get(ctx, metaKey); ok {
			if dm, ok := cached.(docpreview.DocumentMeta); ok {
				return dm, nil
			}
		}
	}
	// Serve cached metadata from preview_artifacts if available.
	if art, found, err := s.getArtifact(ctx, target.BlobHash); err == nil && found {
		st := toArtifactStatus(art)
		if st.DocMeta != nil {
			if s.metaCache != nil {
				s.metaCache.Set(ctx, metaKey, hotcache.Entry{Value: *st.DocMeta})
			}
			return *st.DocMeta, nil
		}
	}
	inspector, ok := s.engine.(docpreview.DocumentMetadataInspector)
	if !ok {
		return docpreview.DocumentMeta{}, api.ErrUnavailable
	}
	raw, _, err := s.blobs.ReadBounded(ctx, target.BlobHash, cfg.MaxSourceBytes()+1)
	if err != nil {
		return docpreview.DocumentMeta{}, err
	}
	if int64(len(raw)) > cfg.MaxSourceBytes() {
		return docpreview.DocumentMeta{}, api.ErrFileTooLarge
	}
	dm, err := inspector.InspectDocumentMeta(ctx, raw, target.MIMEType, target.Filename)
	if err != nil {
		return docpreview.DocumentMeta{}, err
	}
	if s.metaCache != nil {
		s.metaCache.Set(ctx, metaKey, hotcache.Entry{Value: dm})
	}
	return dm, nil
}

func (s *Service) GetNodeSpreadsheetMeta(ctx context.Context, spaceID, nodeID, accountID string, superAdmin bool, versionNo int64) (docpreview.SpreadsheetMeta, error) {
	target, err := s.resolveNodeTarget(ctx, spaceID, nodeID, accountID, superAdmin, versionNo)
	if err != nil {
		return docpreview.SpreadsheetMeta{}, err
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	hideHidden := !target.CanDownload && cfg.HideHiddenSheetsOnPreviewOnly
	return s.GetBlobSpreadsheetMeta(ctx, target.BlobHash, target.Filename, target.MIMEType, hideHidden)
}

func (s *Service) GetNodeSpreadsheetRows(ctx context.Context, spaceID, nodeID, accountID string, superAdmin bool, versionNo int64, sheetIndex, offset, limit int, query string, filterCol int) (docpreview.SpreadsheetRowsPage, error) {
	target, err := s.resolveNodeTarget(ctx, spaceID, nodeID, accountID, superAdmin, versionNo)
	if err != nil {
		return docpreview.SpreadsheetRowsPage{}, err
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	hideHidden := !target.CanDownload && cfg.HideHiddenSheetsOnPreviewOnly
	hideFormulas := !target.CanDownload && cfg.HideFormulasOnPreviewOnly
	return s.GetBlobSpreadsheetRows(ctx, target.BlobHash, target.Filename, target.MIMEType, sheetIndex, offset, limit, query, filterCol, hideHidden, hideFormulas)
}

func (s *Service) GetNodeSlidesMeta(ctx context.Context, spaceID, nodeID, accountID string, superAdmin bool, versionNo int64) (docpreview.SlidesMeta, error) {
	target, err := s.resolveNodeTarget(ctx, spaceID, nodeID, accountID, superAdmin, versionNo)
	if err != nil {
		return docpreview.SlidesMeta{}, err
	}
	return s.GetBlobSlidesMeta(ctx, target.BlobHash, target.Filename, target.MIMEType)
}

// --- Blob-level methods for cross-leaf share preview delegation ---

func toBlobPreviewStatus(st api.ArtifactStatus) api.BlobPreviewStatus {
	return api.BlobPreviewStatus{
		SourceSHA256:    st.SourceSHA256,
		Status:          st.Status,
		PageCount:       st.PageCount,
		ConverterEngine: st.ConverterEngine,
		EngineVersion:   st.EngineVersion,
		ErrorCode:       st.ErrorCode,
		ErrorDetail:     st.ErrorDetail,
		UpdatedAt:       st.UpdatedAt,
	}
}

func (s *Service) GetBlobPreviewStatus(ctx context.Context, sha256, filename, mimeType string) (api.BlobPreviewStatus, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.IsFormatAllowed(filename) {
		return api.BlobPreviewStatus{
			SourceSHA256: sha256,
			Status:       api.StatusUnsupported,
			ErrorCode:    "format_disabled",
		}, nil
	}
	art, found, err := s.getArtifact(ctx, sha256)
	if err != nil {
		return api.BlobPreviewStatus{}, err
	}
	if found {
		return toBlobPreviewStatus(toArtifactStatus(art)), nil
	}
	if s.engine != nil && !s.engine.SupportsConvert(mimeType, filename) {
		return api.BlobPreviewStatus{SourceSHA256: sha256, Status: api.StatusUnsupported}, nil
	}
	return api.BlobPreviewStatus{SourceSHA256: sha256, Status: api.StatusPending}, nil
}

func (s *Service) TriggerBlobRender(ctx context.Context, sha256, filename, mimeType string, force bool) (api.BlobPreviewStatus, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled || s.engine == nil {
		return api.BlobPreviewStatus{}, api.ErrUnavailable
	}
	if !cfg.IsFormatAllowed(filename) {
		return api.BlobPreviewStatus{SourceSHA256: sha256, Status: api.StatusUnsupported, ErrorCode: "format_disabled"}, api.ErrFormatDisabled
	}
	if cfg.ConversionStrategy == docpreview.StrategyClientOnly && !isPDF(mimeType, filename) {
		return api.BlobPreviewStatus{SourceSHA256: sha256, Status: api.StatusUnsupported, ErrorCode: docpreview.ErrorCodeClientOnly}, nil
	}
	if !s.engine.SupportsConvert(mimeType, filename) {
		return api.BlobPreviewStatus{SourceSHA256: sha256, Status: api.StatusUnsupported}, nil
	}
	if !force {
		if art, found, err := s.getArtifact(ctx, sha256); err == nil && found && art.Status == api.StatusReady && !shouldUpgradeBuiltinArtifact(art, cfg, mimeType, filename) {
			return toBlobPreviewStatus(toArtifactStatus(art)), nil
		}
		if s.enqueuer != nil {
			if err := s.EnqueueRender(ctx, sha256, filename, mimeType); err == nil {
				now := clock.Now(s.clock).UnixMilli()
				// Non-destructive pending update preserves previously cached derived blobs.
				_ = s.markArtifactPending(ctx, sha256, filename, mimeType, now)
				return api.BlobPreviewStatus{
					SourceSHA256: sha256,
					Status:       api.StatusPending,
					UpdatedAt:    now,
				}, nil
			}
		}
	}
	st, err := s.renderBlob(ctx, "", "", sha256, filename, mimeType, force)
	return toBlobPreviewStatus(st), err
}

func (s *Service) GetBlobPreviewPage(ctx context.Context, sha256, filename, mimeType string, page int, watermarkText string, forceRaster bool, format string) ([]byte, string, bool, error) {
	if page < 1 || strings.TrimSpace(sha256) == "" {
		return nil, "", false, api.ErrInvalidInput
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled || s.engine == nil || s.blobs == nil {
		return nil, "", false, api.ErrUnavailable
	}
	if !cfg.IsFormatAllowed(filename) {
		return nil, "", false, api.ErrFormatDisabled
	}
	rasterRequired := forceRaster || cfg.SecureRasterMode == docpreview.SecureRasterAlways
	res, err := s.renderPageFromBlob(ctx, cfg, "", "", sha256, filename, mimeType, page, watermarkText, rasterRequired, format)
	if err != nil {
		return nil, "", false, err
	}
	return res.Data, res.MIMEType, res.Watermarked, nil
}

// loadSpreadsheetSnapshot loads a cached structured workbook snapshot via L1 hotcache -> L2 CAS
// (gzipped JSON) -> singleflight build, avoiding re-downloading and re-parsing workbooks on every
// pagination, search, or sheet-switch request.
func (s *Service) loadSpreadsheetSnapshot(ctx context.Context, cfg cfgpkg.Settings, sha256, filename, mimeType string) (*docpreview.SpreadsheetSnapshot, error) {
	snapshotter, ok := s.engine.(docpreview.SpreadsheetSnapshotter)
	if !ok {
		return nil, nil
	}
	cacheKey := fmt.Sprintf("%s|%d|%d", sha256, cfg.SpreadsheetMaxRowsPerSheet, cfg.SpreadsheetMaxCols)
	return hotcache.Load(ctx, s.sheetCache, cacheKey, func(loadCtx context.Context) (*docpreview.SpreadsheetSnapshot, int64, time.Duration, error) {
		workCtx, cancel := context.WithTimeout(context.WithoutCancel(loadCtx), 45*time.Second)
		defer cancel()

		// L2 CAS check.
		if art, found, aErr := s.getArtifact(workCtx, sha256); aErr == nil && found && art.SheetSnapshotBlobHash != "" {
			if gzBytes, _, rErr := s.blobs.ReadBounded(workCtx, art.SheetSnapshotBlobHash, 32<<20); rErr == nil && len(gzBytes) > 0 {
				var snap docpreview.SpreadsheetSnapshot
				if gunzipJSON(gzBytes, &snap) == nil &&
					snap.MaxRowsPerSheet == cfg.SpreadsheetMaxRowsPerSheet &&
					snap.MaxCols == cfg.SpreadsheetMaxCols {
					return &snap, estimateSnapshotBytes(&snap), 0, nil
				}
			}
		}

		maxBytes := cfg.SpreadsheetMaxBytes()
		raw, _, err := s.blobs.ReadBounded(workCtx, sha256, maxBytes+1)
		if err != nil {
			return nil, 0, 0, err
		}
		if int64(len(raw)) > maxBytes {
			return nil, 0, 0, api.ErrFileTooLarge
		}
		snap, err := snapshotter.BuildSpreadsheetSnapshot(workCtx, docpreview.SpreadsheetMetaRequest{
			Data:            raw,
			Filename:        filename,
			MIMEType:        mimeType,
			MaxRowsPerSheet: cfg.SpreadsheetMaxRowsPerSheet,
			MaxCols:         cfg.SpreadsheetMaxCols,
		})
		if err != nil {
			return nil, 0, 0, mapEngineError(err)
		}
		// Persist compact gzipped JSON snapshot in L2 CAS for cross-restart & multi-replica reuse.
		if gz, gErr := gzipJSON(snap); gErr == nil && len(gz) > 0 && len(gz) <= 32<<20 {
			now := clock.Now(s.clock).UnixMilli()
			if putInfo, pErr := s.blobs.PutBytes(workCtx, gz, "application/gzip", "system:preview", now); pErr == nil && putInfo.SHA256 != "" {
				s.recordSheetSnapshotHash(workCtx, sha256, filename, mimeType, putInfo.SHA256, putInfo.SizeBytes, now)
			}
		}
		return snap, estimateSnapshotBytes(snap), 0, nil
	})
}

func (s *Service) recordSheetSnapshotHash(ctx context.Context, sourceSHA, filename, mimeType, snapBlobHash string, snapBytes, now int64) {
	st, err := s.ds()
	if err != nil {
		return
	}
	art, found, _ := s.getArtifact(ctx, sourceSHA)
	upd := datastore.NewUpdate().
		Set("sourceSha256", sourceSHA).
		Set("sheetSnapshotBlobHash", snapBlobHash).
		Set("lastAccessedAt", now)
	if !found {
		upd = upd.
			Set("status", api.StatusPending).
			Set("sourceFilename", filename).
			Set("sourceMimeType", mimeType).
			Set("artifactSizeBytes", snapBytes).
			Set("updatedAt", now)
	} else if art.SheetSnapshotBlobHash == "" {
		upd = upd.Set("artifactSizeBytes", art.ArtifactSizeBytes+snapBytes)
	}
	_, _ = st.Collection(colArtifacts).UpdateOne(ctx, datastore.Eq("sourceSha256", sourceSHA), upd, datastore.WithUpsert(true))
}

func (s *Service) GetBlobSpreadsheetMeta(ctx context.Context, sha256, filename, mimeType string, hideHiddenSheets bool) (docpreview.SpreadsheetMeta, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled || s.engine == nil || s.blobs == nil {
		return docpreview.SpreadsheetMeta{}, api.ErrUnavailable
	}
	if !cfg.IsFormatAllowed(filename) {
		return docpreview.SpreadsheetMeta{}, api.ErrFormatDisabled
	}
	inspector, ok := s.engine.(docpreview.SpreadsheetInspector)
	if !ok || !inspector.SupportsSpreadsheet(mimeType, filename) {
		return docpreview.SpreadsheetMeta{}, api.ErrUnsupportedFormat
	}
	if snap, err := s.loadSpreadsheetSnapshot(ctx, cfg, sha256, filename, mimeType); err != nil {
		return docpreview.SpreadsheetMeta{}, err
	} else if snap != nil {
		return docpreview.MetaFromSpreadsheetSnapshot(snap, hideHiddenSheets), nil
	}
	maxBytes := cfg.SpreadsheetMaxBytes()
	raw, _, err := s.blobs.ReadBounded(ctx, sha256, maxBytes+1)
	if err != nil {
		return docpreview.SpreadsheetMeta{}, err
	}
	if int64(len(raw)) > maxBytes {
		return docpreview.SpreadsheetMeta{}, api.ErrFileTooLarge
	}
	meta, err := inspector.InspectSpreadsheetMeta(ctx, docpreview.SpreadsheetMetaRequest{
		Data:             raw,
		Filename:         filename,
		MIMEType:         mimeType,
		HideHiddenSheets: hideHiddenSheets,
		MaxRowsPerSheet:  cfg.SpreadsheetMaxRowsPerSheet,
		MaxCols:          cfg.SpreadsheetMaxCols,
	})
	if err != nil {
		return docpreview.SpreadsheetMeta{}, mapEngineError(err)
	}
	return meta, nil
}

func (s *Service) GetBlobSpreadsheetRows(ctx context.Context, sha256, filename, mimeType string, sheetIndex, offset, limit int, query string, filterCol int, hideHiddenSheets, hideFormulas bool) (docpreview.SpreadsheetRowsPage, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled || s.engine == nil || s.blobs == nil {
		return docpreview.SpreadsheetRowsPage{}, api.ErrUnavailable
	}
	if !cfg.IsFormatAllowed(filename) {
		return docpreview.SpreadsheetRowsPage{}, api.ErrFormatDisabled
	}
	inspector, ok := s.engine.(docpreview.SpreadsheetInspector)
	if !ok || !inspector.SupportsSpreadsheet(mimeType, filename) {
		return docpreview.SpreadsheetRowsPage{}, api.ErrUnsupportedFormat
	}
	if limit <= 0 {
		limit = cfg.SpreadsheetPageSize
	}
	if limit > 1000 {
		limit = 1000
	}
	if snap, err := s.loadSpreadsheetSnapshot(ctx, cfg, sha256, filename, mimeType); err != nil {
		return docpreview.SpreadsheetRowsPage{}, err
	} else if snap != nil {
		meta := docpreview.MetaFromSpreadsheetSnapshot(snap, hideHiddenSheets)
		if sheetIndex < 0 || sheetIndex >= len(meta.Sheets) {
			return docpreview.SpreadsheetRowsPage{}, api.ErrNotFound
		}
		page, qErr := docpreview.QuerySpreadsheetSnapshot(snap, docpreview.SpreadsheetRowsRequest{
			SheetIndex:       sheetIndex,
			Offset:           max(offset, 0),
			Limit:            limit,
			Query:            strings.TrimSpace(query),
			FilterCol:        filterCol,
			HideHiddenSheets: hideHiddenSheets,
			HideFormulas:     hideFormulas,
		})
		if qErr != nil {
			return docpreview.SpreadsheetRowsPage{}, mapEngineError(qErr)
		}
		return page, nil
	}
	maxBytes := cfg.SpreadsheetMaxBytes()
	raw, _, err := s.blobs.ReadBounded(ctx, sha256, maxBytes+1)
	if err != nil {
		return docpreview.SpreadsheetRowsPage{}, err
	}
	if int64(len(raw)) > maxBytes {
		return docpreview.SpreadsheetRowsPage{}, api.ErrFileTooLarge
	}
	page, err := inspector.ReadSpreadsheetRows(ctx, docpreview.SpreadsheetRowsRequest{
		Data:             raw,
		Filename:         filename,
		MIMEType:         mimeType,
		SheetIndex:       sheetIndex,
		Offset:           max(offset, 0),
		Limit:            limit,
		Query:            strings.TrimSpace(query),
		FilterCol:        filterCol,
		HideHiddenSheets: hideHiddenSheets,
		HideFormulas:     hideFormulas,
		MaxRowsPerSheet:  cfg.SpreadsheetMaxRowsPerSheet,
		MaxCols:          cfg.SpreadsheetMaxCols,
	})
	if err != nil {
		return docpreview.SpreadsheetRowsPage{}, mapEngineError(err)
	}
	return page, nil
}

func (s *Service) GetBlobSlidesMeta(ctx context.Context, sha256, filename, mimeType string) (docpreview.SlidesMeta, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled || s.engine == nil || s.blobs == nil {
		return docpreview.SlidesMeta{}, api.ErrUnavailable
	}
	if !cfg.IsFormatAllowed(filename) {
		return docpreview.SlidesMeta{}, api.ErrFormatDisabled
	}
	inspector, ok := s.engine.(docpreview.SlideInspector)
	if !ok || !inspector.SupportsSlides(mimeType, filename) {
		return docpreview.SlidesMeta{}, api.ErrUnsupportedFormat
	}
	cacheKey := "slidesmeta:" + sha256
	if s.metaCache != nil {
		if cached, hit := s.metaCache.Get(ctx, cacheKey); hit {
			if sm, ok := cached.(docpreview.SlidesMeta); ok {
				return sm, nil
			}
		}
	}
	// L2 persisted metadata check.
	if art, found, aErr := s.getArtifact(ctx, sha256); aErr == nil && found && strings.TrimSpace(art.SlidesMetaJSON) != "" {
		var parsed docpreview.SlidesMeta
		if json.Unmarshal([]byte(art.SlidesMetaJSON), &parsed) == nil {
			if s.metaCache != nil {
				s.metaCache.Set(ctx, cacheKey, hotcache.Entry{Value: parsed})
			}
			return parsed, nil
		}
	}
	maxBytes := cfg.MaxSourceBytes()
	raw, _, err := s.blobs.ReadBounded(ctx, sha256, maxBytes+1)
	if err != nil {
		return docpreview.SlidesMeta{}, err
	}
	if int64(len(raw)) > maxBytes {
		return docpreview.SlidesMeta{}, api.ErrFileTooLarge
	}
	meta, err := inspector.InspectSlidesMeta(ctx, docpreview.SlidesMetaRequest{
		Data:     raw,
		Filename: filename,
		MIMEType: mimeType,
	})
	if err != nil {
		return docpreview.SlidesMeta{}, mapEngineError(err)
	}
	if s.metaCache != nil {
		s.metaCache.Set(ctx, cacheKey, hotcache.Entry{Value: meta})
	}
	if rawJSON, jErr := json.Marshal(meta); jErr == nil {
		s.recordSlidesMetaJSON(ctx, sha256, filename, mimeType, string(rawJSON))
	}
	return meta, nil
}

func (s *Service) recordSlidesMetaJSON(ctx context.Context, sourceSHA, filename, mimeType, rawJSON string) {
	st, err := s.ds()
	if err != nil {
		return
	}
	now := clock.Now(s.clock).UnixMilli()
	_, found, _ := s.getArtifact(ctx, sourceSHA)
	upd := datastore.NewUpdate().
		Set("sourceSha256", sourceSHA).
		Set("slidesMetaJson", rawJSON).
		Set("lastAccessedAt", now)
	if !found {
		upd = upd.
			Set("status", api.StatusPending).
			Set("sourceFilename", filename).
			Set("sourceMimeType", mimeType).
			Set("updatedAt", now)
	}
	_, _ = st.Collection(colArtifacts).UpdateOne(ctx, datastore.Eq("sourceSha256", sourceSHA), upd, datastore.WithUpsert(true))
}
