package httpapi

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

func (h Handlers) officePreview() (api.OfficePreviewStore, bool) {
	op, ok := h.Store.(api.OfficePreviewStore)
	return op, ok && op != nil
}

func (h Handlers) createPDFExportSession(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	op, ok := h.officePreview()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	ver, vOK := parseOptVersion(r)
	if !vOK {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
		return
	}
	ds, err := op.CreatePDFExportSession(
		r.Context(),
		strings.TrimSpace(r.PathValue("spaceId")),
		strings.TrimSpace(r.PathValue("nodeId")),
		ver,
		h.actorForWatermarkReq(r.Context(), r, p),
	)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, map[string]any{
		"nodeId":      ds.NodeID,
		"versionNo":   ds.VersionNo,
		"filename":    ds.Filename,
		"mimeType":    ds.MIMEType,
		"sha256":      ds.SHA256,
		"sizeBytes":   ds.SizeBytes,
		"downloadUrl": ds.DownloadURL,
		"expiresAt":   fmtTime(ds.ExpiresAt),
	})
}

func extractShareCreds(r *http.Request) (viewToken, password, nodeID string) {
	viewToken = strings.TrimSpace(r.Header.Get("X-Kanri-Share-View-Token"))
	if viewToken == "" {
		viewToken = strings.TrimSpace(r.URL.Query().Get("viewToken"))
	}
	password = strings.TrimSpace(r.Header.Get("X-Kanri-Share-Password"))
	if password == "" {
		password = strings.TrimSpace(r.URL.Query().Get("password"))
	}
	nodeID = strings.TrimSpace(r.URL.Query().Get("nodeId"))
	return viewToken, password, nodeID
}

func toSharePreviewStatusDTO(st api.SharePreviewStatus) map[string]any {
	dto := map[string]any{
		"sourceSha256": st.SourceSHA256,
		"status":       st.Status,
		"pageCount":    st.PageCount,
	}
	if st.ConverterEngine != "" {
		dto["converterEngine"] = st.ConverterEngine
	}
	if st.EngineVersion != "" {
		dto["engineVersion"] = st.EngineVersion
	}
	if st.ErrorCode != "" {
		dto["errorCode"] = st.ErrorCode
	}
	if st.ErrorDetail != "" {
		dto["errorDetail"] = st.ErrorDetail
	}
	if st.DeliveryMode != "" {
		dto["deliveryMode"] = st.DeliveryMode
	}
	if st.UpdatedAt > 0 {
		dto["updatedAt"] = time.UnixMilli(st.UpdatedAt).UTC().Format(time.RFC3339)
	}
	return dto
}

func (h Handlers) sharePreviewStatus(w http.ResponseWriter, r *http.Request, p *access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	op, ok := h.officePreview()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	viewToken, password, nodeID := extractShareCreds(r)
	actor, err := h.viewer(w, r, p, viewToken, "", true, true)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	st, err := op.GetSharePreviewStatus(r.Context(), strings.TrimSpace(r.PathValue("token")), password, nodeID, actor, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toSharePreviewStatusDTO(st))
}

type sharePreviewRenderRequest struct {
	Force     bool   `json:"force,omitempty"`
	NodeID    string `json:"nodeId,omitempty"`
	ViewToken string `json:"viewToken,omitempty"`
	Password  string `json:"password,omitempty"`
}

func (h Handlers) sharePreviewRender(w http.ResponseWriter, r *http.Request, p *access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	op, ok := h.officePreview()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	accountID := ""
	if p != nil {
		accountID = p.AccountID
	}
	release, ok := h.admitWrite(w, r, accountID)
	if !ok {
		return
	}
	defer release()

	viewToken, password, nodeID := extractShareCreds(r)
	var req sharePreviewRenderRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	if req.ViewToken != "" {
		viewToken = req.ViewToken
	}
	if req.Password != "" {
		password = req.Password
	}
	if req.NodeID != "" {
		nodeID = req.NodeID
	}
	actor, err := h.viewer(w, r, p, viewToken, "", true, true)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	st, err := op.TriggerSharePreviewRender(r.Context(), strings.TrimSpace(r.PathValue("token")), password, nodeID, req.Force, actor, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toSharePreviewStatusDTO(st))
}

func parseShareByteRange(rng string) (*int64, *int64) {
	var startPtr, endPtr *int64
	if rng := strings.TrimSpace(rng); strings.HasPrefix(rng, "bytes=") {
		spec := strings.TrimPrefix(rng, "bytes=")
		if comma := strings.IndexByte(spec, ','); comma >= 0 {
			spec = spec[:comma]
		}
		if idx := strings.IndexByte(spec, '-'); idx >= 0 {
			left := strings.TrimSpace(spec[:idx])
			right := strings.TrimSpace(spec[idx+1:])
			if left != "" {
				if v, err := strconv.ParseInt(left, 10, 64); err == nil && v >= 0 {
					startPtr = &v
				}
			}
			if right != "" {
				if v, err := strconv.ParseInt(right, 10, 64); err == nil && v >= 0 {
					endPtr = &v
				}
			}
		}
	}
	return startPtr, endPtr
}

