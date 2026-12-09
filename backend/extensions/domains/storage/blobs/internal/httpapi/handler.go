package httpapi

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/api"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/blobs"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/locales"
)

const (
	maxCheckHashes = 500
	defaultOwnerID = "domains.blobs"
)

type Guard interface {
	Optional(func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type LocalTokenClaims = objectstore.LocalTokenClaims

type LocalTokenHandler = objectstore.LocalTokenHandler

type DLPCheckIPResult = struct {
	Allowed bool
	Reason  string
}

type DLPEvaluator interface {
	CheckDownloadIP(ctx context.Context, clientIP string, nodeAllowedCIDRs []string) DLPCheckIPResult
}

type ShareAuthorizer interface {
	AuthorizeShareStream(context.Context, api.ShareStreamCheck) error
}

type Handlers struct {
	ShareGrants      api.ShareGrants
	ShareAuthorizer  ShareAuthorizer
	OwnerID          string
	Store            api.Store
	Grants           api.Grants
	BlobRouter       objectstore.Router
	Objects          objectstore.Store
	LocalTokens      LocalTokenHandler
	Guard            Guard
	Responder        transport.Responder
	Admission        admission.Policy
	Clock            clock.Source
	DLP              DLPEvaluator
	PeerExtractor    geoip.PeerExtractor
	CookieTransport  transport.CookieTransport
	PreviewConverter docpreview.Converter
}

func (h Handlers) clientIP(r *http.Request) string {
	if h.PeerExtractor != nil {
		if addr, ok := h.PeerExtractor.ClientIP(r); ok && addr.IsValid() {
			return addr.Unmap().String()
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func (h Handlers) ownerID() string {
	if strings.TrimSpace(h.OwnerID) != "" {
		return h.OwnerID
	}
	return defaultOwnerID
}

func (h Handlers) objectStore() (objectstore.Store, error) {
	if h.BlobRouter != nil {
		st, err := h.BlobRouter.For(h.ownerID())
		if err != nil {
			return nil, err
		}
		if st != nil {
			return st, nil
		}
	}
	if h.Objects != nil {
		return h.Objects, nil
	}
	return nil, objectstore.ErrUnavailable
}

func (h Handlers) localTokens() LocalTokenHandler {
	if h.BlobRouter != nil {
		if lt := h.BlobRouter.LocalTokensFor(h.ownerID()); lt != nil {
			return lt
		}
	}
	return h.LocalTokens
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodPost, Path: "/api/v1/storage/blobs/check", Handle: h.Guard.RequireActiveSession(h.checkBlobs)},
		{Method: http.MethodPost, Path: "/api/v1/storage/uploads", Handle: h.Guard.RequireActiveSession(h.createUpload)},
		{Method: http.MethodGet, Path: "/api/v1/storage/uploads/{uploadId}", Handle: h.Guard.RequireActiveSession(h.getUpload)},
		{Method: http.MethodPost, Path: "/api/v1/storage/uploads/{uploadId}/parts", Handle: h.Guard.RequireActiveSession(h.presignPart)},
		{Method: http.MethodPost, Path: "/api/v1/storage/uploads/{uploadId}/parts/{partNumber}/ack", Handle: h.Guard.RequireActiveSession(h.ackPart)},
		{Method: http.MethodPost, Path: "/api/v1/storage/uploads/{uploadId}/complete", Handle: h.Guard.RequireActiveSession(h.completeUpload)},
		{Method: http.MethodDelete, Path: "/api/v1/storage/uploads/{uploadId}", Handle: h.Guard.RequireActiveSession(h.abortUpload)},
		{Method: http.MethodPut, Path: "/api/v1/storage/direct/{token}", Streaming: true, Handle: http.HandlerFunc(h.directPut)},
		{Method: http.MethodGet, Path: "/api/v1/storage/objects/{token}", Streaming: true, Handle: http.HandlerFunc(h.localObjectGet)},
		{Method: http.MethodGet, Path: "/api/v1/storage/preview/{token}", Streaming: true, Handle: http.HandlerFunc(h.streamPreview)},
		{Method: http.MethodGet, Path: "/api/v1/storage/download/{token}", Streaming: true, Handle: http.HandlerFunc(h.streamDownload)},
		{Method: http.MethodGet, Path: "/api/v1/admin/storage/gc-stats", Permission: "admin.storage.read", Handle: h.Guard.RequirePermission("admin.storage.read", h.adminGCStats)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "blobs"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

type checkBlobsRequest struct {
	Hashes []string `json:"hashes"`
}

type blobDTO struct {
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"sizeBytes"`
	MIMEType  string `json:"mimeType"`
	CreatedAt string `json:"createdAt"`
}

type grantDTO struct {
	URL       string            `json:"url"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers,omitempty"`
	ExpiresAt string            `json:"expiresAt"`
}

type createUploadRequest struct {
	ExpectedSHA256 string `json:"expectedSha256,omitempty"`
	SizeBytes      int64  `json:"sizeBytes"`
	MIMEType       string `json:"mimeType,omitempty"`
	Multipart      bool   `json:"multipart,omitempty"`
}

type uploadSessionDTO struct {
	AlreadyExists bool      `json:"alreadyExists"`
	Blob          *blobDTO  `json:"blob,omitempty"`
	UploadID      string    `json:"uploadId,omitempty"`
	Mode          string    `json:"mode,omitempty"`
	UploadGrant   *grantDTO `json:"uploadGrant,omitempty"`
	ExpiresAt     string    `json:"expiresAt,omitempty"`
}

type presignPartRequest struct {
	PartNumber int32 `json:"partNumber"`
}

type completePartItem struct {
	PartNumber int32  `json:"partNumber"`
	ETag       string `json:"etag"`
}

type completeUploadRequest struct {
	Parts []completePartItem `json:"parts,omitempty"`
}

func fmtTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func toBlobDTO(b api.BlobInfo) blobDTO {
	return blobDTO{
		SHA256:    b.SHA256,
		SizeBytes: b.SizeBytes,
		MIMEType:  b.MIMEType,
		CreatedAt: fmtTime(b.CreatedAt),
	}
}

func toGrantDTO(g api.PresignedGrant) grantDTO {
	return grantDTO{
		URL:       g.URL,
		Method:    g.Method,
		Headers:   g.Headers,
		ExpiresAt: fmtTime(g.ExpiresAt),
	}
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string) {
	w.Header().Set("Cache-Control", "no-store")
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func (h Handlers) mapErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, api.ErrInvalidInput), errors.Is(err, api.ErrInvalidHash):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "blobs.invalid_input")
	case errors.Is(err, api.ErrSizeExceeded):
		h.writeErr(w, r, http.StatusRequestEntityTooLarge, "blobs.size_exceeded")
	case errors.Is(err, api.ErrHashMismatch):
		h.writeErr(w, r, http.StatusConflict, "blobs.hash_mismatch")
	case errors.Is(err, api.ErrOwnershipMismatch):
		h.writeErr(w, r, http.StatusForbidden, "blobs.forbidden")
	case errors.Is(err, api.ErrSessionClosed):
		h.writeErr(w, r, http.StatusConflict, "blobs.session_closed")
	case errors.Is(err, api.ErrNotFound):
		h.writeErr(w, r, http.StatusNotFound, "blobs.not_found")
	case errors.Is(err, api.ErrInvalidToken):
		h.writeErr(w, r, http.StatusForbidden, "blobs.invalid_token")
	default:
		h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.unavailable")
	}
}

func (h Handlers) admitSigning(w http.ResponseWriter, r *http.Request, accountID string) (func(), bool) {
	release, allowed, retrySec := admission.BeginWithRetry(r.Context(), h.Admission, admission.Signing, admission.VerifiedUUID(accountID))
	if !allowed {
		w.Header().Set("Cache-Control", "no-store")
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retrySec, "blobs.rate_limited", nil)
		return nil, false
	}
	return release, true
}

func (h Handlers) checkBlobs(w http.ResponseWriter, r *http.Request, p access.Principal) {
	release, ok := h.admitSigning(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req checkBlobsRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	if len(req.Hashes) == 0 || len(req.Hashes) > maxCheckHashes {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "blobs.invalid_input")
		return
	}
	normalized := make([]string, 0, len(req.Hashes))
	for _, raw := range req.Hashes {
		norm, valid := blobs.NormalizeSHA256(raw)
		if !valid {
			h.writeErr(w, r, http.StatusUnprocessableEntity, "blobs.invalid_input")
			return
		}
		normalized = append(normalized, norm)
	}
	found, err := h.Store.StatBlobs(r.Context(), normalized)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	existing := make(map[string]blobDTO, len(found))
	missing := make([]string, 0)
	for _, hash := range normalized {
		if info, ok := found[hash]; ok {
			existing[hash] = toBlobDTO(info)
		} else {
			missing = append(missing, hash)
		}
	}
	h.Responder.OK(w, r, map[string]any{
		"existing": existing,
		"missing":  missing,
	})
}

func (h Handlers) createUpload(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admitSigning(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	var req createUploadRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	out, err := h.Store.CreateUploadSession(r.Context(), api.CreateUploadInput{
		AccountID:      p.AccountID,
		ExpectedSHA256: req.ExpectedSHA256,
		SizeBytes:      req.SizeBytes,
		MIMEType:       req.MIMEType,
		Multipart:      req.Multipart,
		Now:            clock.Now(h.Clock).UnixMilli(),
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	dto := uploadSessionDTO{
		AlreadyExists: out.AlreadyExists,
		UploadID:      out.UploadID,
		Mode:          out.Mode,
		ExpiresAt:     fmtTime(out.ExpiresAt),
	}
	if out.Blob != nil {
		b := toBlobDTO(*out.Blob)
		dto.Blob = &b
	}
	if out.UploadGrant != nil {
		g := toGrantDTO(*out.UploadGrant)
		dto.UploadGrant = &g
	}
	h.Responder.Created(w, r, dto)
}

type ackPartRequest struct {
	ETag string `json:"etag"`
}

func (h Handlers) getUpload(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	uploadID := strings.TrimSpace(r.PathValue("uploadId"))
	st, err := h.Store.GetUploadSession(r.Context(), p.AccountID, uploadID, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	parts := make([]completePartItem, 0, len(st.UploadedParts))
	for _, pt := range st.UploadedParts {
		parts = append(parts, completePartItem{PartNumber: pt.PartNumber, ETag: pt.ETag})
	}
	h.Responder.OK(w, r, map[string]any{
		"uploadId":          st.UploadID,
		"expectedSha256":    st.ExpectedSHA256,
		"expectedSizeBytes": st.ExpectedSizeBytes,
		"mimeType":          st.MIMEType,
		"mode":              st.Mode,
		"status":            st.Status,
		"uploadedParts":     parts,
		"createdAt":         fmtTime(st.CreatedAt),
		"expiresAt":         fmtTime(st.ExpiresAt),
	})
}

func (h Handlers) ackPart(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	uploadID := strings.TrimSpace(r.PathValue("uploadId"))
	partNum, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("partNumber")), 10, 32)
	if err != nil || partNum < 1 || partNum > 10000 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "blobs.invalid_input")
		return
	}
	var req ackPartRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	if err := h.Store.AckUploadPart(r.Context(), p.AccountID, uploadID, int32(partNum), req.ETag, clock.Now(h.Clock).UnixMilli()); err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.NoContent(w, r)
}

func (h Handlers) presignPart(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admitSigning(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	uploadID := strings.TrimSpace(r.PathValue("uploadId"))
	var req presignPartRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	grant, err := h.Store.PresignUploadPart(r.Context(), p.AccountID, uploadID, req.PartNumber, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toGrantDTO(grant))
}

func (h Handlers) completeUpload(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admitSigning(w, r, p.AccountID)
	if !ok {
		return
	}
	defer release()
	uploadID := strings.TrimSpace(r.PathValue("uploadId"))
	var req completeUploadRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !h.Responder.Decode(w, r, &req) {
			return
		}
	}
	parts := make([]api.CompletedPart, 0, len(req.Parts))
	for _, it := range req.Parts {
		parts = append(parts, api.CompletedPart{PartNumber: it.PartNumber, ETag: it.ETag})
	}
	info, err := h.Store.CompleteUploadSession(r.Context(), p.AccountID, uploadID, parts, clock.Now(h.Clock).UnixMilli())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toBlobDTO(info))
}

func (h Handlers) abortUpload(w http.ResponseWriter, r *http.Request, p access.Principal) {
	uploadID := strings.TrimSpace(r.PathValue("uploadId"))
	if err := h.Store.AbortUploadSession(r.Context(), p.AccountID, uploadID, clock.Now(h.Clock).UnixMilli()); err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.NoContent(w, r)
}

func (h Handlers) directPut(w http.ResponseWriter, r *http.Request) {
	localTokens := h.localTokens()
	if localTokens == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.unavailable")
		return
	}
	token := strings.TrimSpace(r.PathValue("token"))
	etag, written, err := localTokens.VerifyAndWriteUpload(r.Context(), token, r.Body, r.ContentLength)
	if err != nil {
		h.writeErr(w, r, http.StatusForbidden, "blobs.invalid_token")
		return
	}
	w.Header().Set("ETag", etag)
	h.Responder.OK(w, r, map[string]any{
		"etag":         etag,
		"writtenBytes": written,
	})
}

