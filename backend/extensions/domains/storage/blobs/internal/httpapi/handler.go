package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path"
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
	Logger           *slog.Logger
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
		{Method: http.MethodPost, Path: "/api/v1/storage/uploads/{uploadId}/complete", Streaming: true, Handle: h.Guard.RequireActiveSession(h.completeUpload)},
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
	URL           string            `json:"url"`
	Method        string            `json:"method"`
	Headers       map[string]string `json:"headers,omitempty"`
	ExpiresAt     string            `json:"expiresAt"`
	FallbackGrant *grantDTO         `json:"fallbackGrant,omitempty"`
}

type createUploadRequest struct {
	ExpectedSHA256 string `json:"expectedSha256,omitempty"`
	SizeBytes      int64  `json:"sizeBytes"`
	MIMEType       string `json:"mimeType,omitempty"`
	Filename       string `json:"filename,omitempty"`
	Multipart      bool   `json:"multipart,omitempty"`
}

type uploadSessionDTO struct {
	AlreadyExists bool      `json:"alreadyExists"`
	Blob          *blobDTO  `json:"blob,omitempty"`
	UploadID      string    `json:"uploadId,omitempty"`
	Mode          string    `json:"mode,omitempty"`
	UploadGrant   *grantDTO `json:"uploadGrant,omitempty"`
	FallbackGrant *grantDTO `json:"fallbackGrant,omitempty"`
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

func (h Handlers) effectiveStreamTimeout(ctx context.Context) time.Duration {
	if tp, ok := h.Store.(api.UploadTimeoutProvider); ok && tp != nil {
		if d := tp.EffectiveUploadTimeout(ctx); d >= 30*time.Second {
			return d
		}
	}
	return 10 * time.Minute
}

func (h Handlers) extendStreamDeadlines(w http.ResponseWriter, r *http.Request) {
	deadline := time.Now().Add(h.effectiveStreamTimeout(r.Context()))
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(deadline)
	_ = rc.SetWriteDeadline(deadline)
}

func (h Handlers) logFailure(r *http.Request, op string, err error, extra ...any) {
	if h.Logger == nil || err == nil {
		return
	}
	attrs := make([]any, 0, len(extra)+10)
	attrs = append(attrs, "op", op, "method", r.Method, "path", r.URL.Path, "err", err)
	var se *objectstore.StorageError
	if errors.As(err, &se) {
		attrs = append(attrs,
			"storageDriver", se.Driver,
			"storageOp", se.Operation,
			"upstreamStatus", se.HTTPStatus,
			"upstreamCode", se.UpstreamCode,
			"upstreamMessage", se.UpstreamMessage,
		)
	}
	attrs = append(attrs, extra...)
	h.Logger.WarnContext(r.Context(), "blob storage operation failed", attrs...)
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string) {
	h.writeErrWithParams(w, r, status, code, nil)
}

func (h Handlers) writeErrWithParams(w http.ResponseWriter, r *http.Request, status int, code string, params map[string]any) {
	w.Header().Set("Cache-Control", "no-store")
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, params)
}

func storageErrorParams(err error) map[string]any {
	var se *objectstore.StorageError
	if !errors.As(err, &se) {
		return nil
	}
	params := map[string]any{}
	if se.UpstreamCode != "" {
		params["upstreamCode"] = se.UpstreamCode
	}
	if se.UpstreamMessage != "" {
		msg := se.UpstreamMessage
		if len(msg) > 240 {
			msg = msg[:240]
		}
		params["detail"] = msg
	}
	if len(params) == 0 {
		return nil
	}
	return params
}

func (h Handlers) mapErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, api.ErrInvalidInput), errors.Is(err, api.ErrInvalidHash):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "blobs.invalid_input")
	case errors.Is(err, api.ErrSizeExceeded):
		h.writeErr(w, r, http.StatusRequestEntityTooLarge, "blobs.size_exceeded")
	case errors.Is(err, objectstore.ErrEntityTooLarge):
		h.logFailure(r, "storage.policy", err)
		h.writeErrWithParams(w, r, http.StatusRequestEntityTooLarge, "blobs.storage_policy_size_limit", storageErrorParams(err))
	case errors.Is(err, objectstore.ErrEntityTooSmall):
		h.logFailure(r, "storage.policy", err)
		h.writeErrWithParams(w, r, http.StatusUnprocessableEntity, "blobs.storage_policy_min_size", storageErrorParams(err))
	case errors.Is(err, objectstore.ErrAccessDenied):
		h.logFailure(r, "storage.access", err)
		h.writeErrWithParams(w, r, http.StatusForbidden, "blobs.storage_access_denied", storageErrorParams(err))
	case errors.Is(err, objectstore.ErrStorageFull):
		h.logFailure(r, "storage.capacity", err)
		h.writeErrWithParams(w, r, http.StatusInsufficientStorage, "blobs.storage_full", storageErrorParams(err))
	case errors.Is(err, objectstore.ErrMultipartInvalid):
		h.logFailure(r, "storage.multipart", err)
		h.writeErrWithParams(w, r, http.StatusConflict, "blobs.multipart_invalid", storageErrorParams(err))
	case errors.Is(err, objectstore.ErrTimeout), errors.Is(err, context.DeadlineExceeded):
		h.logFailure(r, "storage.timeout", err)
		h.writeErrWithParams(w, r, http.StatusGatewayTimeout, "blobs.storage_timeout", storageErrorParams(err))
	case errors.Is(err, objectstore.ErrThrottled):
		h.logFailure(r, "storage.throttled", err)
		h.writeErrWithParams(w, r, http.StatusTooManyRequests, "blobs.storage_throttled", storageErrorParams(err))
	case errors.Is(err, docpreview.ErrFontUnavailable):
		h.logFailure(r, "preview.font", err)
		h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.watermark_font_unavailable")
	case errors.Is(err, api.ErrHashMismatch):
		h.writeErr(w, r, http.StatusConflict, "blobs.hash_mismatch")
	case errors.Is(err, api.ErrOwnershipMismatch):
		h.writeErr(w, r, http.StatusForbidden, "blobs.forbidden")
	case errors.Is(err, api.ErrSessionClosed):
		h.writeErr(w, r, http.StatusConflict, "blobs.session_closed")
	case errors.Is(err, api.ErrNotFound), errors.Is(err, objectstore.ErrNotFound):
		h.writeErr(w, r, http.StatusNotFound, "blobs.not_found")
	case errors.Is(err, api.ErrInvalidToken):
		h.writeErr(w, r, http.StatusForbidden, "blobs.invalid_token")
	case errors.Is(err, api.ErrIngestionBlocked):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "blobs.ingestion_blocked")
	case errors.Is(err, api.ErrQuarantined):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "blobs.quarantined")
	default:
		h.logFailure(r, "storage.unavailable", err)
		h.writeErrWithParams(w, r, http.StatusServiceUnavailable, "blobs.unavailable", storageErrorParams(err))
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

