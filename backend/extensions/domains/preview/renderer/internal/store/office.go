package store

import (
	"context"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/internal/config"
)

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

func (s *Service) GetNodePreviewStatusVersion(ctx context.Context, spaceID, nodeID, accountID string, superAdmin bool, versionNo int64) (api.ArtifactStatus, error) {
	target, err := s.resolveNodeTarget(ctx, spaceID, nodeID, accountID, superAdmin, versionNo)
	if err != nil {
		return api.ArtifactStatus{}, err
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	rasterEnforced := isRasterEnforced(cfg, target.CanDownload, target.ForceRaster)
	if !cfg.IsFormatAllowed(target.Filename) {
		return api.ArtifactStatus{
			SourceSHA256:   target.BlobHash,
			Status:         api.StatusUnsupported,
			ErrorCode:      "format_disabled",
			SourceFilename: target.Filename,
			SourceMIMEType: target.MIMEType,
			RasterEnforced: rasterEnforced,
		}, nil
	}
	art, found, err := s.getArtifact(ctx, target.BlobHash)
	if err != nil {
		return api.ArtifactStatus{}, err
	}
	if found {
		st := toArtifactStatus(art)
		st.RasterEnforced = rasterEnforced
		return st, nil
	}
	if s.engine != nil && !s.engine.SupportsConvert(target.MIMEType, target.Filename) {
		return api.ArtifactStatus{
			SourceSHA256:   target.BlobHash,
			Status:         api.StatusUnsupported,
			SourceFilename: target.Filename,
			SourceMIMEType: target.MIMEType,
			RasterEnforced: rasterEnforced,
		}, nil
	}
	return api.ArtifactStatus{
		SourceSHA256:   target.BlobHash,
		Status:         api.StatusPending,
		SourceFilename: target.Filename,
		SourceMIMEType: target.MIMEType,
		RasterEnforced: rasterEnforced,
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
	rasterEnforced := isRasterEnforced(cfg, target.CanDownload, target.ForceRaster)
	if !cfg.IsFormatAllowed(target.Filename) {
		return api.ArtifactStatus{
			SourceSHA256:   target.BlobHash,
			Status:         api.StatusUnsupported,
			ErrorCode:      "format_disabled",
			RasterEnforced: rasterEnforced,
		}, api.ErrFormatDisabled
	}
	if !s.engine.SupportsConvert(target.MIMEType, target.Filename) && !strings.HasPrefix(strings.ToLower(target.MIMEType), "image/") && !isOCRImage(target.MIMEType, target.Filename) {
		return api.ArtifactStatus{
			SourceSHA256:   target.BlobHash,
			Status:         api.StatusUnsupported,
			RasterEnforced: rasterEnforced,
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
				return st, nil
			}
			now := clock.Now(s.clock).UnixMilli()
			if upErr := s.upsertArtifact(ctx, artifactDoc{
				SourceSHA256:   target.BlobHash,
				Status:         api.StatusPending,
				SourceFilename: target.Filename,
				SourceMIMEType: target.MIMEType,
				UpdatedAt:      now,
			}); upErr != nil {
				return api.ArtifactStatus{
					SourceSHA256:   target.BlobHash,
					Status:         api.StatusPending,
					RasterEnforced: rasterEnforced,
					UpdatedAt:      now,
				}, nil
			}
			return api.ArtifactStatus{
				SourceSHA256:   target.BlobHash,
				Status:         api.StatusPending,
				RasterEnforced: rasterEnforced,
				UpdatedAt:      now,
			}, nil
		}
	}
	st, err := s.renderBlob(ctx, spaceID, nodeID, target.BlobHash, target.Filename, target.MIMEType, force)
	st.RasterEnforced = rasterEnforced
	return st, err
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
	spaceID, nodeID, sha256, filename, mimeType string,
	page int,
	watermarkText string,
	rasterRequired bool,
	format string,
) (api.PreviewPageResult, error) {
	var pdfBytes []byte
	maxRead := max(cfg.MaxSourceBytes(), 128<<20)
	if isPDF(mimeType, filename) {
		raw, _, err := s.blobs.ReadBounded(ctx, sha256, maxRead)
		if err != nil {
			return api.PreviewPageResult{}, err
		}
		pdfBytes = raw
	} else {
		if !s.engine.SupportsConvert(mimeType, filename) {
			return api.PreviewPageResult{}, api.ErrUnsupportedFormat
		}
		st, err := s.ensureRendered(ctx, spaceID, nodeID, sha256, filename, mimeType, false)
		if err != nil {
			return api.PreviewPageResult{}, err
		}
		if st.PDFBlobHash == "" {
			return api.PreviewPageResult{}, api.ErrUnavailable
		}
		raw, _, err := s.blobs.ReadBounded(ctx, st.PDFBlobHash, maxRead)
		if err != nil {
			return api.PreviewPageResult{}, err
		}
		pdfBytes = raw
	}

	wantRaster := format == "image" || (format != "pdf" && rasterRequired)
	if wantRaster {
		rasterizer, ok := s.engine.(docpreview.PageRasterizer)
		if ok && rasterizer.RasterizerAvailable(ctx) {
			rasterRes, rErr := rasterizer.RasterizePDFPage(ctx, docpreview.RasterPageRequest{
				PDF:  pdfBytes,
				Page: page,
				DPI:  cfg.RasterizerDPI,
			})
			if rErr == nil && len(rasterRes.Data) > 0 {
				imgBytes := rasterRes.Data
				imgMIME := rasterRes.MIMEType
				if imgMIME == "" {
					imgMIME = "image/png"
				}
				watermarked := false
				if watermarkText != "" && cfg.WatermarkEnabled {
					imgWM, wmOK := s.engine.(docpreview.ImageWatermarker)
					if !wmOK {
						return api.PreviewPageResult{}, api.ErrUnavailable
					}
					wmRes, wmErr := imgWM.WatermarkImage(ctx, docpreview.ImageWatermarkRequest{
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
		}
		if format == "image" || (rasterRequired && cfg.SecureRasterFallbackPolicy == docpreview.SecureRasterFallbackFailClosed) {
			return api.PreviewPageResult{}, api.ErrUnavailable
		}
	}

	pageBytes, err := s.engine.ExtractPagePDF(ctx, pdfBytes, page)
	if err != nil {
		return api.PreviewPageResult{}, api.ErrNotFound
	}
	watermarked := false
	if watermarkText != "" && cfg.WatermarkEnabled {
		wm, err := s.engine.WatermarkPDF(ctx, docpreview.WatermarkRequest{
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
	// Serve cached metadata from preview_artifacts if available.
	if art, found, err := s.getArtifact(ctx, target.BlobHash); err == nil && found {
		st := toArtifactStatus(art)
		if st.DocMeta != nil {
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
	return inspector.InspectDocumentMeta(ctx, raw, target.MIMEType, target.Filename)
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
				// Pending marker write is informational; background job is already queued.
				_ = s.upsertArtifact(ctx, artifactDoc{
					SourceSHA256:   sha256,
					Status:         api.StatusPending,
					SourceFilename: filename,
					SourceMIMEType: mimeType,
					UpdatedAt:      now,
				})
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
	maxBytes := cfg.SpreadsheetMaxBytes()
	raw, _, err := s.blobs.ReadBounded(ctx, sha256, maxBytes+1)
	if err != nil {
		return docpreview.SpreadsheetRowsPage{}, err
	}
	if int64(len(raw)) > maxBytes {
		return docpreview.SpreadsheetRowsPage{}, api.ErrFileTooLarge
	}
	if limit <= 0 {
		limit = cfg.SpreadsheetPageSize
	}
	if limit > 1000 {
		limit = 1000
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
	return meta, nil
}