func (h Handlers) localObjectGet(w http.ResponseWriter, r *http.Request) {
	localTokens := h.localTokens()
	objects, err := h.objectStore()
	if localTokens == nil || err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.unavailable")
		return
	}
	token := strings.TrimSpace(r.PathValue("token"))
	key, contentType, disposition, err := localTokens.VerifyDownload(token)
	if err != nil {
		h.writeErr(w, r, http.StatusForbidden, "blobs.invalid_token")
		return
	}
	h.serveObjectStreamWith(w, r, objects, key, contentType, disposition, "", "private, no-store")
}

func (h Handlers) streamPreview(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.PathValue("token"), blobs.ShareTokenPrefix) {
		h.shareStream(w, r, api.StreamActionPreview)
		return
	}
	token := strings.TrimSpace(r.PathValue("token"))
	claims, err := h.Grants.VerifyStreamToken(token, api.StreamActionPreview, clock.Now(h.Clock))
	if err != nil {
		h.writeErr(w, r, http.StatusForbidden, "blobs.invalid_token")
		return
	}
	h.servePreview(w, r, claims, false, false)
}

func (h Handlers) servePreview(w http.ResponseWriter, r *http.Request, claims api.StreamClaims, shared, requireConversion bool) {
	disp := formatDisposition("inline", claims.Filename)
	w.Header().Set("X-Kanri-Preview-Mode", "inline-only")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	nativePDF := strings.EqualFold(strings.TrimSpace(claims.MIMEType), "application/pdf") || strings.HasSuffix(strings.ToLower(claims.Filename), ".pdf")
	scopedPDF := shared && nativePDF && strings.TrimSpace(claims.WatermarkText) != ""
	needsRenderedPDF := requireConversion || scopedPDF
	originalAllowed := !needsRenderedPDF
	if h.PreviewConverter != nil && (scopedPDF || h.PreviewConverter.Supports(claims.MIMEType, claims.Filename)) {
		out, rErr := h.PreviewConverter.Render(r.Context(), docpreview.RenderInput{
			SHA256:                 claims.SHA256,
			Filename:               claims.Filename,
			MIMEType:               claims.MIMEType,
			WatermarkText:          claims.WatermarkText,
			EnforceWatermarkPolicy: shared,
		})
		if scopedPDF && !requireConversion && rErr == nil && out.UseOriginalPDF && out.Body == nil {
			originalAllowed = true
		}
		if out.Body != nil {
			defer func() {
				// Release the converter output after streaming or rejecting it.
				_ = out.Body.Close()
			}()
		}
		validFormat := !needsRenderedPDF || out.MIMEType == "application/pdf"
		validWatermark := !scopedPDF || out.Watermarked
		if rErr == nil && out.Body != nil && validFormat && validWatermark {
			ct := out.MIMEType
			if ct == "" {
				ct = "application/pdf"
			}
			w.Header().Set("Content-Type", ct)
			w.Header().Set("Content-Disposition", disp)
			w.Header().Set("Cache-Control", "private, no-store")
			if out.Watermarked {
				w.Header().Set("X-Kanri-Watermarked", "true")
			}
			if out.SizeBytes >= 0 {
				w.Header().Set("Content-Length", strconv.FormatInt(out.SizeBytes, 10))
			}
			w.WriteHeader(http.StatusOK)
			// Ignore stream copy failure after preview response headers have been sent.
			_, _ = io.Copy(w, out.Body)
			return
		}
	}
	if shared {
		if !originalAllowed {
			h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.unavailable")
			return
		}
		claims.MIMEType = inlineMediaType(claims.MIMEType)
	}
	h.serveObjectStream(w, r, blobs.ObjectKeyForHash(claims.SHA256), claims.MIMEType, disp, "", "private, no-store")
}