func isExternalGrantURL(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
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
	nowMs := clock.Now(h.Clock).UnixMilli()
	uploadIn := api.CreateUploadInput{
		AccountID:      p.AccountID,
		ExpectedSHA256: req.ExpectedSHA256,
		SizeBytes:      req.SizeBytes,
		MIMEType:       req.MIMEType,
		Multipart:      req.Multipart,
		Now:            nowMs,
	}
	var (
		out api.UploadSessionOut
		err error
	)
	if fnStore, ok := h.Store.(interface {
		CreateUploadSessionWithFilename(context.Context, api.CreateUploadInput, string) (api.UploadSessionOut, error)
	}); ok {
		out, err = fnStore.CreateUploadSessionWithFilename(r.Context(), uploadIn, req.Filename)
	} else {
		out, err = h.Store.CreateUploadSession(r.Context(), uploadIn)
	}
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
		if isExternalGrantURL(out.UploadGrant.URL) {
			if relayStore, ok := h.Store.(api.RelayUploadStore); ok && h.effectiveUploadTransportModeForSession(r.Context(), relayStore, out.UploadID) == blobs.UploadTransportAuto {
				if fg, fgErr := relayStore.IssueRelayUploadGrant(r.Context(), p.AccountID, out.UploadID, 0, nowMs); fgErr == nil {
					fgDTO := toGrantDTO(fg)
					dto.FallbackGrant = &fgDTO
				}
			}
		}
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
	nowMs := clock.Now(h.Clock).UnixMilli()
	grant, err := h.Store.PresignUploadPart(r.Context(), p.AccountID, uploadID, req.PartNumber, nowMs)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	dto := toGrantDTO(grant)
	if isExternalGrantURL(grant.URL) {
		if relayStore, ok := h.Store.(api.RelayUploadStore); ok && h.effectiveUploadTransportModeForSession(r.Context(), relayStore, uploadID) == blobs.UploadTransportAuto {
			if fg, fgErr := relayStore.IssueRelayUploadGrant(r.Context(), p.AccountID, uploadID, req.PartNumber, nowMs); fgErr == nil {
				fgDTO := toGrantDTO(fg)
				dto.FallbackGrant = &fgDTO
			}
		}
	}
	h.Responder.OK(w, r, dto)
}

func (h Handlers) completeUpload(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.extendStreamDeadlines(w, r)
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

type boundedBodyReader struct {
	r   io.Reader
	max int64
	n   int64
}

func (b *boundedBodyReader) Read(p []byte) (int, error) {
	if b.max > 0 && b.n >= b.max {
		var probe [1]byte
		nr, err := b.r.Read(probe[:])
		if nr > 0 {
			return 0, api.ErrSizeExceeded
		}
		if err != nil {
			return 0, err
		}
		return 0, io.EOF
	}
	if b.max > 0 {
		remaining := b.max - b.n
		if int64(len(p)) > remaining {
			p = p[:remaining]
		}
	}
	nr, err := b.r.Read(p)
	b.n += int64(nr)
	return nr, err
}

func (h Handlers) objectStoreForRelay(storeID string) (objectstore.Store, error) {
	storeID = strings.TrimSpace(storeID)
	if storeID != "" && h.BlobRouter != nil {
		if pinned, ok := h.BlobRouter.StoreByID(storeID); ok && pinned != nil {
			return pinned, nil
		}
	}
	return h.objectStore()
}

func (h Handlers) effectiveUploadTransportModeForSession(ctx context.Context, relayStore api.RelayUploadStore, uploadID string) string {
	if pinned, ok := h.Store.(interface {
		EffectiveUploadTransportModeForSession(context.Context, string) string
	}); ok && pinned != nil {
		return pinned.EffectiveUploadTransportModeForSession(ctx, uploadID)
	}
	return relayStore.EffectiveUploadTransportMode(ctx)
}

const maxEarlyErrorDrainBytes = 256 << 10

// drainBoundedBody consumes up to 256 KiB of an unread request body before returning a 4xx/413
// response so Go's HTTP/1.1 server does not reset the TCP connection while the browser or
// reverse proxy is still flushing a small body (which otherwise surfaces as a raw fetch failure).
func drainBoundedBody(r *http.Request) {
	if r == nil || r.Body == nil {
		return
	}
	_, _ = io.CopyN(io.Discard, r.Body, maxEarlyErrorDrainBytes) // Best-effort drain before early error write.
}

func (h Handlers) directPut(w http.ResponseWriter, r *http.Request) {
	h.extendStreamDeadlines(w, r)

	token := strings.TrimSpace(r.PathValue("token"))
	if strings.HasPrefix(token, blobs.RelayTokenPrefix) {
		h.relayDirectPut(w, r, token)
		return
	}
	localTokens := h.localTokens()
	if localTokens == nil {
		drainBoundedBody(r)
		h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.unavailable")
		return
	}
	etag, written, err := localTokens.VerifyAndWriteUpload(r.Context(), token, r.Body, r.ContentLength)
	if err != nil {
		drainBoundedBody(r)
		var se *objectstore.StorageError
		if errors.As(err, &se) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, api.ErrSizeExceeded) {
			h.mapErr(w, r, err)
			return
		}
		h.logFailure(r, "directPut.local", err, "contentLength", r.ContentLength)
		h.writeErr(w, r, http.StatusForbidden, "blobs.invalid_token")
		return
	}
	w.Header().Set("ETag", etag)
	h.Responder.OK(w, r, map[string]any{
		"etag":         etag,
		"writtenBytes": written,
	})
}