func (h Handlers) sharePreviewDocument(w http.ResponseWriter, r *http.Request, p *access.Principal) {
	reader, ok := h.Store.(api.SharePreviewDocumentReader)
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	viewToken, password, nodeID := extractShareCreds(r)
	actor, err := h.viewer(w, r, p, viewToken, "", true, true)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	startPtr, endPtr := parseShareByteRange(r.Header.Get("Range"))
	stream, err := reader.OpenSharePreviewDocumentRange(r.Context(), strings.TrimSpace(r.PathValue("token")), password, nodeID, startPtr, endPtr, actor, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	defer func() {
		if stream.Body != nil {
			// Share preview PDF stream finished; closing releases underlying blob reader resources.
			_ = stream.Body.Close()
		}
	}()
	ct := stream.ContentType
	if ct == "" {
		ct = "application/pdf"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Kanri-Preview-Mode", "inline-only")
	if stream.ContentLength >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(stream.ContentLength, 10))
	}
	if stream.Partial && stream.ContentRange != "" {
		w.Header().Set("Content-Range", stream.ContentRange)
		w.WriteHeader(http.StatusPartialContent)
	} else {
		w.WriteHeader(http.StatusOK)
	}
	_, _ = io.Copy(w, stream.Body)
}

func (h Handlers) sharePreviewPage(w http.ResponseWriter, r *http.Request, p *access.Principal) {
	op, ok := h.officePreview()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	pageNum, err := strconv.Atoi(strings.TrimSpace(r.PathValue("page")))
	if err != nil || pageNum < 1 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
		return
	}
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format != "" && format != "auto" && format != "pdf" && format != "image" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
		return
	}
	viewToken, password, nodeID := extractShareCreds(r)
	actor, err := h.viewer(w, r, p, viewToken, "", true, true)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	res, err := op.GetSharePreviewPage(r.Context(), strings.TrimSpace(r.PathValue("token")), password, nodeID, pageNum, format, actor, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	w.Header().Set("Content-Type", res.ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(res.Data)))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Kanri-Preview-Mode", "inline-only")
	if res.Watermarked {
		w.Header().Set("X-Kanri-Watermarked", "true")
	}
	if res.Rasterized {
		w.Header().Set("X-Kanri-Preview-Rasterized", "true")
	}
	w.WriteHeader(http.StatusOK)
	// Ignore network write error on streaming share page response after headers sent.
	_, _ = w.Write(res.Data)
}

func (h Handlers) shareSpreadsheetMeta(w http.ResponseWriter, r *http.Request, p *access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	op, ok := h.officePreview()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	viewToken, password, nodeID := extractShareCreds(r)
	actor, err := h.viewer(w, r, p, viewToken, "", true, true)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	meta, err := op.GetShareSpreadsheetMeta(r.Context(), strings.TrimSpace(r.PathValue("token")), password, nodeID, actor, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, meta)
}

func (h Handlers) shareSpreadsheetRows(w http.ResponseWriter, r *http.Request, p *access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	op, ok := h.officePreview()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	sheetIndex, err := strconv.Atoi(strings.TrimSpace(r.PathValue("sheetIndex")))
	if err != nil || sheetIndex < 0 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "spaces.invalid_input", nil)
		return
	}
	offset := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		if v, e := strconv.Atoi(raw); e == nil && v >= 0 {
			offset = v
		}
	}
	limit := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if v, e := strconv.Atoi(raw); e == nil && v > 0 {
			limit = v
		}
	}
	filterCol := -1
	if raw := strings.TrimSpace(r.URL.Query().Get("filterCol")); raw != "" {
		if v, e := strconv.Atoi(raw); e == nil && v >= 0 {
			filterCol = v
		}
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	viewToken, password, nodeID := extractShareCreds(r)
	actor, err := h.viewer(w, r, p, viewToken, "", true, true)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	page, err := op.GetShareSpreadsheetRows(r.Context(), strings.TrimSpace(r.PathValue("token")), password, nodeID, sheetIndex, offset, limit, query, filterCol, actor, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, page)
}

func (h Handlers) shareSlidesMeta(w http.ResponseWriter, r *http.Request, p *access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	op, ok := h.officePreview()
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "spaces.unavailable", nil)
		return
	}
	viewToken, password, nodeID := extractShareCreds(r)
	actor, err := h.viewer(w, r, p, viewToken, "", true, true)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	meta, err := op.GetShareSlidesMeta(r.Context(), strings.TrimSpace(r.PathValue("token")), password, nodeID, actor, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, meta)
}
