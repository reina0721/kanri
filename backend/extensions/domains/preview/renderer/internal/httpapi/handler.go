package httpapi

import (
	"context"
	"errors"
	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/api"
	"github.com/reina0721/kanri/backend/extensions/domains/preview/renderer/internal/locales"
)

type Guard interface {
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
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
	UpdatedAt     string `json:"updatedAt,omitempty"`
}

type renderRequest struct {
	Force bool `json:"force,omitempty"`
}

func toArtifactDTO(st api.ArtifactStatus) artifactDTO {
	dto := artifactDTO{
		SourceSHA256:  st.SourceSHA256,
		Status:        st.Status,
		PDFBlobHash:   st.PDFBlobHash,
		ThumbBlobHash: st.ThumbBlobHash,
		PageCount:     st.PageCount,
		ErrorCode:     st.ErrorCode,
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