func (h Handlers) relayDirectPut(w http.ResponseWriter, r *http.Request, token string) {
	relayStore, ok := h.Store.(api.RelayUploadStore)
	if !ok || relayStore == nil {
		drainBoundedBody(r)
		h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.unavailable")
		return
	}
	claims, err := relayStore.VerifyRelayUploadToken(token, clock.Now(h.Clock))
	if err != nil {
		drainBoundedBody(r)
		h.writeErr(w, r, http.StatusForbidden, "blobs.invalid_token")
		return
	}
	if claims.MaxBytes > 0 && r.ContentLength > claims.MaxBytes {
		drainBoundedBody(r)
		h.writeErr(w, r, http.StatusRequestEntityTooLarge, "blobs.size_exceeded")
		return
	}
	objects, err := h.objectStoreForRelay(claims.StoreID)
	if err != nil || objects == nil {
		drainBoundedBody(r)
		h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.unavailable")
		return
	}
	bounded := &boundedBodyReader{r: r.Body, max: claims.MaxBytes}
	switch claims.Action {
	case api.RelayActionPut:
		ct := strings.TrimSpace(claims.ContentType)
		if ct == "" {
			ct = strings.TrimSpace(r.Header.Get("Content-Type"))
		}
		if ct == "" {
			ct = "application/octet-stream"
		}
		hasher := sha256.New()
		tee := io.TeeReader(bounded, hasher)
		info, putErr := objects.PutObject(r.Context(), objectstore.PutInput{
			Key:         claims.Key,
			Body:        tee,
			Size:        r.ContentLength,
			ContentType: ct,
		})
		if putErr != nil {
			drainBoundedBody(r)
			h.mapErr(w, r, putErr)
			return
		}
		if recorder, ok := h.Store.(interface {
			RecordRelayVerifiedDigest(context.Context, string, string, int64) error
		}); ok && recorder != nil && claims.UploadID != "" {
			digest := hex.EncodeToString(hasher.Sum(nil))
			_ = recorder.RecordRelayVerifiedDigest(r.Context(), claims.UploadID, digest, bounded.n) // Best-effort inline SHA-256 cache for CompleteUploadSession.
		}
		cleanETag := strings.Trim(strings.TrimSpace(info.ETag), `"`)
		if cleanETag != "" {
			w.Header().Set("ETag", `"`+cleanETag+`"`)
		}
		h.Responder.OK(w, r, map[string]any{
			"etag":         cleanETag,
			"writtenBytes": bounded.n,
		})
	case api.RelayActionPart:
		pu, hasPU := objectstore.AsPartUploader(objects)
		if !hasPU {
			drainBoundedBody(r)
			h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.unavailable")
			return
		}
		etag, upErr := pu.UploadPart(r.Context(), claims.Key, claims.ProviderUploadID, claims.PartNumber, bounded, r.ContentLength)
		if upErr != nil {
			drainBoundedBody(r)
			h.mapErr(w, r, upErr)
			return
		}
		cleanETag := strings.Trim(strings.TrimSpace(etag), `"`)
		if cleanETag != "" {
			w.Header().Set("ETag", `"`+cleanETag+`"`)
		}
		h.Responder.OK(w, r, map[string]any{
			"etag":         cleanETag,
			"writtenBytes": bounded.n,
		})
	default:
		drainBoundedBody(r)
		h.writeErr(w, r, http.StatusForbidden, "blobs.invalid_token")
	}
}

func (h Handlers) localObjectGet(w http.ResponseWriter, r *http.Request) {
	h.extendStreamDeadlines(w, r)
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
	h.extendStreamDeadlines(w, r)
	if strings.HasPrefix(r.PathValue("token"), blobs.ShareTokenPrefix) {
		h.shareStream(w, r, api.StreamActionPreview)
		return
	}
	token := strings.TrimSpace(r.PathValue("token"))
	var (
		claims        api.StreamClaims
		storeID       string
		rawSource     bool
		allowClientWM bool
		err           error
	)
	if rg, ok := h.Grants.(api.RawPreviewGrants); ok {
		var meta api.StreamTokenMeta
		claims, meta, err = rg.VerifyStreamTokenMeta(token, api.StreamActionPreview, clock.Now(h.Clock))
		storeID = meta.StoreID
		rawSource = meta.RawSource
		allowClientWM = meta.AllowClientWatermark
	} else if hg, ok := h.Grants.(api.HintedGrants); ok {
		claims, _, storeID, err = hg.VerifyStreamTokenHinted(token, api.StreamActionPreview, clock.Now(h.Clock))
	} else {
		claims, err = h.Grants.VerifyStreamToken(token, api.StreamActionPreview, clock.Now(h.Clock))
	}
	if err != nil {
		h.writeErr(w, r, http.StatusForbidden, "blobs.invalid_token")
		return
	}
	h.servePreviewWithOptions(w, r, claims, storeID, false, false, rawSource, allowClientWM)
}

