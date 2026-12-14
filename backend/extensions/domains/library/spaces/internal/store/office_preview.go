package store

import (
	"context"
	"path"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

var _ api.OfficePreviewStore = (*Store)(nil)

func pdfExportFilename(name string) string {
	ext := path.Ext(name)
	if strings.EqualFold(ext, ".pdf") {
		return name
	}
	stem := strings.TrimSuffix(name, ext)
	if stem == "" {
		stem = "document"
	}
	return stem + ".pdf"
}

// CreatePDFExportSession mints a short-lived controlled download session that streams
// an Office document converted to PDF, enforcing download capability, sensitivity labels,
// DLP CIDR allowlists, step-up 2FA, and download watermarking identically to CreateDownloadSession.
func (s *Store) CreatePDFExportSession(ctx context.Context, spaceID, nodeID string, versionNo *int64, actor api.Actor) (api.DownloadSession, error) {
	if !actor.ScopeAllowed("files:download") {
		return api.DownloadSession{}, api.ErrForbidden
	}
	doc, err := s.loadActiveNode(ctx, spaceID, nodeID)
	if err != nil {
		return api.DownloadSession{}, err
	}
	if doc.Kind != api.NodeKindFile {
		return api.DownloadSession{}, api.ErrNotAFile
	}
	if doc.PreviewKind != "office" && doc.PreviewKind != "pdf" {
		return api.DownloadSession{}, api.ErrInvalidInput
	}
	dec, err := s.requireVisibleAndCap(ctx, spaceID, doc.NodeID, doc.AncestorIDs, actor, capDownload)
	if err != nil {
		return api.DownloadSession{}, err
	}
	sp, err := s.loadActiveSpace(ctx, spaceID)
	if err != nil {
		return api.DownloadSession{}, err
	}
	sensPol, err := s.resolveNodeSensitivity(ctx, sp, doc)
	if err != nil {
		return api.DownloadSession{}, err
	}
	var effPolicy EffectiveNodePolicy
	if s.policyEval != nil {
		if p, e := s.policyEval.EffectiveNodePolicy(ctx, spaceID, doc.NodeID, doc.AncestorIDs); e == nil {
			effPolicy = p
		}
	}
	if err := s.checkDownloadPolicyWithSensitivity(ctx, doc, actor, effPolicy, sensPol); err != nil {
		return api.DownloadSession{}, err
	}
	hash, size, mime, ver, err := s.resolveFileBlob(ctx, doc, versionNo, actor, dec)
	if err != nil {
		return api.DownloadSession{}, err
	}
	dlWatermark := ""
	if (sp.WatermarkEnabled && sp.WatermarkOnDownload) || sensPol.ForceWatermark {
		dlWatermark = s.watermarkText(sp, doc.Name, actor, sensPol.ForceWatermark)
	}
	grantInput := StreamGrantInput{
		SHA256:        hash,
		Filename:      doc.Name,
		MIMEType:      mime,
		AccountID:     actor.AccountID,
		WatermarkText: dlWatermark,
		TTL:           defaultStreamGrantTTL,
	}
	allowedCIDRs := intersectAllowedCIDRs(effPolicy.AllowedCIDRs, sensPol.AllowedCidrs)

	var grant PresignedGrant
	if doc.PreviewKind == "office" {
		pdfSigner, ok := s.blobGrants.(pdfExportGrants)
		if !ok {
			return api.DownloadSession{}, datastore.ErrUnavailable
		}
		grant, err = pdfSigner.IssuePDFExportGrantWithCIDRs(ctx, grantInput, allowedCIDRs)
	} else if len(allowedCIDRs) > 0 {
		if cidrsSigner, ok := s.blobGrants.(blobGrantsWithCIDRs); ok {
			grant, err = cidrsSigner.IssueDownloadGrantWithCIDRs(ctx, grantInput, allowedCIDRs)
		} else {
			grant, err = s.blobGrants.IssueDownloadGrant(ctx, grantInput)
		}
	} else {
		grant, err = s.blobGrants.IssueDownloadGrant(ctx, grantInput)
	}
	if err != nil {
		return api.DownloadSession{}, err
	}
	s.trackNodeMetric(spaceID, doc.NodeID, 0, 1, 0)
	return api.DownloadSession{
		NodeID:      doc.NodeID,
		VersionNo:   ver,
		Filename:    pdfExportFilename(doc.Name),
		MIMEType:    "application/pdf",
		SHA256:      hash,
		SizeBytes:   size,
		DownloadURL: grant.URL,
		ExpiresAt:   grant.ExpiresAt,
	}, nil
}

type resolvedSharePreviewTarget struct {
	Share           shareAccess
	Space           spaceDoc
	Node            nodeDoc
	Sensitivity     SensitivityPolicy
	WatermarkText   string
	PreviewOnly     bool
	ForceRaster     bool
}

func (s *Store) resolveSharePreviewTarget(ctx context.Context, rawToken, password, nodeID string, actor api.Actor, now int64) (resolvedSharePreviewTarget, error) {
	if s.previewSvc == nil {
		return resolvedSharePreviewTarget{}, datastore.ErrUnavailable
	}
	var out resolvedSharePreviewTarget
	_, err := s.withShareView(ctx, rawToken, password, actor, now, func(d shareAccess, root nodeDoc, sp spaceDoc, issuer api.Actor, _ shareView) error {
		targetID := strings.TrimSpace(nodeID)
		if targetID == "" {
			targetID = root.NodeID
		}
		node, err := s.shareTarget(ctx, d, root, targetID, issuer)
		if err != nil {
			return err
		}
		if node.Kind != api.NodeKindFile || node.BlobHash == "" {
			return api.ErrNotAFile
		}
		sensPol, err := s.resolveNodeSensitivity(ctx, sp, node)
		if err != nil {
			return err
		}
		if err := checkSensitivityShare(sensPol, d.AccessScope, ""); err != nil {
			return err
		}
		_, wmText := s.renderShareWatermark(sp, node, d.shareDoc, actor)
		if sensPol.ForceWatermark {
			wmText = s.watermarkText(sp, node.Name, actor, true)
		}
		forceRaster := false
		if s.sensitivity != nil {
			if rp, ok := s.sensitivity.(rasterSensitivityResolver); ok {
				labelIDs := s.collectNodeLabelIDs(ctx, sp, node)
				if len(labelIDs) > 0 {
					if reqRaster, rErr := rp.RequiresRasterPreview(ctx, labelIDs); rErr == nil && reqRaster {
						forceRaster = true
					}
				}
			}
		}
		out = resolvedSharePreviewTarget{
			Share:         d,
			Space:         sp,
			Node:          node,
			Sensitivity:   sensPol,
			WatermarkText: wmText,
			PreviewOnly:   d.Mode == api.ShareModePreviewOnly || sensPol.DisableDownload,
			ForceRaster:   forceRaster,
		}
		return nil
	})
	return out, err
}

func (s *Store) collectNodeLabelIDs(ctx context.Context, sp spaceDoc, doc nodeDoc) []string {
	ids := make([]string, 0, len(doc.AncestorIDs)+2)
	add := func(id string) {
		trimmed := strings.TrimSpace(id)
		if trimmed != "" && !slices.Contains(ids, trimmed) {
			ids = append(ids, trimmed)
		}
	}
	add(sp.DefaultSensitivityLabelID)
	if len(doc.AncestorIDs) > 0 {
		if st, err := s.store(); err == nil {
			if ancDocs, err := datastore.FindAll[nodeDoc](
				ctx,
				st.Collection(colNodes),
				datastore.And(datastore.Eq("spaceId", doc.SpaceID), datastore.In("nodeId", doc.AncestorIDs...)),
				datastore.WithProjection("nodeId", "sensitivityLabelId"),
			); err == nil {
				byID := make(map[string]string, len(ancDocs))
				for _, a := range ancDocs {
					byID[a.NodeID] = a.SensitivityLabelID
				}
				for _, aid := range doc.AncestorIDs {
					add(byID[aid])
				}
			}
		}
	}
	add(doc.SensitivityLabelID)
	return ids
}

func shareDeliveryMode(t resolvedSharePreviewTarget) string {
	if t.ForceRaster {
		return docpreview.DeliveryModePagedRaster
	}
	if t.WatermarkText != "" || t.PreviewOnly {
		return docpreview.DeliveryModePagedPDF
	}
	return docpreview.DeliveryModePDFRange
}

func (s *Store) GetSharePreviewStatus(ctx context.Context, rawToken, password, nodeID string, actor api.Actor, now int64) (api.SharePreviewStatus, error) {
	t, err := s.resolveSharePreviewTarget(ctx, rawToken, password, nodeID, actor, now)
	if err != nil {
		return api.SharePreviewStatus{}, err
	}
	st, err := s.previewSvc.GetBlobPreviewStatus(ctx, t.Node.BlobHash, t.Node.Name, t.Node.MIMEType)
	if err != nil {
		return api.SharePreviewStatus{}, err
	}
	return api.SharePreviewStatus{
		SourceSHA256:    st.SourceSHA256,
		Status:          st.Status,
		PageCount:       st.PageCount,
		ConverterEngine: st.ConverterEngine,
		EngineVersion:   st.EngineVersion,
		ErrorCode:       st.ErrorCode,
		ErrorDetail:     st.ErrorDetail,
		DeliveryMode:    shareDeliveryMode(t),
		UpdatedAt:       st.UpdatedAt,
	}, nil
}

func (s *Store) TriggerSharePreviewRender(ctx context.Context, rawToken, password, nodeID string, force bool, actor api.Actor, now int64) (api.SharePreviewStatus, error) {
	t, err := s.resolveSharePreviewTarget(ctx, rawToken, password, nodeID, actor, now)
	if err != nil {
		return api.SharePreviewStatus{}, err
	}
	st, err := s.previewSvc.TriggerBlobRender(ctx, t.Node.BlobHash, t.Node.Name, t.Node.MIMEType, force)
	if err != nil {
		return api.SharePreviewStatus{}, err
	}
	return api.SharePreviewStatus{
		SourceSHA256:    st.SourceSHA256,
		Status:          st.Status,
		PageCount:       st.PageCount,
		ConverterEngine: st.ConverterEngine,
		EngineVersion:   st.EngineVersion,
		ErrorCode:       st.ErrorCode,
		ErrorDetail:     st.ErrorDetail,
		DeliveryMode:    shareDeliveryMode(t),
		UpdatedAt:       st.UpdatedAt,
	}, nil
}

func (s *Store) OpenSharePreviewDocumentRange(ctx context.Context, rawToken, password, nodeID string, rangeStart, rangeEnd *int64, actor api.Actor, now int64) (api.SharePreviewDocumentStream, error) {
	t, err := s.resolveSharePreviewTarget(ctx, rawToken, password, nodeID, actor, now)
	if err != nil {
		return api.SharePreviewDocumentStream{}, err
	}
	// Fail-closed: share Range PDF streaming is only allowed when no server watermark,
	// no raster enforcement, and no preview-only restriction applies.
	if shareDeliveryMode(t) != docpreview.DeliveryModePDFRange {
		return api.SharePreviewDocumentStream{}, api.ErrForbidden
	}
	opener, ok := s.previewSvc.(sharePreviewDocumentRangeOpener)
	if !ok {
		return api.SharePreviewDocumentStream{}, datastore.ErrUnavailable
	}
	return opener.OpenBlobPreviewDocumentRange(ctx, t.Node.BlobHash, t.Node.Name, t.Node.MIMEType, false, rangeStart, rangeEnd)
}

func (s *Store) GetSharePreviewPage(ctx context.Context, rawToken, password, nodeID string, page int, format string, actor api.Actor, now int64) (api.SharePreviewPageResult, error) {
	if page < 1 {
		return api.SharePreviewPageResult{}, api.ErrInvalidInput
	}
	t, err := s.resolveSharePreviewTarget(ctx, rawToken, password, nodeID, actor, now)
	if err != nil {
		return api.SharePreviewPageResult{}, err
	}
	data, ct, wm, err := s.previewSvc.GetBlobPreviewPage(ctx, t.Node.BlobHash, t.Node.Name, t.Node.MIMEType, page, t.WatermarkText, t.ForceRaster, format)
	if err != nil {
		return api.SharePreviewPageResult{}, err
	}
	if ct == "" {
		ct = "application/pdf"
	}
	return api.SharePreviewPageResult{
		Data:        data,
		ContentType: ct,
		Watermarked: wm,
		Rasterized:  strings.HasPrefix(ct, "image/"),
	}, nil
}

func (s *Store) GetShareSpreadsheetMeta(ctx context.Context, rawToken, password, nodeID string, actor api.Actor, now int64) (docpreview.SpreadsheetMeta, error) {
	t, err := s.resolveSharePreviewTarget(ctx, rawToken, password, nodeID, actor, now)
	if err != nil {
		return docpreview.SpreadsheetMeta{}, err
	}
	return s.previewSvc.GetBlobSpreadsheetMeta(ctx, t.Node.BlobHash, t.Node.Name, t.Node.MIMEType, t.PreviewOnly)
}

func (s *Store) GetShareSpreadsheetRows(ctx context.Context, rawToken, password, nodeID string, sheetIndex, offset, limit int, query string, filterCol int, actor api.Actor, now int64) (docpreview.SpreadsheetRowsPage, error) {
	t, err := s.resolveSharePreviewTarget(ctx, rawToken, password, nodeID, actor, now)
	if err != nil {
		return docpreview.SpreadsheetRowsPage{}, err
	}
	return s.previewSvc.GetBlobSpreadsheetRows(ctx, t.Node.BlobHash, t.Node.Name, t.Node.MIMEType, sheetIndex, offset, limit, query, filterCol, t.PreviewOnly, t.PreviewOnly)
}

func (s *Store) GetShareSlidesMeta(ctx context.Context, rawToken, password, nodeID string, actor api.Actor, now int64) (docpreview.SlidesMeta, error) {
	t, err := s.resolveSharePreviewTarget(ctx, rawToken, password, nodeID, actor, now)
	if err != nil {
		return docpreview.SlidesMeta{}, err
	}
	return s.previewSvc.GetBlobSlidesMeta(ctx, t.Node.BlobHash, t.Node.Name, t.Node.MIMEType)
}
