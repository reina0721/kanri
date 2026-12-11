package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/integrations/webhooks/api"
	"github.com/reina0721/kanri/backend/extensions/domains/integrations/webhooks/internal/locales"
)

var (
	auditWebhookCreate = audit.Define("webhooks.create")
	auditWebhookUpdate = audit.Define("webhooks.update")
	auditWebhookDelete = audit.Define("webhooks.delete")
	auditWebhookRotate = audit.Define("webhooks.rotate_secret")
)

type Guard interface {
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type PlatformPermCheck interface {
	AllowedPermission(ctx context.Context, principal access.Principal, permission string) (bool, error)
}

type Handlers struct {
	Store     api.Store
	PermCheck PlatformPermCheck
	Guard     Guard
	Responder transport.Responder
	Audit     audit.Recorder
	Admission admission.Policy
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/webhooks", Handle: h.Guard.RequireSession(h.listSpace)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/webhooks", Handle: h.Guard.RequireActiveSession(h.createSpace)},
		{Method: http.MethodPatch, Path: "/api/v1/spaces/{spaceId}/webhooks/{webhookId}", Handle: h.Guard.RequireActiveSession(h.updateSpace)},
		{Method: http.MethodDelete, Path: "/api/v1/spaces/{spaceId}/webhooks/{webhookId}", Handle: h.Guard.RequireActiveSession(h.deleteSpace)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/webhooks/{webhookId}/rotate-secret", Handle: h.Guard.RequireActiveSession(h.rotateSpaceSecret)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/webhooks/{webhookId}/test", Handle: h.Guard.RequireActiveSession(h.testSpace)},
		{Method: http.MethodGet, Path: "/api/v1/spaces/{spaceId}/webhooks/{webhookId}/deliveries", Handle: h.Guard.RequireSession(h.listSpaceDeliveries)},
		{Method: http.MethodPost, Path: "/api/v1/spaces/{spaceId}/webhooks/{webhookId}/deliveries/{deliveryId}/redeliver", Handle: h.Guard.RequireActiveSession(h.redeliverSpace)},
		{Method: http.MethodGet, Path: "/api/v1/admin/webhooks", Permission: "admin.webhooks.read", Handle: h.Guard.RequireActiveSession(h.listAdmin)},
		{Method: http.MethodPost, Path: "/api/v1/admin/webhooks", Permission: "admin.webhooks.write", Handle: h.Guard.RequireActiveSession(h.createAdmin)},
		{Method: http.MethodPatch, Path: "/api/v1/admin/webhooks/{webhookId}", Permission: "admin.webhooks.write", Handle: h.Guard.RequireActiveSession(h.updateAdmin)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/webhooks/{webhookId}", Permission: "admin.webhooks.write", Handle: h.Guard.RequireActiveSession(h.deleteAdmin)},
		{Method: http.MethodPost, Path: "/api/v1/admin/webhooks/{webhookId}/rotate-secret", Permission: "admin.webhooks.write", Handle: h.Guard.RequireActiveSession(h.rotateAdminSecret)},
		{Method: http.MethodGet, Path: "/api/v1/admin/webhooks/{webhookId}/deliveries", Permission: "admin.webhooks.read", Handle: h.Guard.RequireActiveSession(h.listAdminDeliveries)},
		{Method: http.MethodPost, Path: "/api/v1/admin/webhooks/{webhookId}/deliveries/{deliveryId}/redeliver", Permission: "admin.webhooks.write", Handle: h.Guard.RequireActiveSession(h.redeliverAdmin)},
		{Method: http.MethodPost, Path: "/api/v1/admin/webhooks/{webhookId}/test", Permission: "admin.webhooks.write", Handle: h.Guard.RequireActiveSession(h.testAdmin)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "webhooks"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

func (h Handlers) hasAdminPerm(ctx context.Context, p access.Principal, perm string) bool {
	if h.PermCheck == nil || p.AccountID == "" || p.AuthMethod == access.AuthPAT {
		return false
	}
	ok, err := h.PermCheck.AllowedPermission(ctx, p, perm)
	return err == nil && ok
}

func (h Handlers) spaceActor(ctx context.Context, p access.Principal) api.Actor {
	return api.Actor{
		AccountID:  p.AccountID,
		SuperAdmin: h.hasAdminPerm(ctx, p, "admin.spaces.override-acl") || h.hasAdminPerm(ctx, p, "admin.webhooks.write"),
	}
}

func fmtTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func fmtOptTime(ms *int64) *string {
	if ms == nil || *ms <= 0 {
		return nil
	}
	s := fmtTime(*ms)
	return &s
}

type subDTO struct {
	WebhookID           string   `json:"webhookId"`
	Scope               string   `json:"scope"`
	SpaceID             string   `json:"spaceId,omitempty"`
	Name                string   `json:"name"`
	URL                 string   `json:"url"`
	Secret              string   `json:"secret,omitempty"`
	SecretPrefix        string   `json:"secretPrefix"`
	Events              []string `json:"events"`
	Enabled             bool     `json:"enabled"`
	ConsecutiveFailures int      `json:"consecutiveFailures"`
	LastError           string   `json:"lastError,omitempty"`
	CreatedBy           string   `json:"createdBy"`
	CreatedAt           string   `json:"createdAt"`
	UpdatedAt           string   `json:"updatedAt"`
}

func toSubDTO(s api.Subscription) subDTO {
	return subDTO{
		WebhookID:           s.WebhookID,
		Scope:               s.Scope,
		SpaceID:             s.SpaceID,
		Name:                s.Name,
		URL:                 s.URL,
		Secret:              s.Secret,
		SecretPrefix:        s.SecretPrefix,
		Events:              s.Events,
		Enabled:             s.Enabled,
		ConsecutiveFailures: s.ConsecutiveFailures,
		LastError:           s.LastError,
		CreatedBy:           s.CreatedBy,
		CreatedAt:           fmtTime(s.CreatedAt),
		UpdatedAt:           fmtTime(s.UpdatedAt),
	}
}

type deliveryDTO struct {
	DeliveryID   string  `json:"deliveryId"`
	WebhookID    string  `json:"webhookId"`
	EventID      string  `json:"eventId"`
	EventType    string  `json:"eventType"`
	PayloadJSON  string  `json:"payloadJson,omitempty"`
	Status       string  `json:"status"`
	Attempts     int     `json:"attempts"`
	StatusCode   int     `json:"statusCode,omitempty"`
	DurationMs   int64   `json:"durationMs,omitempty"`
	ResponseSnip string  `json:"responseSnip,omitempty"`
	ErrorMessage string  `json:"errorMessage,omitempty"`
	CreatedAt    string  `json:"createdAt"`
	CompletedAt  *string `json:"completedAt,omitempty"`
}

func toDeliveryDTO(d api.Delivery) deliveryDTO {
	return deliveryDTO{
		DeliveryID:   d.DeliveryID,
		WebhookID:    d.WebhookID,
		EventID:      d.EventID,
		EventType:    d.EventType,
		PayloadJSON:  d.PayloadJSON,
		Status:       d.Status,
		Attempts:     d.Attempts,
		StatusCode:   d.StatusCode,
		DurationMs:   d.DurationMs,
		ResponseSnip: d.ResponseSnip,
		ErrorMessage: d.ErrorMessage,
		CreatedAt:    fmtTime(d.CreatedAt),
		CompletedAt:  fmtOptTime(d.CompletedAt),
	}
}

type createReq struct {
	Name    string   `json:"name"`
	URL     string   `json:"url"`
	Events  []string `json:"events,omitempty"`
	Enabled *bool    `json:"enabled,omitempty"`
}

type updateReq struct {
	Name    *string  `json:"name,omitempty"`
	URL     *string  `json:"url,omitempty"`
	Events  []string `json:"events,omitempty"`
	Enabled *bool    `json:"enabled,omitempty"`
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string) {
	w.Header().Set("Cache-Control", "no-store")
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func (h Handlers) mapErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, api.ErrInvalidInput):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "webhooks.invalid_input")
	case errors.Is(err, api.ErrNotFound):
		h.writeErr(w, r, http.StatusNotFound, "webhooks.not_found")
	case errors.Is(err, api.ErrForbidden):
		h.writeErr(w, r, http.StatusForbidden, "webhooks.forbidden")
	case errors.Is(err, api.ErrDisabled):
		h.writeErr(w, r, http.StatusForbidden, "webhooks.disabled")
	case errors.Is(err, api.ErrLimitReached):
		h.writeErr(w, r, http.StatusConflict, "webhooks.limit_reached")
	default:
		h.writeErr(w, r, http.StatusServiceUnavailable, "webhooks.unavailable")
	}
}