func isWatermarkableImage(mimeType, filename string) bool {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if idx := strings.IndexByte(mt, ';'); idx >= 0 {
		mt = strings.TrimSpace(mt[:idx])
	}
	switch mt {
	case "image/png", "image/jpeg", "image/jpg", "image/webp", "image/gif", "image/bmp", "image/x-ms-bmp", "image/tiff":
		return true
	}
	switch strings.ToLower(path.Ext(strings.TrimSpace(filename))) {
	case ".png", ".jpg", ".jpeg", ".jfif", ".webp", ".gif", ".bmp", ".tif", ".tiff":
		return true
	}
	return false
}

func isTranscodeRequiredImage(mimeType, filename string) bool {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if idx := strings.IndexByte(mt, ';'); idx >= 0 {
		mt = strings.TrimSpace(mt[:idx])
	}
	if mt == "image/tiff" {
		return true
	}
	ext := strings.ToLower(path.Ext(strings.TrimSpace(filename)))
	return ext == ".tif" || ext == ".tiff"
}

func isGenericMIME(mimeType string) bool {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if idx := strings.IndexByte(mt, ';'); idx >= 0 {
		mt = strings.TrimSpace(mt[:idx])
	}
	return mt == "" || mt == "application/octet-stream"
}

func inferPreviewMIMEType(filename string) string {
	switch strings.ToLower(path.Ext(strings.TrimSpace(filename))) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg", ".jfif":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	case ".bmp":
		return "image/bmp"
	case ".ico":
		return "image/x-icon"
	case ".avif":
		return "image/avif"
	case ".tif", ".tiff":
		return "image/tiff"
	case ".pdf":
		return "application/pdf"
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".ogg", ".oga":
		return "audio/ogg"
	case ".opus":
		return "audio/opus"
	case ".flac":
		return "audio/flac"
	case ".m4a":
		return "audio/mp4"
	case ".aac":
		return "audio/aac"
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".ogv":
		return "video/ogg"
	case ".mov":
		return "video/quicktime"
	case ".mkv":
		return "video/x-matroska"
	case ".zip":
		return "application/zip"
	case ".epub":
		return "application/epub+zip"
	case ".eml":
		return "message/rfc822"
	case ".msg":
		return "application/vnd.ms-outlook"
	case ".md", ".markdown", ".mdx":
		return "text/markdown; charset=utf-8"
	case ".txt", ".log", ".ini", ".cfg", ".conf", ".env", ".toml", ".yaml", ".yml":
		return "text/plain; charset=utf-8"
	case ".json", ".jsonl", ".ndjson":
		return "application/json; charset=utf-8"
	case ".csv":
		return "text/csv; charset=utf-8"
	case ".tsv":
		return "text/tab-separated-values; charset=utf-8"
	case ".xml":
		return "application/xml; charset=utf-8"
	default:
		return ""
	}
}

func (h Handlers) servePreview(w http.ResponseWriter, r *http.Request, claims api.StreamClaims, storeID string, shared, requireConversion bool) {
	h.servePreviewWithOptions(w, r, claims, storeID, shared, requireConversion, false, false)
}

func (h Handlers) previewCacheControl(ctx context.Context) string {
	maxAge := 300
	if h.PreviewConverter != nil {
		if prov, ok := h.PreviewConverter.(interface{ CacheMaxAgeSeconds(context.Context) int }); ok {
			maxAge = prov.CacheMaxAgeSeconds(ctx)
		}
	}
	if maxAge <= 0 {
		return "private, no-store"
	}
	return "private, max-age=" + strconv.Itoa(maxAge) + ", must-revalidate"
}

func (h Handlers) watermarkedCacheControl(ctx context.Context) (cacheControl string, cacheable bool) {
	maxAge := 120
	if h.PreviewConverter != nil {
		if prov, ok := h.PreviewConverter.(interface{ WatermarkedCacheMaxAgeSeconds(context.Context) int }); ok {
			maxAge = prov.WatermarkedCacheMaxAgeSeconds(ctx)
		}
	}
	if maxAge <= 0 {
		return "private, no-store", false
	}
	return "private, max-age=" + strconv.Itoa(maxAge) + ", must-revalidate", true
}

func watermarkedETag(sha, wmText, mimeType string, requireConv bool) string {
	sum := sha256.New()
	_, _ = sum.Write([]byte("wm1\x00"))
	_, _ = sum.Write([]byte(sha))
	_, _ = sum.Write([]byte("\x00"))
	_, _ = sum.Write([]byte(wmText))
	_, _ = sum.Write([]byte("\x00"))
	_, _ = sum.Write([]byte(mimeType))
	if requireConv {
		_, _ = sum.Write([]byte("\x00conv"))
	}
	return `"wm-` + hex.EncodeToString(sum.Sum(nil)[:16]) + `"`
}

