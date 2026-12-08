// Package httpapi implements the HTTP ticket-issuance endpoint for domains.gateway.
package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/realtime/gateway/api"
	"github.com/reina0721/kanri/backend/extensions/domains/realtime/gateway/internal/hub"
	"github.com/reina0721/kanri/backend/extensions/domains/realtime/gateway/internal/locales"
)

// Guard structurally matches sessionguard.decisions@1.
type Guard interface {
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

// PermCheck structurally matches rbac.path@1 for optional platform admin detection.
type PermCheck interface {
	AllowedPermission(ctx context.Context, principal access.Principal, permission string) (bool, error)
}

// Handlers binds HTTP routes owned by domains.gateway.
type Handlers struct {
	Engine    api.Engine
	Guard     Guard
	Responder transport.Responder
	PermCheck PermCheck
	Admission admission.Policy
}

type issueTicketRequest struct {
	Channels []string `json:"channels"`
}

type ticketPayload struct {
	Ticket    string   `json:"ticket"`
	ExpiresAt string   `json:"expiresAt"`
	Channels  []string `json:"channels,omitempty"`
}

// Register contributes POST /api/v1/realtime/tickets to transport.http.routes@1.
func (h Handlers) Register(routes transport.Routes) error {
	return routes.AddRoute(transport.Route{
		ID:             "POST /api/v1/realtime/tickets",
		Method:         http.MethodPost,
		Path:           "/api/v1/realtime/tickets",
		OperationOwner: "gateway",
		OperationName:  "POST /api/v1/realtime/tickets",
		Handle:         h.Guard.RequireSession(h.issueTicket),
	})
}

func (h Handlers) issueTicket(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, allowed, retryAfter := admission.BeginWithRetry(r.Context(), h.Admission, admission.Interaction, admission.VerifiedUUID(p.AccountID))
	if !allowed {
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retryAfter, "gateway.rate_limited", nil)
		return
	}
	defer release()

	var body issueTicketRequest
	if r.Body != nil && r.ContentLength != 0 {
		if !decodeOptional(h.Responder, w, r, &body) {
			return
		}
	}

	superAdmin := false
	if h.PermCheck != nil && p.AuthMethod != access.AuthPAT {
		if ok, err := h.PermCheck.AllowedPermission(r.Context(), p, "admin.spaces.override-acl"); err == nil && ok {
			superAdmin = true
		}
	}

	grant, err := h.Engine.IssueTicketWithRole(r.Context(), p.AccountID, p.UID, superAdmin, body.Channels)
	switch {
	case err == nil:
		transport.ReportResult(r.Context(), transport.Succeeded)
		h.Responder.Created(w, r, ticketPayload{
			Ticket:    grant.Ticket,
			ExpiresAt: time.UnixMilli(grant.ExpiresAt).UTC().Format(time.RFC3339),
			Channels:  grant.Channels,
		})
	case errors.Is(err, hub.ErrDraining):
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, 5, "gateway.draining", nil)
	case errors.Is(err, hub.ErrTooManyChannels):
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "gateway.too_many_channels", nil)
	case errors.Is(err, hub.ErrChannelForbidden):
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusForbidden, "gateway.channel_forbidden", nil)
	case errors.Is(err, hub.ErrInvalidChannel):
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "gateway.invalid_channel", nil)
	default:
		transport.ReportResult(r.Context(), transport.Failure(err))
		transport.WriteError(h.Responder, w, r, locales.Catalog(), http.StatusServiceUnavailable, "gateway.service_unavailable", nil)
	}
}

func decodeOptional(resp transport.Responder, w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.Body == nil || r.Body == http.NoBody {
		return true
	}
	// Peek first byte to allow empty POST bodies without failing strict JSON decoding.
	var first [1]byte
	n, err := r.Body.Read(first[:])
	if n == 0 && errors.Is(err, io.EOF) {
		return true
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return false
	}
	r.Body = &prefixReadCloser{prefix: first[:n], rc: r.Body}
	return resp.Decode(w, r, dst)
}

type prefixReadCloser struct {
	prefix []byte
	rc     io.ReadCloser
}

func (p *prefixReadCloser) Read(b []byte) (int, error) {
	if len(p.prefix) > 0 {
		n := copy(b, p.prefix)
		p.prefix = p.prefix[n:]
		return n, nil
	}
	return p.rc.Read(b)
}

func (p *prefixReadCloser) Close() error {
	return p.rc.Close()
}