func (h Handlers) admit(w http.ResponseWriter, r *http.Request, accountID string) (func(), bool) {
	release, allowed, retrySec := admission.BeginWithRetry(r.Context(), h.Admission, admission.Signing, admission.VerifiedUUID(accountID))
	if !allowed {
		w.Header().Set("Cache-Control", "no-store")
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retrySec, "webhooks.rate_limited", nil)
		return nil, false
	}
	return release, true
}

func (h Handlers) writeSubList(w http.ResponseWriter, r *http.Request, items []api.Subscription) {
	dtos := make([]subDTO, 0, len(items))
	for _, it := range items {
		dtos = append(dtos, toSubDTO(it))
	}
	h.Responder.OK(w, r, map[string]any{"webhooks": dtos})
}

func (h Handlers) listFor(w http.ResponseWriter, r *http.Request, spaceID string, actor api.Actor) {
	items, err := h.Store.List(r.Context(), spaceID, actor)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.writeSubList(w, r, items)
}

func (h Handlers) createFor(w http.ResponseWriter, r *http.Request, spaceID string, actor api.Actor) {
	release, ok := h.admit(w, r, actor.AccountID)
	if !ok {
		return
	}
	defer release()
	var req createReq
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	created, err := h.Store.Create(r.Context(), api.CreateInput{
		SpaceID: spaceID,
		Name:    req.Name,
		URL:     req.URL,
		Events:  req.Events,
		Enabled: req.Enabled,
		Actor:   actor,
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditWebhookCreate,
		Actor:   audit.UUID(actor.AccountID),
		Object:  audit.Ref("webhook", created.WebhookID),
		Outcome: audit.Succeeded,
	})
	w.Header().Set("Cache-Control", "no-store")
	h.Responder.Created(w, r, toSubDTO(created))
}

