package factorhttp

import (
	"net/http"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/action"
)

func addSend(out transport.Routes, guard Guard, resp transport.Responder, s Mail) error {
	if err := route(out, http.MethodPost, "/api/v1/verification/email-codes", guard.Optional(func(w http.ResponseWriter, r *http.Request, p *access.Principal) {
		var in SendEmailCodeRequest
		if !resp.Decode(w, r, &in) {
			return
		}
		var actor string
		if p != nil {
			actor = p.AccountID
		}
		writeSendResult(resp, w, r, s.SendCode(r.Context(), action.Input{
			Locales: transport.AcceptedLocales(r.Context()),
			UUID:    actor,
			Email:   in.Email,
			Purpose: in.Purpose,
		}, false))
	})); err != nil {
		return err
	}
	return route(out, http.MethodPost, "/api/v1/me/2fa/email-codes", guard.RequireSession(func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		var in SendBoundEmailCodeRequest
		if !resp.Decode(w, r, &in) {
			return
		}
		writeSendResult(resp, w, r, s.SendCode(r.Context(), action.Input{
			Locales: transport.AcceptedLocales(r.Context()),
			UUID:    p.AccountID,
			Purpose: in.Purpose,
		}, true))
	}))
}
