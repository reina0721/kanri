package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/api"
	"github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/internal/locales"
)

const (
	PermPreviewRead  = "admin.runtimeconfig.read"
	PermPreviewWrite = "admin.runtimeconfig.write"
)

type Guard interface {
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequirePermission(permission string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type PlatformPermCheck interface {
	AllowedPermission(ctx context.Context, principal access.Principal, permission string) (bool, error)
}

type Handlers struct {
	Service       api.Service
	Guard         Guard
	Responder     transport.Responder
	PermCheck     PlatformPermCheck
	Admission     admission.Policy
	PeerExtractor geoip.PeerExtractor
	Clock         clock.Source
}

func (h Handlers) isSuperAdmin(ctx context.Context, p access.Principal) bool {
	if h.PermCheck == nil || p.AccountID == "" || p.IsScopedToken() {
		return false
	}
	ok, err := h.PermCheck.AllowedPermission(ctx, p, "admin.spaces.override-acl")
	return err == nil && ok
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/preview/status", Handle: h.Guard.RequireSession(h.getStatus)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/preview/render", Handle: h.Guard.RequireActiveSession(h.triggerRender)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/thumbnail", Streaming: true, Handle: h.Guard.RequireSession(h.getThumbnail)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/preview/document", Streaming: true, Handle: h.Guard.RequireSession(h.getPreviewDocument)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/preview/pages/{page}", Streaming: true, Handle: h.Guard.RequireSession(h.getPreviewPage)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/preview/meta", Handle: h.Guard.RequireSession(h.getPreviewMeta)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/preview/spreadsheet/meta", Handle: h.Guard.RequireSession(h.getSpreadsheetMeta)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/preview/spreadsheet/sheets/{sheetIndex}/rows", Handle: h.Guard.RequireSession(h.getSpreadsheetRows)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/preview/slides/meta", Handle: h.Guard.RequireSession(h.getSlidesMeta)},
		{Method: http.MethodGet, Path: "/api/v1/admin/preview/status", Permission: PermPreviewRead, Handle: h.Guard.RequirePermission(PermPreviewRead, h.adminStatus)},
		{Method: http.MethodGet, Path: "/api/v1/admin/preview/failed", Permission: PermPreviewRead, Handle: h.Guard.RequirePermission(PermPreviewRead, h.adminListFailed)},
		{Method: http.MethodPost, Path: "/api/v1/admin/preview/purge", Permission: PermPreviewWrite, Handle: h.Guard.RequirePermission(PermPreviewWrite, h.adminPurge)},
		{Method: http.MethodPost, Path: "/api/v1/admin/preview/retry-failed", Permission: PermPreviewWrite, Handle: h.Guard.RequirePermission(PermPreviewWrite, h.adminRetryFailed)},
		{Method: http.MethodPost, Path: "/api/v1/admin/preview/smoke-test", Permission: PermPreviewWrite, Handle: h.Guard.RequirePermission(PermPreviewWrite, h.adminSmokeTest)},
		{Method: http.MethodPost, Path: "/api/v1/admin/preview/probe", Permission: PermPreviewWrite, Handle: h.Guard.RequirePermission(PermPreviewWrite, h.adminProbeExternal)},
		{Method: http.MethodPost, Path: "/api/v1/admin/preview/libreoffice/probe", Permission: PermPreviewWrite, Handle: h.Guard.RequirePermission(PermPreviewWrite, h.adminProbeLibreOffice)},
		{Method: http.MethodPost, Path: "/api/v1/admin/preview/rasterizer/probe", Permission: PermPreviewWrite, Handle: h.Guard.RequirePermission(PermPreviewWrite, h.adminProbeRasterizer)},
		{Method: http.MethodPost, Path: "/api/v1/admin/preview/ocr/probe", Permission: PermPreviewWrite, Handle: h.Guard.RequirePermission(PermPreviewWrite, h.adminProbeOCR)},
		{Method: http.MethodPost, Path: "/api/v1/admin/preview/watermark-sample", Permission: PermPreviewRead, Handle: h.Guard.RequirePermission(PermPreviewRead, h.adminWatermarkSample)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "preview"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

type artifactDTO struct {
	SourceSHA256      string                   `json:"sourceSha256"`
	Status            string                   `json:"status"`
	PDFBlobHash       string                   `json:"pdfBlobHash,omitempty"`
	ThumbBlobHash     string                   `json:"thumbBlobHash,omitempty"`
	PageCount         int                      `json:"pageCount"`
	ConverterEngine   string                   `json:"converterEngine,omitempty"`
	EngineVersion     string                   `json:"engineVersion,omitempty"`
	RenderProfileHash string                   `json:"renderProfileHash,omitempty"`
	ErrorCode         string                   `json:"errorCode,omitempty"`
	ErrorDetail       string                   `json:"errorDetail,omitempty"`
	SourceFilename    string                   `json:"sourceFilename,omitempty"`
	SourceMIMEType    string                   `json:"sourceMimeType,omitempty"`
	DocMeta           *docpreview.DocumentMeta `json:"docMeta,omitempty"`
	RasterEnforced    bool                     `json:"rasterEnforced,omitempty"`
	DeliveryMode      string                   `json:"deliveryMode,omitempty"`
	OCRStatus         string                   `json:"ocrStatus,omitempty"`
	OCREngine         string                   `json:"ocrEngine,omitempty"`
	OCRUpdatedAt      string                   `json:"ocrUpdatedAt,omitempty"`
	UpdatedAt         string                   `json:"updatedAt,omitempty"`
}

type renderRequest struct {
	Force     bool  `json:"force,omitempty"`
	VersionNo int64 `json:"versionNo,omitempty"`
}

type flexStringList []string

func (l *flexStringList) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*l = nil
		return nil
	}
	if trimmed[0] == '[' {
		var arr []string
		if err := json.Unmarshal(trimmed, &arr); err != nil {
			return err
		}
		out := make([]string, 0, len(arr))
		for _, s := range arr {
			if v := strings.TrimSpace(s); v != "" {
				out = append(out, v)
			}
		}
		*l = out
		return nil
	}
	var csv string
	if err := json.Unmarshal(trimmed, &csv); err != nil {
		return err
	}
	parts := strings.Split(csv, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if v := strings.TrimSpace(p); v != "" {
			out = append(out, v)
		}
	}
	*l = out
	return nil
}

type adminPreviewStatusDTO struct {
	Enabled                bool                            `json:"enabled"`
	ExternalConfigured     bool                            `json:"externalConfigured"`
	ExternalEnabled        bool                            `json:"externalEnabled"`
	ExternalURL            string                          `json:"externalUrl"`
	ConversionStrategy     string                          `json:"conversionStrategy"`
	LibreOfficeConfigured  bool                            `json:"libreofficeConfigured"`
	LibreOfficeBinPath     string                          `json:"libreofficeBinPath,omitempty"`
	RasterizerDriver       string                          `json:"rasterizerDriver"`
	SecureRasterMode       string                          `json:"secureRasterMode"`
	OfficeClientViewerMode string                          `json:"officeClientViewerMode"`
	CJKFontConfigured      bool                            `json:"cjkFontConfigured"`
	WatermarkEnabled       bool                            `json:"watermarkEnabled"`
	WatermarkDeliveryMode  string                          `json:"watermarkDeliveryMode,omitempty"`
	WatermarkTiled         bool                            `json:"watermarkTiled"`
	WatermarkOpacity       float64                         `json:"watermarkOpacity"`
	WatermarkRotation      int                             `json:"watermarkRotation"`
	WatermarkFontSize      int                             `json:"watermarkFontSize"`
	GotenbergImageMaxDPI   int                             `json:"gotenbergImageMaxDpi,omitempty"`
	GotenbergImageQuality  int                             `json:"gotenbergImageQuality,omitempty"`
	CacheEnabled           bool                            `json:"cacheEnabled"`
	LinearizerAvailable    bool                            `json:"linearizerAvailable"`
	SheetSnapshotCount     int64                           `json:"sheetSnapshotCount"`
	RasterPageCount        int64                           `json:"rasterPageCount"`
	OCREnabled             bool                            `json:"ocrEnabled"`
	OCRDriver              string                          `json:"ocrDriver"`
	ArtifactCount          int64                           `json:"artifactCount"`
	ArtifactTotalBytes     int64                           `json:"artifactTotalBytes"`
	FailedCount            int64                           `json:"failedCount"`
	ByEngine               map[string]int64                `json:"byEngine,omitempty"`
	ByStatus               map[string]int64                `json:"byStatus,omitempty"`
	FormatMatrix           []docpreview.FormatSupportEntry `json:"formatMatrix,omitempty"`
}

type probeExternalRequest struct {
	ExternalServiceURL     string         `json:"externalServiceUrl,omitempty"`
	ExternalServiceToken   string         `json:"externalServiceToken,omitempty"`
	ExternalTimeoutSeconds int            `json:"externalTimeoutSeconds,omitempty"`
	AllowedInternalCIDRs   flexStringList `json:"allowedInternalCidrs,omitempty"`
}

type probeLibreOfficeRequest struct {
	LibreOfficeBinPath string `json:"libreofficeBinPath,omitempty"`
}

type probeRasterizerRequest struct {
	Driver               string         `json:"driver,omitempty"`
	BinPath              string         `json:"binPath,omitempty"`
	Endpoint             string         `json:"endpoint,omitempty"`
	Token                string         `json:"token,omitempty"`
	AllowedInternalCIDRs flexStringList `json:"allowedInternalCidrs,omitempty"`
}

type externalProbeDTO struct {
	Configured bool              `json:"configured"`
	Healthy    bool              `json:"healthy"`
	StatusCode int               `json:"statusCode,omitempty"`
	LatencyMs  int64             `json:"latencyMs"`
	Engine     string            `json:"engine,omitempty"`
	Version    string            `json:"version,omitempty"`
	Message    string            `json:"message,omitempty"`
	Submodules map[string]string `json:"submodules,omitempty"`
}

type probeOCRRequest struct {
	Driver               string         `json:"driver,omitempty"`
	Endpoint             string         `json:"endpoint,omitempty"`
	APIToken             string         `json:"apiToken,omitempty"`
	HTTPFormat           string         `json:"httpFormat,omitempty"`
	AcceptsPDF           *bool          `json:"acceptsPdf,omitempty"`
	TesseractBin         string         `json:"tesseractBin,omitempty"`
	Languages            string         `json:"languages,omitempty"`
	TimeoutSeconds       int            `json:"timeoutSeconds,omitempty"`
	AllowedInternalCIDRs flexStringList `json:"allowedInternalCidrs,omitempty"`
}

type ocrProbeDTO struct {
	Driver    string `json:"driver"`
	Healthy   bool   `json:"healthy"`
	LatencyMs int64  `json:"latencyMs"`
	SampleOut string `json:"sampleOut,omitempty"`
	Message   string `json:"message,omitempty"`
}

type watermarkSampleRequest struct {
	Text     string   `json:"text,omitempty"`
	Opacity  *float64 `json:"opacity,omitempty"`
	Rotation *int     `json:"rotation,omitempty"`
	FontSize *int     `json:"fontSize,omitempty"`
	Tiled    *bool    `json:"tiled,omitempty"`
}

type watermarkSampleDTO struct {
	MIMEType   string `json:"mimeType"`
	DataBase64 string `json:"dataBase64"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	Text       string `json:"text"`
}

type failedArtifactsDTO struct {
	Items []artifactDTO `json:"items"`
	Total int64         `json:"total"`
}

type purgeArtifactsRequest struct {
	Scope string `json:"scope,omitempty"`
}

type purgeArtifactsDTO struct {
	DeletedCount int64 `json:"deletedCount"`
}

type retryFailedRequest struct {
	Limit int `json:"limit,omitempty"`
}

type retryFailedDTO struct {
	RetriedCount int `json:"retriedCount"`
}

type smokeTestRequest struct {
	Format     string `json:"format,omitempty"`
	Filename   string `json:"filename,omitempty"`
	DataBase64 string `json:"dataBase64,omitempty"`
}

type smokeTestDTO struct {
	Format               string   `json:"format"`
	Filename             string   `json:"filename"`
	Healthy              bool     `json:"healthy"`
	Engine               string   `json:"engine"`
	EngineVersion        string   `json:"engineVersion,omitempty"`
	LatencyMs            int64    `json:"latencyMs"`
	PageCount            int      `json:"pageCount"`
	PDFSizeBytes         int64    `json:"pdfSizeBytes"`
	ExtractedTextSnippet string   `json:"extractedTextSnippet,omitempty"`
	PreviewDataBase64    string   `json:"previewDataBase64,omitempty"`
	ErrorCode            string   `json:"errorCode,omitempty"`
	Message              string   `json:"message,omitempty"`
	Warnings             []string `json:"warnings,omitempty"`
}

func toArtifactDTO(st api.ArtifactStatus) artifactDTO {
	dto := artifactDTO{
		SourceSHA256:      st.SourceSHA256,
		Status:            st.Status,
		PDFBlobHash:       st.PDFBlobHash,
		ThumbBlobHash:     st.ThumbBlobHash,
		PageCount:         st.PageCount,
		ConverterEngine:   st.ConverterEngine,
		EngineVersion:     st.EngineVersion,
		RenderProfileHash: st.RenderProfileHash,
		ErrorCode:         st.ErrorCode,
		ErrorDetail:       st.ErrorDetail,
		SourceFilename:    st.SourceFilename,
		SourceMIMEType:    st.SourceMIMEType,
		DocMeta:           st.DocMeta,
		RasterEnforced:    st.RasterEnforced,
		DeliveryMode:      st.DeliveryMode,
		OCRStatus:         st.OCRStatus,
		OCREngine:         st.OCREngine,
	}
	if st.OCRUpdatedAt > 0 {
		dto.OCRUpdatedAt = time.UnixMilli(st.OCRUpdatedAt).UTC().Format(time.RFC3339)
	}
	if st.UpdatedAt > 0 {
		dto.UpdatedAt = time.UnixMilli(st.UpdatedAt).UTC().Format(time.RFC3339)
	}
	return dto
}

func parseVersionQuery(r *http.Request) (int64, bool) {
	raw := strings.TrimSpace(r.URL.Query().Get("versionNo"))
	if raw == "" {
		return 0, true
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v < 0 {
		return 0, false
	}
	return v, true
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string) {
	w.Header().Set("Cache-Control", "no-store")
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func (h Handlers) mapErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, api.ErrInvalidInput):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "renderer.invalid_input")
	case errors.Is(err, api.ErrPasswordProtected):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "renderer.password_protected")
	case errors.Is(err, api.ErrFileTooLarge):
		h.writeErr(w, r, http.StatusRequestEntityTooLarge, "renderer.file_too_large")
	case errors.Is(err, api.ErrFormatDisabled):
		h.writeErr(w, r, http.StatusForbidden, "renderer.format_disabled")
	case errors.Is(err, api.ErrForbidden):
		h.writeErr(w, r, http.StatusForbidden, "renderer.forbidden")
	case errors.Is(err, api.ErrNotFound):
		h.writeErr(w, r, http.StatusNotFound, "renderer.not_found")
	case errors.Is(err, api.ErrUnsupportedFormat):
		h.writeErr(w, r, http.StatusUnsupportedMediaType, "renderer.unsupported_format")
	case errors.Is(err, docpreview.ErrCorruptedArchive):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "renderer.corrupted_archive")
	case errors.Is(err, docpreview.ErrConversionTimeout), errors.Is(err, context.DeadlineExceeded):
		h.writeErr(w, r, http.StatusGatewayTimeout, "renderer.timeout")
	case errors.Is(err, docpreview.ErrConversionFailed):
		h.writeErr(w, r, http.StatusBadGateway, "renderer.conversion_failed")
	default:
		h.writeErr(w, r, http.StatusServiceUnavailable, "renderer.unavailable")
	}
}

func (h Handlers) admit(w http.ResponseWriter, r *http.Request, accountID string) (func(), bool) {
	release, allowed, retrySec := admission.BeginWithRetry(r.Context(), h.Admission, admission.Signing, admission.VerifiedUUID(accountID))
	if !allowed {
		w.Header().Set("Cache-Control", "no-store")
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retrySec, "renderer.rate_limited", nil)
		return nil, false
	}
	return release, true
}

func (h Handlers) getStatus(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	verNo, ok := parseVersionQuery(r)
	if spaceID == "" || nodeID == "" || !ok {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "renderer.invalid_input")
		return
	}
	st, err := h.Service.GetNodePreviewStatusVersion(r.Context(), spaceID, nodeID, p.AccountID, h.isSuperAdmin(r.Context(), p), verNo)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toArtifactDTO(st))
}

func (h Handlers) triggerRender(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admit(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	verNo, qOK := parseVersionQuery(r)
	if spaceID == "" || nodeID == "" || !qOK {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "renderer.invalid_input")
		return
	}
	var req renderRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	if req.VersionNo > 0 {
		verNo = req.VersionNo
	}
	st, err := h.Service.TriggerNodeRenderVersion(r.Context(), spaceID, nodeID, p.AccountID, h.isSuperAdmin(r.Context(), p), req.Force, verNo)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toArtifactDTO(st))
}

func (h Handlers) getThumbnail(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	if spaceID == "" || nodeID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "renderer.invalid_input")
		return
	}
	data, mimeType, err := h.Service.GetNodeThumbnail(r.Context(), spaceID, nodeID, p.AccountID, h.isSuperAdmin(r.Context(), p))
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	sum := sha256.Sum256(data)
	etag := `"` + hex.EncodeToString(sum[:]) + `"`
	maxAge := 300
	if prov, ok := h.Service.(interface{ CacheMaxAgeSeconds(context.Context) int }); ok {
		maxAge = prov.CacheMaxAgeSeconds(r.Context())
	}
	cacheCtrl := "private, no-store"
	if maxAge > 0 {
		cacheCtrl = "private, max-age=" + strconv.Itoa(maxAge) + ", must-revalidate"
	}
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", cacheCtrl)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if previewETagMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	// Ignore network write error on streaming response flush after headers sent.
	_, _ = w.Write(data)
}

func parsePreviewByteRange(rng string) (*int64, *int64) {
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

func previewETagMatches(header, etag string) bool {
	if header == "" || etag == "" {
		return false
	}
	cleanTarget := strings.TrimPrefix(strings.TrimSpace(etag), "W/")
	for _, part := range strings.Split(header, ",") {
		cand := strings.TrimPrefix(strings.TrimSpace(part), "W/")
		if cand == "*" || cand == cleanTarget {
			return true
		}
	}
	return false
}

func (h Handlers) getPreviewDocument(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	verNo, vOK := parseVersionQuery(r)
	if spaceID == "" || nodeID == "" || !vOK {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "renderer.invalid_input")
		return
	}
	reader, ok := h.Service.(api.DocumentRangeReader)
	if !ok {
		h.writeErr(w, r, http.StatusServiceUnavailable, "renderer.unavailable")
		return
	}
	startPtr, endPtr := parsePreviewByteRange(r.Header.Get("Range"))
	stream, err := reader.OpenNodePreviewDocumentRange(r.Context(), spaceID, nodeID, p.AccountID, h.isSuperAdmin(r.Context(), p), verNo, startPtr, endPtr)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	defer func() {
		if stream.Body != nil {
			// Response streaming finished; closing releases underlying blob reader resources.
			_ = stream.Body.Close()
		}
	}()

	etag := ""
	if stream.BlobSHA256 != "" && stream.CacheControl != "private, no-store" {
		etag = `"` + stream.BlobSHA256 + `"`
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Kanri-Preview-Mode", "inline-only")
	w.Header().Set("Accept-Ranges", "bytes")
	if stream.CacheControl != "" {
		w.Header().Set("Cache-Control", stream.CacheControl)
	} else {
		w.Header().Set("Cache-Control", "private, no-store")
	}
	if etag != "" {
		w.Header().Set("ETag", etag)
		if !stream.Partial && previewETagMatches(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	ct := stream.ContentType
	if ct == "" {
		ct = "application/pdf"
	}
	w.Header().Set("Content-Type", ct)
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

func (h Handlers) getPreviewPage(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admit(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	pageNum, err := strconv.Atoi(strings.TrimSpace(r.PathValue("page")))
	verNo, vOK := parseVersionQuery(r)
	if spaceID == "" || nodeID == "" || err != nil || pageNum < 1 || !vOK {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "renderer.invalid_input")
		return
	}
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format != "" && format != "auto" && format != "pdf" && format != "image" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "renderer.invalid_input")
		return
	}

	actor := api.WatermarkActor{AccountID: p.AccountID, UID: p.UID}
	var peer netip.Addr
	if h.PeerExtractor != nil {
		peer, _ = h.PeerExtractor.ClientIP(r)
	}
	if !peer.IsValid() {
		if remote, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
			peer = remote.Addr()
		} else {
			peer, _ = netip.ParseAddr(r.RemoteAddr)
		}
	}
	if peer.IsValid() && peer.Zone() == "" {
		actor.ClientIP = peer.Unmap().String()
	}
	res, err := h.Service.GetNodePreviewPageEx(r.Context(), spaceID, nodeID, actor, h.isSuperAdmin(r.Context(), p), pageNum, api.PreviewPageOptions{
		VersionNo: verNo,
		Format:    format,
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	ct := res.MIMEType
	if ct == "" {
		ct = "application/pdf"
	}
	w.Header().Set("Content-Type", ct)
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
	// Ignore network write error on streaming page flush after headers sent.
	_, _ = w.Write(res.Data)
}

func (h Handlers) getPreviewMeta(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	verNo, ok := parseVersionQuery(r)
	if spaceID == "" || nodeID == "" || !ok {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "renderer.invalid_input")
		return
	}
	meta, err := h.Service.GetNodePreviewMeta(r.Context(), spaceID, nodeID, p.AccountID, h.isSuperAdmin(r.Context(), p), verNo)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, meta)
}

func (h Handlers) getSpreadsheetMeta(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	verNo, ok := parseVersionQuery(r)
	if spaceID == "" || nodeID == "" || !ok {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "renderer.invalid_input")
		return
	}
	meta, err := h.Service.GetNodeSpreadsheetMeta(r.Context(), spaceID, nodeID, p.AccountID, h.isSuperAdmin(r.Context(), p), verNo)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, meta)
}

func (h Handlers) getSpreadsheetRows(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	sheetIndex, sErr := strconv.Atoi(strings.TrimSpace(r.PathValue("sheetIndex")))
	verNo, vOK := parseVersionQuery(r)
	if spaceID == "" || nodeID == "" || sErr != nil || sheetIndex < 0 || !vOK {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "renderer.invalid_input")
		return
	}
	offset := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
			offset = v
		}
	}
	limit := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	filterCol := -1
	if raw := strings.TrimSpace(r.URL.Query().Get("filterCol")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
			filterCol = v
		}
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	page, err := h.Service.GetNodeSpreadsheetRows(r.Context(), spaceID, nodeID, p.AccountID, h.isSuperAdmin(r.Context(), p), verNo, sheetIndex, offset, limit, query, filterCol)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, page)
}

func (h Handlers) getSlidesMeta(w http.ResponseWriter, r *http.Request, p access.Principal) {
	spaceID := strings.TrimSpace(r.PathValue("spaceId"))
	nodeID := strings.TrimSpace(r.PathValue("nodeId"))
	verNo, ok := parseVersionQuery(r)
	if spaceID == "" || nodeID == "" || !ok {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "renderer.invalid_input")
		return
	}
	meta, err := h.Service.GetNodeSlidesMeta(r.Context(), spaceID, nodeID, p.AccountID, h.isSuperAdmin(r.Context(), p), verNo)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, meta)
}

func (h Handlers) adminStatus(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	st, err := h.Service.GetAdminStatus(r.Context())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, adminPreviewStatusDTO{
		Enabled:                st.Enabled,
		ExternalConfigured:     st.ExternalConfigured,
		ExternalEnabled:        st.ExternalEnabled,
		ExternalURL:            st.ExternalURL,
		ConversionStrategy:     st.ConversionStrategy,
		LibreOfficeConfigured:  st.LibreOfficeConfigured,
		LibreOfficeBinPath:     st.LibreOfficeBinPath,
		RasterizerDriver:       st.RasterizerDriver,
		SecureRasterMode:       st.SecureRasterMode,
		OfficeClientViewerMode: st.OfficeClientViewerMode,
		CJKFontConfigured:      st.CJKFontConfigured,
		WatermarkEnabled:       st.WatermarkEnabled,
		WatermarkDeliveryMode:  st.WatermarkDeliveryMode,
		WatermarkTiled:         st.WatermarkTiled,
		WatermarkOpacity:       st.WatermarkOpacity,
		WatermarkRotation:      st.WatermarkRotation,
		WatermarkFontSize:      st.WatermarkFontSize,
		GotenbergImageMaxDPI:   st.GotenbergImageMaxDPI,
		GotenbergImageQuality:  st.GotenbergImageQuality,
		CacheEnabled:           st.CacheEnabled,
		LinearizerAvailable:    st.LinearizerAvailable,
		SheetSnapshotCount:     st.SheetSnapshotCount,
		RasterPageCount:        st.RasterPageCount,
		OCREnabled:             st.OCREnabled,
		OCRDriver:              st.OCRDriver,
		ArtifactCount:          st.ArtifactCount,
		ArtifactTotalBytes:     st.ArtifactTotalBytes,
		FailedCount:            st.FailedCount,
		ByEngine:               st.ByEngine,
		ByStatus:               st.ByStatus,
		FormatMatrix:           st.FormatMatrix,
	})
}

func (h Handlers) adminListFailed(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	page, err := h.Service.ListFailedArtifacts(r.Context(), limit)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	items := make([]artifactDTO, 0, len(page.Items))
	for _, it := range page.Items {
		items = append(items, toArtifactDTO(it))
	}
	h.Responder.OK(w, r, failedArtifactsDTO{Items: items, Total: page.Total})
}

func (h Handlers) adminPurge(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req purgeArtifactsRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	res, err := h.Service.PurgeArtifacts(r.Context(), api.PurgeArtifactsInput{Scope: req.Scope})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, purgeArtifactsDTO{DeletedCount: res.DeletedCount})
}

func (h Handlers) adminRetryFailed(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req retryFailedRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	res, err := h.Service.RetryFailedArtifacts(r.Context(), api.RetryFailedInput{Limit: req.Limit})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, retryFailedDTO{RetriedCount: res.RetriedCount})
}

func (h Handlers) adminSmokeTest(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()

	in := api.SmokeTestInput{}
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(16 << 20); err != nil {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "renderer.invalid_input")
			return
		}
		in.Format = strings.TrimSpace(r.FormValue("format"))
		if f, hdr, err := r.FormFile("file"); err == nil && f != nil {
			defer func() {
				// Release uploaded smoke-test sample file after reading into bounded buffer.
				_ = f.Close()
			}()
			raw, rErr := io.ReadAll(io.LimitReader(f, 16<<20))
			if rErr != nil {
				h.writeErr(w, r, http.StatusUnprocessableEntity, "renderer.invalid_input")
				return
			}
			in.Data = raw
			if hdr != nil {
				in.Filename = hdr.Filename
			}
		}
	} else if r.Body != nil && r.ContentLength != 0 {
		var req smokeTestRequest
		if !h.Responder.Decode(w, r, &req) {
			return
		}
		in.Format = req.Format
		in.Filename = req.Filename
		if req.DataBase64 != "" {
			raw, err := base64.StdEncoding.DecodeString(req.DataBase64)
			if err != nil || len(raw) > 16<<20 {
				h.writeErr(w, r, http.StatusUnprocessableEntity, "renderer.invalid_input")
				return
			}
			in.Data = raw
		}
	}

	res, err := h.Service.RunSmokeTest(r.Context(), in)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	dto := smokeTestDTO{
		Format:               res.Format,
		Filename:             res.Filename,
		Healthy:              res.Healthy,
		Engine:               res.Engine,
		EngineVersion:        res.EngineVersion,
		LatencyMs:            res.LatencyMs,
		PageCount:            res.PageCount,
		PDFSizeBytes:         res.PDFSizeBytes,
		ExtractedTextSnippet: res.ExtractedTextSnippet,
		ErrorCode:            res.ErrorCode,
		Message:              res.Message,
		Warnings:             res.Warnings,
	}
	if len(res.PreviewPNG) > 0 {
		dto.PreviewDataBase64 = base64.StdEncoding.EncodeToString(res.PreviewPNG)
	}
	h.Responder.OK(w, r, dto)
}

func (h Handlers) adminProbeExternal(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()

	var req probeExternalRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	res, err := h.Service.ProbeExternal(r.Context(), api.ProbeExternalInput{
		ExternalServiceURL:     req.ExternalServiceURL,
		ExternalServiceToken:   req.ExternalServiceToken,
		ExternalTimeoutSeconds: req.ExternalTimeoutSeconds,
		AllowedInternalCIDRs:   []string(req.AllowedInternalCIDRs),
	})
	if err != nil {
		if errors.Is(err, api.ErrUnavailable) || errors.Is(err, api.ErrInvalidInput) || errors.Is(err, api.ErrForbidden) {
			h.mapErr(w, r, err)
			return
		}
		res.Healthy = false
		if res.Message == "" {
			res.Message = err.Error()
		}
	}
	h.Responder.OK(w, r, externalProbeDTO{
		Configured: res.Configured,
		Healthy:    res.Healthy,
		StatusCode: res.StatusCode,
		LatencyMs:  res.LatencyMs,
		Engine:     res.Engine,
		Version:    res.Version,
		Message:    res.Message,
		Submodules: res.Submodules,
	})
}

func (h Handlers) adminProbeLibreOffice(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()

	var req probeLibreOfficeRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	res, err := h.Service.ProbeLibreOffice(r.Context(), api.ProbeLibreOfficeInput{
		LibreOfficeBinPath: req.LibreOfficeBinPath,
	})
	if err != nil {
		if errors.Is(err, api.ErrUnavailable) || errors.Is(err, api.ErrInvalidInput) || errors.Is(err, api.ErrForbidden) {
			h.mapErr(w, r, err)
			return
		}
		res.Healthy = false
		if res.Message == "" {
			res.Message = err.Error()
		}
	}
	h.Responder.OK(w, r, externalProbeDTO{
		Configured: res.Configured,
		Healthy:    res.Healthy,
		StatusCode: res.StatusCode,
		LatencyMs:  res.LatencyMs,
		Engine:     res.Engine,
		Version:    res.Version,
		Message:    res.Message,
	})
}

func (h Handlers) adminProbeRasterizer(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()

	var req probeRasterizerRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	res, err := h.Service.ProbeRasterizer(r.Context(), api.ProbeRasterizerInput{
		Driver:               req.Driver,
		BinPath:              req.BinPath,
		Endpoint:             req.Endpoint,
		Token:                req.Token,
		AllowedInternalCIDRs: []string(req.AllowedInternalCIDRs),
	})
	if err != nil {
		if errors.Is(err, api.ErrUnavailable) || errors.Is(err, api.ErrInvalidInput) || errors.Is(err, api.ErrForbidden) {
			h.mapErr(w, r, err)
			return
		}
		res.Healthy = false
		if res.Message == "" {
			res.Message = err.Error()
		}
	}
	h.Responder.OK(w, r, externalProbeDTO{
		Configured: res.Configured,
		Healthy:    res.Healthy,
		StatusCode: res.StatusCode,
		LatencyMs:  res.LatencyMs,
		Engine:     res.Engine,
		Version:    res.Version,
		Message:    res.Message,
	})
}

func (h Handlers) adminProbeOCR(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()

	var req probeOCRRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	res, err := h.Service.ProbeOCR(r.Context(), api.ProbeOCRInput{
		Driver:               req.Driver,
		Endpoint:             req.Endpoint,
		APIToken:             req.APIToken,
		HTTPFormat:           req.HTTPFormat,
		AcceptsPDF:           req.AcceptsPDF,
		TesseractBin:         req.TesseractBin,
		Languages:            req.Languages,
		TimeoutSeconds:       req.TimeoutSeconds,
		AllowedInternalCIDRs: []string(req.AllowedInternalCIDRs),
	})
	if err != nil {
		if errors.Is(err, api.ErrUnavailable) || errors.Is(err, api.ErrInvalidInput) || errors.Is(err, api.ErrForbidden) {
			h.mapErr(w, r, err)
			return
		}
		res.Healthy = false
		if res.Message == "" {
			res.Message = err.Error()
		}
	}
	h.Responder.OK(w, r, ocrProbeDTO{
		Driver:    res.Driver,
		Healthy:   res.Healthy,
		LatencyMs: res.LatencyMs,
		SampleOut: res.SampleOut,
		Message:   res.Message,
	})
}

func (h Handlers) adminWatermarkSample(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()

	var req watermarkSampleRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	res, err := h.Service.GenerateWatermarkSample(r.Context(), api.WatermarkSampleInput{
		Text:     req.Text,
		Opacity:  req.Opacity,
		Rotation: req.Rotation,
		FontSize: req.FontSize,
		Tiled:    req.Tiled,
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, watermarkSampleDTO{
		MIMEType:   res.MIMEType,
		DataBase64: base64.StdEncoding.EncodeToString(res.PNGBytes),
		Width:      res.Width,
		Height:     res.Height,
		Text:       res.Text,
	})
}