func (h Handlers) updateFor(w http.ResponseWriter, r *http.Request, spaceID, webhookID string, actor api.Actor) {
	var req updateReq
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	updated, err := h.Store.Update(r.Context(), api.UpdateInput{
		SpaceID:   spaceID,
		WebhookID: webhookID,
		Name:      req.Name,
		URL:       req.URL,
		Events:    req.Events,
		Enabled:   req.Enabled,
		Actor:     actor,
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditWebhookUpdate,
		Actor:   audit.UUID(actor.AccountID),
		Object:  audit.Ref("webhook", updated.WebhookID),
		Outcome: audit.Succeeded,
	})
	h.Responder.OK(w, r, toSubDTO(updated))
}

func (h Handlers) deleteFor(w http.ResponseWriter, r *http.Request, spaceID, webhookID string, actor api.Actor) {
	if err := h.Store.Delete(r.Context(), spaceID, webhookID, actor); err != nil {
		h.mapErr(w, r, err)
		return
	}
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditWebhookDelete,
		Actor:   audit.UUID(actor.AccountID),
		Object:  audit.Ref("webhook", webhookID),
		Outcome: audit.Succeeded,
	})
	h.Responder.NoContent(w, r)
}

func (h Handlers) listDeliveriesFor(w http.ResponseWriter, r *http.Request, spaceID, webhookID string, actor api.Actor) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(strings.TrimSpace(q.Get("page")))
	pageSize, _ := strconv.Atoi(strings.TrimSpace(q.Get("pageSize")))
	filter := api.DeliveryFilter{
		Status:    strings.TrimSpace(q.Get("status")),
		EventType: strings.TrimSpace(q.Get("eventType")),
	}
	items, total, err := h.Store.ListDeliveries(r.Context(), spaceID, webhookID, page, pageSize, actor, filter)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	dtos := make([]deliveryDTO, 0, len(items))
	for _, it := range items {
		dtos = append(dtos, toDeliveryDTO(it))
	}
	h.Responder.OK(w, r, map[string]any{"deliveries": dtos, "total": total})
}

func (h Handlers) rotateSecretFor(w http.ResponseWriter, r *http.Request, spaceID, webhookID string, actor api.Actor) {
	sub, err := h.Store.RotateSecret(r.Context(), spaceID, webhookID, actor)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	// Audit emission failure does not roll back the already-committed secret rotation.
	_ = audit.Emit(r.Context(), h.Audit, audit.Event{
		Action:  auditWebhookRotate,
		Actor:   audit.UUID(actor.AccountID),
		Object:  audit.Ref("webhook", webhookID),
		Outcome: audit.Succeeded,
	})
	w.Header().Set("Cache-Control", "no-store")
	h.Responder.OK(w, r, toSubDTO(sub))
}

func (h Handlers) redeliverFor(w http.ResponseWriter, r *http.Request, spaceID, webhookID, deliveryID string, actor api.Actor) {
	del, err := h.Store.Redeliver(r.Context(), spaceID, webhookID, deliveryID, actor)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toDeliveryDTO(del))
}

func (h Handlers) testFor(w http.ResponseWriter, r *http.Request, spaceID, webhookID string, actor api.Actor) {
	release, ok := h.admit(w, r, actor.AccountID)
	if !ok {
		return
	}
	defer release()
	del, err := h.Store.SendTest(r.Context(), spaceID, webhookID, actor)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toDeliveryDTO(del))
}

func (h Handlers) listSpace(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.listFor(w, r, strings.TrimSpace(r.PathValue("spaceId")), h.spaceActor(r.Context(), p))
}

