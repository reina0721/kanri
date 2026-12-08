package factorhttp

import (
	"context"
	"net/http"

	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/locales"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/magiclink"
)

type MagicLinkIssuer interface {
	IssueAndSend(ctx context.Context, email string, acceptedLocales []string) magiclink.IssueResult
}

type RequestMagicLinkRequest struct {
	Email string `json:"email"`
}

type MagicLinkSentData struct {
	Sent             bool `json:"sent"`
	ExpiresInSeconds int  `json:"expiresInSeconds,omitempty"`
}

// AddMagicLink registers POST /api/v1/auth/magic-link on the provided route sink.
func AddMagicLink(out transport.Routes, resp transport.Responder, issuer MagicLinkIssuer) error {
	return route(out, http.MethodPost, "/api/v1/auth/magic-link", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var in RequestMagicLinkRequest
		if !resp.Decode(w, r, &in) {
			return
		}
		res := issuer.IssueAndSend(r.Context(), in.Email, transport.AcceptedLocales(r.Context()))
		switch res.Outcome {
		case magiclink.IssueSent:
			resp.OK(w, r, MagicLinkSentData{Sent: true, ExpiresInSeconds: res.ExpiresInSeconds})
		case magiclink.IssueInvalidInput:
			writeError(resp, w, r, http.StatusUnprocessableEntity, "verification.invalid_input")
		case magiclink.IssueOriginDenied:
			writeError(resp, w, r, http.StatusForbidden, "verification.origin_denied")
		case magiclink.IssueDisabled:
			writeError(resp, w, r, http.StatusForbidden, "verification.magic_link_disabled")
		case magiclink.IssueRateLimited:
			retry := res.RetryAfterSeconds
			if retry < 1 {
				retry = 1
			}
			transport.WriteRetryAfterError(resp, w, r, locales.Catalog(), http.StatusTooManyRequests, retry, "verification.rate_limited", nil)
		case magiclink.IssueDeliveryFailed:
			writeError(resp, w, r, http.StatusServiceUnavailable, "verification.delivery_failed")
		default:
			writeError(resp, w, r, http.StatusServiceUnavailable, "verification.service_unavailable")
		}
	})
}