func (h Handlers) servePreviewWithOptions(w http.ResponseWriter, r *http.Request, claims api.StreamClaims, storeID string, shared, requireConversion, rawSource, allowClientWM bool) {
	if isGenericMIME(claims.MIMEType) {
		if inferred := inferPreviewMIMEType(claims.Filename); inferred != "" {
			claims.MIMEType = inferred
		}
	}
	disp := formatDisposition("inline", claims.Filename)
	w.Header().Set("X-Kanri-Preview-Mode", "inline-only")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	// Raw-source preview grants (only minted when policy & ACL explicitly permit browser-native viewing
	// such as .docx "原格式") bypass server-side PDF conversion and stream raw bytes with Range + ETag.
	if rawSource && !shared && !requireConversion {
		etag := `"` + claims.SHA256 + `"`
		h.serveObjectStreamHinted(w, r, storeID, blobs.ObjectKeyForHash(claims.SHA256), claims.MIMEType, disp, etag, h.previewCacheControl(r.Context()))
		return
	}

	nativePDF := strings.EqualFold(strings.TrimSpace(claims.MIMEType), "application/pdf") || strings.HasSuffix(strings.ToLower(claims.Filename), ".pdf")
	nativeImage := isWatermarkableImage(claims.MIMEType, claims.Filename)
	needsImageTranscode := isTranscodeRequiredImage(claims.MIMEType, claims.Filename)
	hasWatermark := strings.TrimSpace(claims.WatermarkText) != ""
	scopedMedia := (nativePDF || nativeImage) && hasWatermark
	needsRendered := requireConversion || scopedMedia || needsImageTranscode

	wmCacheCtrl := "private, no-store"
	wmCacheable := false
	wmETag := ""
	if scopedMedia && !shared && !allowClientWM {
		wmCacheCtrl, wmCacheable = h.watermarkedCacheControl(r.Context())
		if wmCacheable {
			wmETag = watermarkedETag(claims.SHA256, claims.WatermarkText, claims.MIMEType, requireConversion)
			if r.Header.Get("Range") == "" && ifNoneMatchMatches(r.Header.Get("If-None-Match"), wmETag) {
				w.Header().Set("ETag", wmETag)
				w.Header().Set("Cache-Control", wmCacheCtrl)
				w.Header().Set("X-Kanri-Watermarked", "true")
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
	}

	originalAllowed := !needsRendered
	var renderErr error
	invokeConverter := scopedMedia || needsImageTranscode || requireConversion || (!shared && h.PreviewConverter != nil && h.PreviewConverter.Supports(claims.MIMEType, claims.Filename))
	if h.PreviewConverter != nil && invokeConverter {
		out, rErr := h.PreviewConverter.Render(r.Context(), docpreview.RenderInput{
			SHA256:                 claims.SHA256,
			Filename:               claims.Filename,
			MIMEType:               claims.MIMEType,
			WatermarkText:          claims.WatermarkText,
			EnforceWatermarkPolicy: shared,
			AllowClientWatermark:   allowClientWM && !shared,
		})
		renderErr = rErr
		if scopedMedia && !requireConversion && !needsImageTranscode && rErr == nil && out.UseOriginalPDF && out.Body == nil {
			originalAllowed = true
		}
		// Zero-copy Range pass-through when converter points to a cached immutable CAS PDF blob
		// and server-side watermark burning is not required (or delegated to tiered client shield).
		if rErr == nil && out.BlobSHA256 != "" && out.Body == nil && (!scopedMedia || (allowClientWM && !shared)) {
			ct := out.MIMEType
			if ct == "" {
				ct = "application/pdf"
			}
			cacheCtrl := "private, no-store"
			etag := ""
			if !shared && (!hasWatermark || allowClientWM) {
				etag = `"` + out.BlobSHA256 + `"`
				cacheCtrl = h.previewCacheControl(r.Context())
			}
			h.serveObjectStreamHinted(w, r, "", blobs.ObjectKeyForHash(out.BlobSHA256), ct, disp, etag, cacheCtrl)
			return
		}
		if out.Body != nil {
			defer func() {
				// Release the converter output after streaming or rejecting it.
				_ = out.Body.Close()
			}()
		}
		validFormat := true
		if requireConversion || (nativePDF && hasWatermark) {
			validFormat = out.MIMEType == "application/pdf"
		} else if (nativeImage && hasWatermark) || needsImageTranscode {
			validFormat = strings.HasPrefix(strings.ToLower(out.MIMEType), "image/")
		}
		validWatermark := !scopedMedia || out.Watermarked
		if rErr == nil && out.Body != nil && validFormat && validWatermark {
			ct := out.MIMEType
			if ct == "" {
				ct = "application/pdf"
			}
			w.Header().Set("Content-Type", ct)
			w.Header().Set("Content-Disposition", disp)
			if out.Watermarked && wmCacheable && wmETag != "" {
				w.Header().Set("Cache-Control", wmCacheCtrl)
				w.Header().Set("ETag", wmETag)
			} else {
				w.Header().Set("Cache-Control", "private, no-store")
			}
			if out.Watermarked {
				w.Header().Set("X-Kanri-Watermarked", "true")
			}
			if out.SizeBytes >= 0 {
				w.Header().Set("Content-Length", strconv.FormatInt(out.SizeBytes, 10))
			}
			w.WriteHeader(http.StatusOK)
			if _, copyErr := io.Copy(w, out.Body); copyErr != nil && r.Context().Err() == nil {
				h.logFailure(r, "servePreview.copyRendered", copyErr, "filename", claims.Filename, "mimeType", ct)
			}
			return
		}
	}
	if !originalAllowed {
		if renderErr != nil {
			h.logFailure(r, "servePreview.render", renderErr, "filename", claims.Filename, "mimeType", claims.MIMEType, "hasWatermark", hasWatermark, "shared", shared)
			switch {
			case errors.Is(renderErr, docpreview.ErrFontUnavailable):
				h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.watermark_font_unavailable")
				return
			case errors.Is(renderErr, api.ErrNotFound), errors.Is(renderErr, objectstore.ErrNotFound):
				h.writeErr(w, r, http.StatusNotFound, "blobs.not_found")
				return
			case errors.Is(renderErr, docpreview.ErrFileTooLarge):
				h.writeErr(w, r, http.StatusRequestEntityTooLarge, "blobs.size_exceeded")
				return
			}
		}
		h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.preview_render_failed")
		return
	}
	if shared {
		claims.MIMEType = inlineMediaType(claims.MIMEType)
	}
	if strings.EqualFold(strings.TrimSpace(claims.MIMEType), "image/svg+xml") || strings.EqualFold(path.Ext(claims.Filename), ".svg") {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	}
	etag := ""
	cacheCtrl := "private, no-store"
	if !shared && (!hasWatermark || allowClientWM) {
		etag = `"` + claims.SHA256 + `"`
		cacheCtrl = h.previewCacheControl(r.Context())
	}
	h.serveObjectStreamHinted(w, r, storeID, blobs.ObjectKeyForHash(claims.SHA256), claims.MIMEType, disp, etag, cacheCtrl)
}

func pdfExportFilename(filename string) string {
	base := strings.TrimSpace(filename)
	if base == "" {
		return "document.pdf"
	}
	if strings.HasSuffix(strings.ToLower(base), ".pdf") {
		return base
	}
	if dot := strings.LastIndexByte(base, '.'); dot > 0 {
		return base[:dot] + ".pdf"
	}
	return base + ".pdf"
}

func (h Handlers) serveDownload(w http.ResponseWriter, r *http.Request, claims api.StreamClaims, storeID, etag, cacheControl string) {
	h.serveDownloadWithOptions(w, r, claims, storeID, etag, cacheControl, false)
}

func (h Handlers) serveDownloadWithOptions(w http.ResponseWriter, r *http.Request, claims api.StreamClaims, storeID, etag, cacheControl string, exportPDF bool) {
	if isGenericMIME(claims.MIMEType) {
		if inferred := inferPreviewMIMEType(claims.Filename); inferred != "" {
			claims.MIMEType = inferred
		}
	}
	dispName := claims.Filename
	if exportPDF {
		dispName = pdfExportFilename(claims.Filename)
	}
	disp := formatDisposition("attachment", dispName)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	nativePDF := strings.EqualFold(strings.TrimSpace(claims.MIMEType), "application/pdf") || strings.HasSuffix(strings.ToLower(claims.Filename), ".pdf")
	nativeImage := isWatermarkableImage(claims.MIMEType, claims.Filename)
	hasWatermark := strings.TrimSpace(claims.WatermarkText) != ""
	if exportPDF && !nativePDF {
		if h.PreviewConverter == nil {
			h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.preview_render_failed")
			return
		}
		out, rErr := h.PreviewConverter.Render(r.Context(), docpreview.RenderInput{
			SHA256:                 claims.SHA256,
			Filename:               claims.Filename,
			MIMEType:               claims.MIMEType,
			WatermarkText:          claims.WatermarkText,
			EnforceWatermarkPolicy: false,
			ForDownload:            true,
			ExportPDF:              true,
		})
		if out.Body != nil {
			defer func() {
				// Release converted PDF export stream after copying or rejecting it.
				_ = out.Body.Close()
			}()
		}
		if rErr != nil || out.Body == nil || out.MIMEType != "application/pdf" || (hasWatermark && !out.Watermarked) {
			h.logFailure(r, "serveDownload.exportPDF", rErr, "filename", claims.Filename)
			if errors.Is(rErr, docpreview.ErrFontUnavailable) {
				h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.watermark_font_unavailable")
				return
			}
			h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.preview_render_failed")
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", disp)
		w.Header().Set("Cache-Control", "private, no-store")
		if out.Watermarked {
			w.Header().Set("X-Kanri-Watermarked", "true")
		}
		if out.SizeBytes >= 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(out.SizeBytes, 10))
		}
		w.WriteHeader(http.StatusOK)
		if _, copyErr := io.Copy(w, out.Body); copyErr != nil && r.Context().Err() == nil {
			h.logFailure(r, "serveDownload.copyExportPDF", copyErr, "filename", claims.Filename)
		}
		return
	}
	if (nativePDF || nativeImage) && hasWatermark {
		if h.PreviewConverter == nil {
			h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.preview_render_failed")
			return
		}
		out, rErr := h.PreviewConverter.Render(r.Context(), docpreview.RenderInput{
			SHA256:                 claims.SHA256,
			Filename:               claims.Filename,
			MIMEType:               claims.MIMEType,
			WatermarkText:          claims.WatermarkText,
			EnforceWatermarkPolicy: false,
			ForDownload:            true,
		})
		if out.Body != nil {
			defer func() {
				// Release the watermarked download stream after copying or rejecting it.
				_ = out.Body.Close()
			}()
		}
		if rErr == nil && out.UseOriginalPDF && out.Body == nil {
			h.serveObjectStreamHinted(w, r, storeID, blobs.ObjectKeyForHash(claims.SHA256), claims.MIMEType, disp, etag, cacheControl)
			return
		}
		if rErr != nil || out.Body == nil || !out.Watermarked {
			h.logFailure(r, "serveDownload.watermark", rErr, "filename", claims.Filename)
			if errors.Is(rErr, docpreview.ErrFontUnavailable) {
				h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.watermark_font_unavailable")
				return
			}
			h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.preview_render_failed")
			return
		}
		ct := out.MIMEType
		if ct == "" {
			ct = claims.MIMEType
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", disp)
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Kanri-Watermarked", "true")
		if out.SizeBytes >= 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(out.SizeBytes, 10))
		}
		w.WriteHeader(http.StatusOK)
		// Ignore stream copy failure after download response headers have been sent.
		_, _ = io.Copy(w, out.Body)
		return
	}
	h.serveObjectStreamHinted(w, r, storeID, blobs.ObjectKeyForHash(claims.SHA256), claims.MIMEType, disp, etag, cacheControl)
}