func (h Handlers) createSpace(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.createFor(w, r, strings.TrimSpace(r.PathValue("spaceId")), h.spaceActor(r.Context(), p))
}

func (h Handlers) updateSpace(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.updateFor(w, r, strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("webhookId")), h.spaceActor(r.Context(), p))
}

func (h Handlers) deleteSpace(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.deleteFor(w, r, strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("webhookId")), h.spaceActor(r.Context(), p))
}

func (h Handlers) rotateSpaceSecret(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.rotateSecretFor(w, r, strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("webhookId")), h.spaceActor(r.Context(), p))
}

func (h Handlers) testSpace(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.testFor(w, r, strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("webhookId")), h.spaceActor(r.Context(), p))
}

func (h Handlers) listSpaceDeliveries(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.listDeliveriesFor(w, r, strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("webhookId")), h.spaceActor(r.Context(), p))
}

func (h Handlers) redeliverSpace(w http.ResponseWriter, r *http.Request, p access.Principal) {
	h.redeliverFor(w, r, strings.TrimSpace(r.PathValue("spaceId")), strings.TrimSpace(r.PathValue("webhookId")), strings.TrimSpace(r.PathValue("deliveryId")), h.spaceActor(r.Context(), p))
}

func (h Handlers) listAdmin(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !h.hasAdminPerm(r.Context(), p, "admin.webhooks.read") {
		h.writeErr(w, r, http.StatusForbidden, "webhooks.forbidden")
		return
	}
	q := r.URL.Query()
	items, err := h.Store.ListWithFilter(r.Context(), api.ListFilter{
		Scope:   strings.TrimSpace(q.Get("scope")),
		SpaceID: strings.TrimSpace(q.Get("spaceId")),
	}, api.Actor{AccountID: p.AccountID, SuperAdmin: true})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.writeSubList(w, r, items)
}

func (h Handlers) createAdmin(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !h.hasAdminPerm(r.Context(), p, "admin.webhooks.write") {
		h.writeErr(w, r, http.StatusForbidden, "webhooks.forbidden")
		return
	}
	h.createFor(w, r, "", api.Actor{AccountID: p.AccountID, SuperAdmin: true})
}

func (h Handlers) updateAdmin(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !h.hasAdminPerm(r.Context(), p, "admin.webhooks.write") {
		h.writeErr(w, r, http.StatusForbidden, "webhooks.forbidden")
		return
	}
	h.updateFor(w, r, "", strings.TrimSpace(r.PathValue("webhookId")), api.Actor{AccountID: p.AccountID, SuperAdmin: true})
}

func (h Handlers) deleteAdmin(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !h.hasAdminPerm(r.Context(), p, "admin.webhooks.write") {
		h.writeErr(w, r, http.StatusForbidden, "webhooks.forbidden")
		return
	}
	h.deleteFor(w, r, "", strings.TrimSpace(r.PathValue("webhookId")), api.Actor{AccountID: p.AccountID, SuperAdmin: true})
}

func (h Handlers) rotateAdminSecret(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !h.hasAdminPerm(r.Context(), p, "admin.webhooks.write") {
		h.writeErr(w, r, http.StatusForbidden, "webhooks.forbidden")
		return
	}
	h.rotateSecretFor(w, r, "", strings.TrimSpace(r.PathValue("webhookId")), api.Actor{AccountID: p.AccountID, SuperAdmin: true})
}

func (h Handlers) listAdminDeliveries(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !h.hasAdminPerm(r.Context(), p, "admin.webhooks.read") {
		h.writeErr(w, r, http.StatusForbidden, "webhooks.forbidden")
		return
	}
	h.listDeliveriesFor(w, r, "", strings.TrimSpace(r.PathValue("webhookId")), api.Actor{AccountID: p.AccountID, SuperAdmin: true})
}

func (h Handlers) redeliverAdmin(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !h.hasAdminPerm(r.Context(), p, "admin.webhooks.write") {
		h.writeErr(w, r, http.StatusForbidden, "webhooks.forbidden")
		return
	}
	h.redeliverFor(w, r, "", strings.TrimSpace(r.PathValue("webhookId")), strings.TrimSpace(r.PathValue("deliveryId")), api.Actor{AccountID: p.AccountID, SuperAdmin: true})
}

func (h Handlers) testAdmin(w http.ResponseWriter, r *http.Request, p access.Principal) {
	if !h.hasAdminPerm(r.Context(), p, "admin.webhooks.write") {
		h.writeErr(w, r, http.StatusForbidden, "webhooks.forbidden")
		return
	}
	h.testFor(w, r, "", strings.TrimSpace(r.PathValue("webhookId")), api.Actor{AccountID: p.AccountID, SuperAdmin: true})
}
