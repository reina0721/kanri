package factorhttp

import (
	"context"
	"net/http"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/action"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/locales"
)

type State = api.FactorStates

type FactorOperations interface {
	ResetEmployee(context.Context, access.Principal, int64, string) error
	PrepareTOTP(ctx context.Context, in action.Input) action.Factor
	ConfirmEmail(ctx context.Context, in action.Input) action.Factor
	ConfirmTOTP(ctx context.Context, in action.Input) action.Factor
	DeleteFactor(ctx context.Context, in action.Input, isTOTP bool) action.Factor
}

type Mail interface {
	PrepareEnrollment(context.Context, action.Input) action.Delivery
	SendCode(context.Context, action.Input, bool) action.Delivery
}

func Add(out transport.Routes, guard Guard, resp transport.Responder, state State, s FactorOperations, sender Mail, policies ...admission.Policy) error {
	var policy admission.Policy
	if len(policies) > 0 {
		policy = policies[0]
	}
	if err := addStates(out, guard, resp, state, policy); err != nil {
		return err
	}
	if err := addDevices(out, guard, resp, s, sender); err != nil {
		return err
	}
	if err := addReset(out, guard, resp, s); err != nil {
		return err
	}
	return addSend(out, guard, resp, sender)
}

func addStates(out transport.Routes, guard Guard, resp transport.Responder, s State, policy admission.Policy) error {
	if err := route(out, http.MethodGet, "/api/v1/auth/2fa/status", func(w http.ResponseWriter, r *http.Request) {
		release, allowed, retryAfter := admission.BeginWithRetry(r.Context(), policy, admission.Lookup, admission.Subject{})
		if !allowed {
			w.Header().Set("Cache-Control", "no-store")
			transport.WriteRetryAfterError(resp, w, r, locales.Catalog(), http.StatusTooManyRequests, retryAfter, "verification.rate_limited", nil)
			return
		}
		defer release()
		writeState(resp, w, r, s.StateByEmail(r.Context(), r.URL.Query().Get("email")))
	}); err != nil {
		return err
	}
	return route(out, http.MethodGet, "/api/v1/me/2fa", guard.RequireSession(func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		writeState(resp, w, r, s.StateBySession(r.Context(), p.AccountID, ""))
	}))
}
