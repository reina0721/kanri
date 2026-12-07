package http

import (
	"context"
	"errors"
	"net/http"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/internal/issue"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/internal/locales"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/internal/query"
)

type Guard interface {
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type Issues interface {
	CreateInvitation(context.Context, int64) issue.Result
	DisableInvitation(context.Context, string, string) error
}

type Queries interface {
	CheckInvitation(context.Context, string) (query.Availability, error)
	MyInvitations(context.Context, int64, int, int) query.List
	InvitationUser(context.Context, string) query.Assignee
}

func Register(routes transport.Routes, issues Issues, queries Queries, guard Guard, resp transport.Responder) error {
	create := guard.RequireActiveSession(func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		res := issues.CreateInvitation(r.Context(), p.UID)
		switch res.State {
		case issue.Issued:
			resp.Created(w, r, InvitationData{
				InvitationID: res.Invitation.InvitationID,
				Code:         res.Invitation.Code,
				CreatedAt:    formatMillis(res.Invitation.Generated),
			})
		case issue.OriginDenied:
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusForbidden, "invitations.origin_denied", nil)
		case issue.RateLimited:
			transport.WriteRetryAfterError(resp, w, r, locales.Catalog(), http.StatusTooManyRequests, res.RetryAfterSeconds, "invitations.rate_limited", nil)
		case issue.NewAccountCooling:
			transport.WriteRetryAfterError(resp, w, r, locales.Catalog(), http.StatusTooManyRequests, issue.CooldownRetryAfterSeconds, "invitations.new_account_cooldown", nil)
		case issue.Cooling:
			transport.WriteRetryAfterError(resp, w, r, locales.Catalog(), http.StatusTooManyRequests, issue.CooldownRetryAfterSeconds, "invitations.cooldown_active", nil)
		case issue.InvalidIssuer:
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusNotFound, "invitations.not_found", nil)
		default:
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusServiceUnavailable, "invitations.service_unavailable", nil)
		}
	})

	list := guard.RequireSession(func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		pg, errs := transport.ParseOffsetPage(r.URL.Query(), 20, 100, nil, "", "")
		if len(errs) > 0 {
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "invitations.invalid_pagination", nil, errs...)
			return
		}
		res := queries.MyInvitations(r.Context(), p.UID, pg.Page, pg.PageSize)
		if res.State != query.Listed {
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusServiceUnavailable, "invitations.service_unavailable", nil)
			return
		}
		items := make([]InvitationListItemData, 0, len(res.Page.Items))
		for _, row := range res.Page.Items {
			item := InvitationListItemData{
				InvitationID:      row.InvitationID,
				Code:              row.Code,
				CreatedAt:         formatMillis(row.Generated),
				Disabled:          row.Disabled,
				AssigneeUID:       row.Assignee,
				AssigneeAccountID: row.AssigneeUUID,
			}
			if row.Used != nil && *row.Used > 0 {
				item.UsedAt = formatMillis(*row.Used)
			}
			items = append(items, item)
		}
		hasMore := int64(pg.Page*pg.PageSize) < res.Page.Total
		resp.OK(w, r, items, &transport.Meta{
			Page: &transport.PageMeta{
				Page:     pg.Page,
				PageSize: pg.PageSize,
				Total:    res.Page.Total,
				HasMore:  hasMore,
			},
		})
	})

	availability := func(w http.ResponseWriter, r *http.Request) {
		code := r.PathValue("code")
		state, _ := queries.CheckInvitation(r.Context(), code)
		switch state {
		case query.Available:
			resp.OK(w, r, AvailabilityData{Code: code, Available: true})
		case query.Unavailable:
			resp.OK(w, r, AvailabilityData{Code: code, Available: false})
		case query.InvalidCode:
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "invitations.invalid_code", nil)
		default:
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusServiceUnavailable, "invitations.service_unavailable", nil)
		}
	}

	adminInspect := guard.RequirePermission("admin.invitations.read", func(w http.ResponseWriter, r *http.Request, _ access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		code := r.PathValue("code")
		res := queries.InvitationUser(r.Context(), code)
		switch res.State {
		case query.UserFound:
			out := AdminInvitationData{
				Code:              code,
				AssigneeAccountID: res.AccountID,
				AssigneeUID:       res.UID,
			}
			if res.UsedAt != nil && *res.UsedAt > 0 {
				out.UsedAt = formatMillis(*res.UsedAt)
			}
			resp.OK(w, r, out)
		case query.InvalidInvitation:
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "invitations.invalid_code", nil)
		case query.Unassigned:
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusConflict, "invitations.unassigned", nil)
		case query.UserNotFound:
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusNotFound, "invitations.not_found", nil)
		default:
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusServiceUnavailable, "invitations.service_unavailable", nil)
		}
	})

	adminDisable := guard.RequirePermission("admin.invitations.write", func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		code := r.PathValue("code")
		if !api.ValidCode(code) {
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "invitations.invalid_code", nil)
			return
		}
		err := issues.DisableInvitation(r.Context(), p.AccountID, code)
		if errors.Is(err, api.ErrNotFound) {
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusNotFound, "invitations.not_found", nil)
			return
		}
		if err != nil {
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusServiceUnavailable, "invitations.service_unavailable", nil)
			return
		}
		resp.NoContent(w, r)
	})

	for _, rt := range []transport.Route{
		{Method: http.MethodPost, Path: "/api/v1/me/invitations", Handle: create},
		{Method: http.MethodGet, Path: "/api/v1/me/invitations", Handle: list},
		{Method: http.MethodGet, Path: "/api/v1/invitations/{code}/availability", Handle: http.HandlerFunc(availability)},
		{Method: http.MethodGet, Path: "/api/v1/admin/invitations/{code}", Permission: "admin.invitations.read", Handle: adminInspect},
		{Method: http.MethodDelete, Path: "/api/v1/admin/invitations/{code}", Permission: "admin.invitations.write", Handle: adminDisable},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "invitations"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}