func (h Handlers) streamDownload(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.PathValue("token"), blobs.ShareTokenPrefix) {
		h.shareStream(w, r, api.StreamActionDownload)
		return
	}
	token := strings.TrimSpace(r.PathValue("token"))
	claims, allowedCIDRs, err := h.Grants.VerifyStreamTokenWithCIDRs(token, api.StreamActionDownload, clock.Now(h.Clock))
	if err != nil {
		h.writeErr(w, r, http.StatusForbidden, "blobs.invalid_token")
		return
	}
	if h.DLP != nil {
		res := h.DLP.CheckDownloadIP(r.Context(), h.clientIP(r), allowedCIDRs)
		if !res.Allowed {
			h.writeErr(w, r, http.StatusForbidden, "blobs.download_ip_denied")
			return
		}
	}
	disp := formatDisposition("attachment", claims.Filename)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	h.serveObjectStream(w, r, blobs.ObjectKeyForHash(claims.SHA256), claims.MIMEType, disp, `"`+claims.SHA256+`"`, "private, max-age=60")
}

func (h Handlers) serveObjectStream(w http.ResponseWriter, r *http.Request, key, contentType, disposition, etag, cacheControl string) {
	objects, err := h.objectStore()
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.unavailable")
		return
	}
	h.serveObjectStreamWith(w, r, objects, key, contentType, disposition, etag, cacheControl)
}