func (h Handlers) streamDownload(w http.ResponseWriter, r *http.Request) {
	h.extendStreamDeadlines(w, r)
	if strings.HasPrefix(r.PathValue("token"), blobs.ShareTokenPrefix) {
		h.shareStream(w, r, api.StreamActionDownload)
		return
	}
	token := strings.TrimSpace(r.PathValue("token"))
	var (
		claims       api.StreamClaims
		allowedCIDRs []string
		storeID      string
		exportPDF    bool
		err          error
	)
	if pg, ok := h.Grants.(api.PDFExportGrants); ok {
		claims, allowedCIDRs, storeID, exportPDF, err = pg.VerifyStreamTokenWithExport(token, api.StreamActionDownload, clock.Now(h.Clock))
	} else if hg, ok := h.Grants.(api.HintedGrants); ok {
		claims, allowedCIDRs, storeID, err = hg.VerifyStreamTokenHinted(token, api.StreamActionDownload, clock.Now(h.Clock))
	} else {
		claims, allowedCIDRs, err = h.Grants.VerifyStreamTokenWithCIDRs(token, api.StreamActionDownload, clock.Now(h.Clock))
	}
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
	h.serveDownloadWithOptions(w, r, claims, storeID, `"`+claims.SHA256+`"`, "private, max-age=60", exportPDF)
}

