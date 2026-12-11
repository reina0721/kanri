package httpapi

import (
	"mime"
	"net/http"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/api"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/internal/blobs"
)

func (h Handlers) shareStream(w http.ResponseWriter, r *http.Request, action string) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	if h.ShareGrants == nil || h.ShareAuthorizer == nil || h.Guard == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "blobs.unavailable")
		return
	}
	var (
		claims  api.ShareStreamClaims
		storeID string
		err     error
	)
	if hg, ok := h.ShareGrants.(api.HintedGrants); ok {
		claims, storeID, err = hg.VerifyShareStreamHinted(r.PathValue("token"), action, clock.Now(h.Clock))
	} else {
		claims, err = h.ShareGrants.VerifyShareStream(r.PathValue("token"), action, clock.Now(h.Clock))
	}
	if err != nil {
		h.writeErr(w, r, http.StatusForbidden, "blobs.invalid_token")
		return
	}
	h.Guard.Optional(func(w http.ResponseWriter, r *http.Request, principal *access.Principal) {
		check := api.ShareStreamCheck{
			ShareID: claims.ShareID, ViewID: claims.ViewID, NodeID: claims.NodeID,
			Action: action, SHA256: claims.SHA256, VersionNo: claims.VersionNo, ShareRevision: claims.ShareRevision, ClientIP: h.clientIP(r),
			Filename: claims.Filename, MIMEType: claims.MIMEType, RequireConversion: claims.RequireConversion,
		}
		if principal != nil {
			if !principal.HasScope("files:" + action) {
				h.writeErr(w, r, http.StatusForbidden, "blobs.invalid_token")
				return
			}
			check.AccountID = principal.AccountID
			check.SessionID = principal.SessionID
		}
		visitor := transport.VisitorCookie(h.CookieTransport, r, "kanri_share_visitor")
		if cookie, err := r.Cookie(visitor.Name); err == nil {
			check.VisitorToken = cookie.Value
		}
		if (claims.AccountID != "" && claims.AccountID != check.AccountID) || h.ShareAuthorizer.AuthorizeShareStream(r.Context(), check) != nil {
			h.writeErr(w, r, http.StatusForbidden, "blobs.invalid_token")
			return
		}
		if action == api.StreamActionPreview {
			h.servePreview(w, r, claims.StreamClaims, storeID, true, claims.RequireConversion)
			return
		}
		h.serveObjectStreamHinted(w, r, storeID, blobs.ObjectKeyForHash(claims.SHA256), claims.MIMEType,
			formatDisposition("attachment", claims.Filename), "", "private, no-store")
	})(w, r)
}

func inlineMediaType(raw string) string {
	mt, _, err := mime.ParseMediaType(raw)
	if err != nil {
		return "application/octet-stream"
	}
	switch {
	case mt == "application/pdf", strings.HasPrefix(mt, "image/"), strings.HasPrefix(mt, "audio/"), strings.HasPrefix(mt, "video/"):
		return mt
	default:
		return "text/plain; charset=utf-8"
	}
}
