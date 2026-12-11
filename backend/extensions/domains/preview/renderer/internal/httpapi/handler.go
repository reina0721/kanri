package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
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
	if h.PermCheck == nil || p.AccountID == "" || p.AuthMethod == access.AuthPAT {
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
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/nodes/{nodeId}/preview/pages/{page}", Streaming: true, Handle: h.Guard.RequireSession(h.getPreviewPage)},
		{Method: http.MethodGet, Path: "/api/v1/admin/preview/status", Permission: PermPreviewRead, Handle: h.Guard.RequirePermission(PermPreviewRead, h.adminStatus)},
		{Method: http.MethodPost, Path: "/api/v1/admin/preview/probe", Permission: PermPreviewWrite, Handle: h.Guard.RequirePermission(PermPreviewWrite, h.adminProbeExternal)},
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
	SourceSHA256  string `json:"sourceSha256"`
	Status        string `json:"status"`
	PDFBlobHash   string `json:"pdfBlobHash,omitempty"`
	ThumbBlobHash string `json:"thumbBlobHash,omitempty"`
	PageCount     int    `json:"pageCount"`
	ErrorCode     string `json:"errorCode,omitempty"`
	OCRStatus     string `json:"ocrStatus,omitempty"`
	OCREngine     string `json:"ocrEngine,omitempty"`
	OCRUpdatedAt  string `json:"ocrUpdatedAt,omitempty"`
	UpdatedAt     string `json:"updatedAt,omitempty"`
}

type renderRequest struct {
	Force bool `json:"force,omitempty"`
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
	Enabled            bool    `json:"enabled"`
	ExternalConfigured bool    `json:"externalConfigured"`
	ExternalEnabled    bool    `json:"externalEnabled"`
	ExternalURL        string  `json:"externalUrl"`
	CJKFontConfigured  bool    `json:"cjkFontConfigured"`
	WatermarkEnabled   bool    `json:"watermarkEnabled"`
	WatermarkTiled     bool    `json:"watermarkTiled"`
	WatermarkOpacity   float64 `json:"watermarkOpacity"`
	WatermarkRotation  int     `json:"watermarkRotation"`
	WatermarkFontSize  int     `json:"watermarkFontSize"`
	OCREnabled         bool    `json:"ocrEnabled"`
	OCRDriver          string  `json:"ocrDriver"`
	ArtifactCount      int64   `json:"artifactCount"`
	ArtifactTotalBytes int64   `json:"artifactTotalBytes"`
}

type probeExternalRequest struct {
	ExternalServiceURL     string         `json:"externalServiceUrl,omitempty"`
	ExternalServiceToken   string         `json:"externalServiceToken,omitempty"`
	ExternalTimeoutSeconds int            `json:"externalTimeoutSeconds,omitempty"`
	AllowedInternalCIDRs   flexStringList `json:"allowedInternalCidrs,omitempty"`
}

type externalProbeDTO struct {
	Configured bool   `json:"configured"`
	Healthy    bool   `json:"healthy"`
	StatusCode int    `json:"statusCode,omitempty"`
	LatencyMs  int64  `json:"latencyMs"`
	Version    string `json:"version,omitempty"`
	Message    string `json:"message,omitempty"`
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

func toArtifactDTO(st api.ArtifactStatus) artifactDTO {
	dto := artifactDTO{
		SourceSHA256:  st.SourceSHA256,
		Status:        st.Status,
		PDFBlobHash:   st.PDFBlobHash,
		ThumbBlobHash: st.ThumbBlobHash,
		PageCount:     st.PageCount,
		ErrorCode:     st.ErrorCode,
		OCRStatus:     st.OCRStatus,
		OCREngine:     st.OCREngine,
	}
	if st.OCRUpdatedAt > 0 {
		dto.OCRUpdatedAt = time.UnixMilli(st.OCRUpdatedAt).UTC().Format(time.RFC3339)
	}
	if st.UpdatedAt > 0 {
		dto.UpdatedAt = time.UnixMilli(st.UpdatedAt).UTC().Format(time.RFC3339)
	}
	return dto
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string) {
	w.Header().Set("Cache-Control", "no-store")
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func (h Handlers) mapErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, api.ErrInvalidInput):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "renderer.invalid_input")
	case errors.Is(err, api.ErrForbidden):
		h.writeErr(w, r, http.StatusForbidden, "renderer.forbidden")
	case errors.Is(err, api.ErrNotFound):
		h.writeErr(w, r, http.StatusNotFound, "renderer.not_found")
	case errors.Is(err, api.ErrUnsupportedFormat):
		h.writeErr(w, r, http.StatusUnsupportedMediaType, "renderer.unsupported_format")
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
	if spaceID == "" || nodeID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "renderer.invalid_input")
		return
	}
	st, err := h.Service.GetNodePreviewStatus(r.Context(), spaceID, nodeID, p.AccountID, h.isSuperAdmin(r.Context(), p))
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
	if spaceID == "" || nodeID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "renderer.invalid_input")
		return
	}
	var req renderRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	st, err := h.Service.TriggerNodeRender(r.Context(), spaceID, nodeID, p.AccountID, h.isSuperAdmin(r.Context(), p), req.Force)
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
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	// Ignore network write error on streaming response flush after headers sent.
	_, _ = w.Write(data)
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
	if spaceID == "" || nodeID == "" || err != nil || pageNum < 1 {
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
	pdfBytes, watermarked, err := h.Service.GetNodePreviewPage(r.Context(), spaceID, nodeID, actor, h.isSuperAdmin(r.Context(), p), pageNum)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Length", strconv.Itoa(len(pdfBytes)))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Kanri-Preview-Mode", "inline-only")
	if watermarked {
		w.Header().Set("X-Kanri-Watermarked", "true")
	}
	w.WriteHeader(http.StatusOK)
	// Ignore network write error on streaming page PDF flush after headers sent.
	_, _ = w.Write(pdfBytes)
}

func (h Handlers) adminStatus(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	st, err := h.Service.GetAdminStatus(r.Context())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, adminPreviewStatusDTO{
		Enabled:            st.Enabled,
		ExternalConfigured: st.ExternalConfigured,
		ExternalEnabled:    st.ExternalEnabled,
		ExternalURL:        st.ExternalURL,
		CJKFontConfigured:  st.CJKFontConfigured,
		WatermarkEnabled:   st.WatermarkEnabled,
		WatermarkTiled:     st.WatermarkTiled,
		WatermarkOpacity:   st.WatermarkOpacity,
		WatermarkRotation:  st.WatermarkRotation,
		WatermarkFontSize:  st.WatermarkFontSize,
		OCREnabled:         st.OCREnabled,
		OCRDriver:          st.OCRDriver,
		ArtifactCount:      st.ArtifactCount,
		ArtifactTotalBytes: st.ArtifactTotalBytes,
	})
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
