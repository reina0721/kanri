package http

import (
	"context"
	"errors"
	"net/http"
	"strings"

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
	AdminCreateBatch(ctx context.Context, actorUID int64, actorAccountID string, count int, note string) ([]api.Invitation, error)
	DisableInvitation(context.Context, string, string) error
}

type Queries interface {
	CheckInvitation(context.Context, string) (query.Availability, error)
	MyInvitations(context.Context, int64, int, int) query.List
	AdminListInvitations(ctx context.Context, filter api.AdminListFilter) (api.InvitationPage, error)
	AdminInspect(ctx context.Context, code string) (api.Invitation, error)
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
			retry := res.RetryAfterSeconds
			if retry <= 0 {
				retry = issue.CooldownRetryAfterSeconds
			}
			transport.WriteRetryAfterError(resp, w, r, locales.Catalog(), http.StatusTooManyRequests, retry, "invitations.new_account_cooldown", nil)
		case issue.Cooling:
			retry := res.RetryAfterSeconds
			if retry <= 0 {
				retry = issue.CooldownRetryAfterSeconds
			}
			transport.WriteRetryAfterError(resp, w, r, locales.Catalog(), http.StatusTooManyRequests, retry, "invitations.cooldown_active", nil)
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
		items := toListItemDTOs(res.Page.Items)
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

	adminList := guard.RequirePermission("admin.invitations.read", func(w http.ResponseWriter, r *http.Request, _ access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		pg, errs := transport.ParseOffsetPage(r.URL.Query(), 20, 100, nil, "", "")
		if len(errs) > 0 {
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "invitations.invalid_pagination", nil, errs...)
			return
		}
		page, err := queries.AdminListInvitations(r.Context(), api.AdminListFilter{
			Status:   strings.TrimSpace(r.URL.Query().Get("status")),
			Query:    strings.TrimSpace(r.URL.Query().Get("q")),
			Page:     pg.Page,
			PageSize: pg.PageSize,
		})
		if err != nil {
			if errors.Is(err, api.ErrInvalidInput) {
				transport.WriteError(resp, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "invitations.invalid_input", nil)
				return
			}
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusServiceUnavailable, "invitations.service_unavailable", nil)
			return
		}
		items := toListItemDTOs(page.Items)
		resp.OK(w, r, items, &transport.Meta{
			Page: &transport.PageMeta{
				Page:     pg.Page,
				PageSize: pg.PageSize,
				Total:    page.Total,
				HasMore:  int64(pg.Page*pg.PageSize) < page.Total,
			},
		})
	})

	adminBatchCreate := guard.RequirePermission("admin.invitations.write", func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		var req AdminCreateInvitationsRequest
		if !resp.Decode(w, r, &req) {
			return
		}
		if req.Count == 0 {
			req.Count = 1
		}
		created, err := issues.AdminCreateBatch(r.Context(), p.UID, p.AccountID, req.Count, req.Note)
		if err != nil {
			if errors.Is(err, api.ErrInvalidInput) {
				transport.WriteError(resp, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "invitations.invalid_input", nil)
				return
			}
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusServiceUnavailable, "invitations.service_unavailable", nil)
			return
		}
		out := make([]InvitationData, 0, len(created))
		for _, inv := range created {
			out = append(out, InvitationData{
				InvitationID: inv.InvitationID,
				Code:         inv.Code,
				Note:         inv.Note,
				CreatedAt:    formatMillis(inv.Generated),
			})
		}
		resp.Created(w, r, out)
	})

	adminInspect := guard.RequirePermission("admin.invitations.read", func(w http.ResponseWriter, r *http.Request, _ access.Principal) {
		w.Header().Set("Cache-Control", "no-store")
		code := strings.TrimSpace(r.PathValue("code"))
		inv, err := queries.AdminInspect(r.Context(), code)
		switch {
		case err == nil:
			out := AdminInvitationData{
				InvitationID:      inv.InvitationID,
				Code:              inv.Code,
				Status:            invitationStatus(inv.Disabled, inv.Used),
				CreatorUID:        inv.CreatorUID,
				CreatorAccountID:  inv.CreatorUUID,
				Note:              inv.Note,
				Disabled:          inv.Disabled,
				CreatedAt:         formatMillis(inv.Generated),
				AssigneeAccountID: inv.AssigneeUUID,
			}
			if inv.Assignee != nil {
				out.AssigneeUID = *inv.Assignee
			}
			if inv.Used != nil && *inv.Used > 0 {
				out.UsedAt = formatMillis(*inv.Used)
			}
			resp.OK(w, r, out)
		case errors.Is(err, api.ErrInvalidInput):
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusUnprocessableEntity, "invitations.invalid_code", nil)
		case errors.Is(err, api.ErrNotFound):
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
		{Method: http.MethodGet, Path: "/api/v1/admin/invitations", Permission: "admin.invitations.read", Handle: adminList},
		{Method: http.MethodPost, Path: "/api/v1/admin/invitations", Permission: "admin.invitations.write", Handle: adminBatchCreate},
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

func toListItemDTOs(rows []api.InvitationListItem) []InvitationListItemData {
	items := make([]InvitationListItemData, 0, len(rows))
	for _, row := range rows {
		item := InvitationListItemData{
			InvitationID:      row.InvitationID,
			Code:              row.Code,
			Status:            invitationStatus(row.Disabled, row.Used),
			CreatorUID:        row.CreatorUID,
			CreatorAccountID:  row.CreatorUUID,
			Note:              row.Note,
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
	return items
}