func (h Handlers) serveObjectStreamWith(w http.ResponseWriter, r *http.Request, objects objectstore.Store, key, contentType, disposition, etag, cacheControl string) {
	if objects == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.unavailable")
		return
	}
	var startPtr, endPtr *int64
	if rng := strings.TrimSpace(r.Header.Get("Range")); strings.HasPrefix(rng, "bytes=") {
		spec := strings.TrimPrefix(rng, "bytes=")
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
	out, err := objects.GetObject(r.Context(), objectstore.GetInput{
		Key:   key,
		Start: startPtr,
		End:   endPtr,
	})
	if err != nil {
		if errors.Is(err, objectstore.ErrNotFound) {
			h.writeErr(w, r, http.StatusNotFound, "blobs.not_found")
			return
		}
		h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.unavailable")
		return
	}
	defer out.Body.Close()
	if contentType == "" {
		contentType = out.Info.ContentType
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Accept-Ranges", "bytes")
	if disposition != "" {
		w.Header().Set("Content-Disposition", disposition)
	}
	if etag != "" {
		w.Header().Set("ETag", etag)
	}
	if cacheControl != "" {
		w.Header().Set("Cache-Control", cacheControl)
	}
	if out.ContentLength >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(out.ContentLength, 10))
	}
	if out.ContentRange != "" {
		w.Header().Set("Content-Range", out.ContentRange)
		w.WriteHeader(http.StatusPartialContent)
	} else {
		w.WriteHeader(http.StatusOK)
	}
	_, _ = io.Copy(w, out.Body)
}

func formatDisposition(mode, filename string) string {
	clean := strings.TrimSpace(strings.NewReplacer("\r", "", "\n", "", `"`, "").Replace(filename))
	if clean == "" {
		return mode
	}
	return mode + "; filename*=UTF-8''" + url.PathEscape(clean)
}

func (h Handlers) adminGCStats(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	stats, err := h.Store.GCStats(r.Context())
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.unavailable")
		return
	}
	var oldestPending *string
	if stats.OldestPendingAt != nil && *stats.OldestPendingAt > 0 {
		s := time.UnixMilli(*stats.OldestPendingAt).UTC().Format(time.RFC3339)
		oldestPending = &s
	}
	h.Responder.OK(w, r, map[string]any{
		"readyBlobCount":       stats.ReadyBlobCount,
		"readyBytes":           stats.ReadyBytes,
		"pendingGcCount":       stats.PendingGCCount,
		"pendingGcBytes":       stats.PendingGCBytes,
		"oldestPendingAt":      oldestPending,
		"gcGraceHours":         stats.GCGraceHours,
		"gcSweepIntervalHours": stats.GCSweepIntervalHours,
	})
}