func ifNoneMatchMatches(header, etag string) bool {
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

type releaseOnCloseReadCloser struct {
	io.ReadCloser
	release func()
}

func (r *releaseOnCloseReadCloser) Close() error {
	err := r.ReadCloser.Close()
	if r.release != nil {
		r.release()
		r.release = nil
	}
	return err
}

func (h Handlers) resolveStoreForStream(ctx context.Context, storeID string) (objectstore.Store, func(), bool) {
	storeID = strings.TrimSpace(storeID)
	if storeID == "" || h.BlobRouter == nil {
		return nil, func() {}, false
	}
	if st, ok := h.BlobRouter.StoreByID(storeID); ok && st != nil {
		return st, func() {}, true
	}
	if opener, ok := h.BlobRouter.(interface {
		OpenStoreTransient(context.Context, string) (objectstore.Store, func(), error)
	}); ok && opener != nil {
		if st, rel, err := opener.OpenStoreTransient(ctx, storeID); err == nil && st != nil {
			if rel == nil {
				rel = func() {}
			}
			return st, rel, true
		}
	}
	return nil, func() {}, false
}

func (h Handlers) serveObjectStreamHinted(w http.ResponseWriter, r *http.Request, storeID, key, contentType, disposition, etag, cacheControl string) {
	if etag != "" && r.Header.Get("Range") == "" && ifNoneMatchMatches(r.Header.Get("If-None-Match"), etag) {
		w.Header().Set("ETag", etag)
		if cacheControl != "" {
			w.Header().Set("Cache-Control", cacheControl)
		}
		w.WriteHeader(http.StatusNotModified)
		return
	}
	storeID = strings.TrimSpace(storeID)
	if storeID != "" && h.BlobRouter != nil {
		if hinted, rel, ok := h.resolveStoreForStream(r.Context(), storeID); ok && hinted != nil {
			// Zero extra DB RTTs: attempt direct cache/store open on the hinted store, falling back to
			// the active owner router only if the object was migrated off that pool.
			startPtr, endPtr := parseByteRange(r.Header.Get("Range"))
			if startPtr == nil && endPtr == nil {
				if cached, hit, cErr := h.tryGetCachedObject(r.Context(), hinted, key); cErr == nil && hit {
					rel()
					h.writeObjectStreamOutput(w, r, objectstore.GetOutput{
						Body:          io.NopCloser(bytes.NewReader(cached.Data)),
						Info:          objectstore.ObjectInfo{Key: key, Size: int64(len(cached.Data)), ContentType: cached.ContentType, ETag: cached.ETag},
						ContentLength: int64(len(cached.Data)),
					}, contentType, disposition, etag, cacheControl)
					return
				}
			}
			out, err := hinted.GetObject(r.Context(), objectstore.GetInput{Key: key, Start: startPtr, End: endPtr})
			if err == nil {
				if out.Body != nil {
					out.Body = &releaseOnCloseReadCloser{ReadCloser: out.Body, release: rel}
				} else {
					rel()
				}
				h.writeObjectStreamOutput(w, r, out, contentType, disposition, etag, cacheControl)
				return
			}
			rel()
			if !errors.Is(err, objectstore.ErrNotFound) {
				// Fall through to primary/failover handle on transient errors too.
			}
		}
	}
	h.serveObjectStream(w, r, key, contentType, disposition, etag, cacheControl)
}

func parseByteRange(rng string) (*int64, *int64) {
	var startPtr, endPtr *int64
	if rng := strings.TrimSpace(rng); strings.HasPrefix(rng, "bytes=") {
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
	return startPtr, endPtr
}

func (h Handlers) serveObjectStream(w http.ResponseWriter, r *http.Request, key, contentType, disposition, etag, cacheControl string) {
	objects, err := h.objectStore()
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.unavailable")
		return
	}
	h.serveObjectStreamWith(w, r, objects, key, contentType, disposition, etag, cacheControl)
}

func (h Handlers) tryGetCachedObject(ctx context.Context, objects objectstore.Store, key string) (blobs.CachedObject, bool, error) {
	cacher, ok := h.Store.(interface {
		GetCachedObject(context.Context, objectstore.Store, string) (blobs.CachedObject, bool, error)
	})
	if !ok || cacher == nil {
		return blobs.CachedObject{}, false, nil
	}
	return cacher.GetCachedObject(ctx, objects, key)
}

func extractCASHashFromObjectKey(key string) (string, bool) {
	if !strings.HasPrefix(key, "blobs/") {
		return "", false
	}
	parts := strings.Split(key, "/")
	if len(parts) != 4 {
		return "", false
	}
	return blobs.NormalizeSHA256(parts[3])
}

func (h Handlers) tryPlacementFallbackStream(w http.ResponseWriter, r *http.Request, key string, startPtr, endPtr *int64, contentType, disposition, etag, cacheControl string) bool {
	if h.BlobRouter == nil {
		return false
	}
	hash, ok := extractCASHashFromObjectKey(key)
	if !ok {
		return false
	}
	resolver, ok := h.Store.(interface {
		ResolvePlacementStoreIDs(context.Context, string) []string
	})
	if !ok || resolver == nil {
		return false
	}
	for _, altID := range resolver.ResolvePlacementStoreIDs(r.Context(), hash) {
		alt, rel, found := h.resolveStoreForStream(r.Context(), altID)
		if !found || alt == nil {
			continue
		}
		out, err := alt.GetObject(r.Context(), objectstore.GetInput{
			Key:   key,
			Start: startPtr,
			End:   endPtr,
		})
		if err == nil {
			if out.Body != nil {
				out.Body = &releaseOnCloseReadCloser{ReadCloser: out.Body, release: rel}
			} else {
				rel()
			}
			h.writeObjectStreamOutput(w, r, out, contentType, disposition, etag, cacheControl)
			return true
		}
		rel()
	}
	return false
}

func (h Handlers) serveObjectStreamWith(w http.ResponseWriter, r *http.Request, objects objectstore.Store, key, contentType, disposition, etag, cacheControl string) {
	if objects == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.unavailable")
		return
	}
	startPtr, endPtr := parseByteRange(r.Header.Get("Range"))
	if startPtr == nil && endPtr == nil {
		if cached, hit, cErr := h.tryGetCachedObject(r.Context(), objects, key); cErr == nil && hit {
			h.writeObjectStreamOutput(w, r, objectstore.GetOutput{
				Body:          io.NopCloser(bytes.NewReader(cached.Data)),
				Info:          objectstore.ObjectInfo{Key: key, Size: int64(len(cached.Data)), ContentType: cached.ContentType, ETag: cached.ETag},
				ContentLength: int64(len(cached.Data)),
			}, contentType, disposition, etag, cacheControl)
			return
		} else if cErr != nil {
			if errors.Is(cErr, objectstore.ErrNotFound) {
				if h.tryPlacementFallbackStream(w, r, key, startPtr, endPtr, contentType, disposition, etag, cacheControl) {
					return
				}
				h.logFailure(r, "serveObjectStream.notFound", cErr, "key", key)
				h.writeErr(w, r, http.StatusNotFound, "blobs.not_found")
				return
			}
			h.mapErr(w, r, cErr)
			return
		}
	}
	out, err := objects.GetObject(r.Context(), objectstore.GetInput{
		Key:   key,
		Start: startPtr,
		End:   endPtr,
	})
	if err != nil {
		if errors.Is(err, objectstore.ErrNotFound) {
			if h.tryPlacementFallbackStream(w, r, key, startPtr, endPtr, contentType, disposition, etag, cacheControl) {
				return
			}
			h.logFailure(r, "serveObjectStream.notFound", err, "key", key)
			h.writeErr(w, r, http.StatusNotFound, "blobs.not_found")
			return
		}
		h.mapErr(w, r, err)
		return
	}
	h.writeObjectStreamOutput(w, r, out, contentType, disposition, etag, cacheControl)
}

func (h Handlers) writeObjectStreamOutput(w http.ResponseWriter, r *http.Request, out objectstore.GetOutput, contentType, disposition, etag, cacheControl string) {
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
	if _, copyErr := io.Copy(w, out.Body); copyErr != nil && r.Context().Err() == nil {
		h.logFailure(r, "writeObjectStream.copy", copyErr, "key", out.Info.Key, "contentType", contentType)
	}
}

func asciiFallbackFilename(name string) string {
	var b strings.Builder
	b.Grow(len(name))
	for _, r := range name {
		if r >= 0x20 && r <= 0x7e && r != '"' && r != '\\' && r != ';' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return "download"
	}
	return out
}

func formatDisposition(mode, filename string) string {
	clean := strings.TrimSpace(strings.NewReplacer("\r", "", "\n", "", `"`, "").Replace(filename))
	if clean == "" {
		return mode
	}
	fallback := asciiFallbackFilename(clean)
	encoded := strings.ReplaceAll(url.PathEscape(clean), "'", "%27")
	return mode + `; filename="` + fallback + `"; filename*=UTF-8''` + encoded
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
