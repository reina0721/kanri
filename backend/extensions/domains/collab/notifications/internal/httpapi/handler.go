package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/internal/locales"
)

type Guard interface {
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type Handlers struct {
	Store      api.Store
	Guard      Guard
	Responder  transport.Responder
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
}

func (h Handlers) Register(routes transport.Routes) error {
	for _, rt := range []transport.Route{
		{Method: http.MethodGet, Path: "/api/v1/me/notifications", Handle: h.Guard.RequireSession(h.listNotifications)},
		{Method: http.MethodPost, Path: "/api/v1/me/notifications/{notificationId}/read", Handle: h.Guard.RequireActiveSession(h.markRead)},
		{Method: http.MethodPost, Path: "/api/v1/me/notifications/read-all", Handle: h.Guard.RequireActiveSession(h.markAllRead)},
		{Method: http.MethodGet, Path: "/api/v1/me/notification-preferences", Handle: h.Guard.RequireSession(h.getPreferences)},
		{Method: http.MethodPut, Path: "/api/v1/me/notification-preferences", Handle: h.Guard.RequireActiveSession(h.updatePreferences)},
		{Method: http.MethodGet, Path: "/api/v1/me/push-devices", Handle: h.Guard.RequireSession(h.listPushDevices)},
		{Method: http.MethodPost, Path: "/api/v1/me/push-devices", Handle: h.Guard.RequireActiveSession(h.registerPushDevice)},
		{Method: http.MethodDelete, Path: "/api/v1/me/push-devices/{deviceId}", Handle: h.Guard.RequireActiveSession(h.deletePushDevice)},
		{Method: http.MethodGet, Path: "/api/v1/notifications/web-push-key", Handle: h.Guard.RequireSession(h.getWebPushKey)},
	} {
		rt.ID = rt.Method + " " + rt.Path
		rt.OperationOwner = "notifications"
		rt.OperationName = rt.ID
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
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

type notificationDTO struct {
	NotificationID string  `json:"notificationId"`
	Kind           string  `json:"kind"`
	Title          string  `json:"title"`
	Body           string  `json:"body"`
	SpaceID        string  `json:"spaceId,omitempty"`
	NodeID         string  `json:"nodeId,omitempty"`
	ResourceID     string  `json:"resourceId,omitempty"`
	ActorAccountID string  `json:"actorAccountId,omitempty"`
	ReadAt         *string `json:"readAt,omitempty"`
	CreatedAt      string  `json:"createdAt"`
}

type prefsRequest struct {
	InAppEnabled bool     `json:"inAppEnabled"`
	EmailEnabled bool     `json:"emailEnabled"`
	PushEnabled  bool     `json:"pushEnabled"`
	MutedKinds   []string `json:"mutedKinds,omitempty"`
}

type registerDeviceRequest struct {
	Channel    string `json:"channel,omitempty"`
	Platform   string `json:"platform,omitempty"`
	Label      string `json:"label,omitempty"`
	Endpoint   string `json:"endpoint"`
	P256DH     string `json:"p256dh,omitempty"`
	AuthSecret string `json:"authSecret,omitempty"`
}

type pushDeviceDTO struct {
	DeviceID   string `json:"deviceId"`
	Channel    string `json:"channel"`
	Platform   string `json:"platform"`
	Label      string `json:"label,omitempty"`
	Endpoint   string `json:"endpoint"`
	CreatedAt  string `json:"createdAt"`
	LastUsedAt string `json:"lastUsedAt"`
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string) {
	w.Header().Set("Cache-Control", "no-store")
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, nil)
}

func (h Handlers) mapErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, api.ErrInvalidInput):
		h.writeErr(w, r, http.StatusUnprocessableEntity, "notifications.invalid_input")
	case errors.Is(err, api.ErrNotFound):
		h.writeErr(w, r, http.StatusNotFound, "notifications.not_found")
	default:
		h.writeErr(w, r, http.StatusServiceUnavailable, "notifications.unavailable")
	}
}

func (h Handlers) listNotifications(w http.ResponseWriter, r *http.Request, p access.Principal) {
	unreadOnly := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("unreadOnly")), "true")
	page, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("page")))
	pageSize, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("pageSize")))
	items, total, unread, err := h.Store.ListNotifications(r.Context(), p.AccountID, unreadOnly, page, pageSize)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	dtos := make([]notificationDTO, 0, len(items))
	for _, it := range items {
		dtos = append(dtos, notificationDTO{
			NotificationID: it.NotificationID,
			Kind:           it.Kind,
			Title:          it.Title,
			Body:           it.Body,
			SpaceID:        it.SpaceID,
			NodeID:         it.NodeID,
			ResourceID:     it.ResourceID,
			ActorAccountID: it.ActorAccountID,
			ReadAt:         fmtOptTime(it.ReadAt),
			CreatedAt:      fmtTime(it.CreatedAt),
		})
	}
	h.Responder.OK(w, r, map[string]any{
		"items":  dtos,
		"total":  total,
		"unread": unread,
	})
}

func (h Handlers) markRead(w http.ResponseWriter, r *http.Request, p access.Principal) {
	id := strings.TrimSpace(r.PathValue("notificationId"))
	if id == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "notifications.invalid_input")
		return
	}
	if err := h.Store.MarkRead(r.Context(), p.AccountID, id); err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.NoContent(w, r)
}

func (h Handlers) markAllRead(w http.ResponseWriter, r *http.Request, p access.Principal) {
	n, err := h.Store.MarkAllRead(r.Context(), p.AccountID)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{"marked": n})
}

func (h Handlers) getPreferences(w http.ResponseWriter, r *http.Request, p access.Principal) {
	pref, err := h.Store.GetPreferences(r.Context(), p.AccountID)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"inAppEnabled": pref.InAppEnabled,
		"emailEnabled": pref.EmailEnabled,
		"pushEnabled":  pref.PushEnabled,
		"mutedKinds":   pref.MutedKinds,
		"updatedAt":    fmtTime(pref.UpdatedAt),
	})
}

func (h Handlers) updatePreferences(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var req prefsRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	updated, err := h.Store.UpdatePreferences(r.Context(), api.Preferences{
		AccountID:    p.AccountID,
		InAppEnabled: req.InAppEnabled,
		EmailEnabled: req.EmailEnabled,
		PushEnabled:  req.PushEnabled,
		MutedKinds:   req.MutedKinds,
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"inAppEnabled": updated.InAppEnabled,
		"emailEnabled": updated.EmailEnabled,
		"pushEnabled":  updated.PushEnabled,
		"mutedKinds":   updated.MutedKinds,
		"updatedAt":    fmtTime(updated.UpdatedAt),
	})
}

func (h Handlers) listPushDevices(w http.ResponseWriter, r *http.Request, p access.Principal) {
	devs, err := h.Store.ListPushDevices(r.Context(), p.AccountID)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	dtos := make([]pushDeviceDTO, 0, len(devs))
	for _, d := range devs {
		dtos = append(dtos, pushDeviceDTO{
			DeviceID:   d.DeviceID,
			Channel:    d.Channel,
			Platform:   d.Platform,
			Label:      d.Label,
			Endpoint:   d.Endpoint,
			CreatedAt:  fmtTime(d.CreatedAt),
			LastUsedAt: fmtTime(d.LastUsedAt),
		})
	}
	h.Responder.OK(w, r, map[string]any{"devices": dtos})
}

func (h Handlers) registerPushDevice(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var req registerDeviceRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	dev, err := h.Store.RegisterPushDevice(r.Context(), api.RegisterDeviceInput{
		AccountID:  p.AccountID,
		Channel:    req.Channel,
		Platform:   req.Platform,
		Label:      req.Label,
		Endpoint:   req.Endpoint,
		P256DH:     req.P256DH,
		AuthSecret: req.AuthSecret,
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, pushDeviceDTO{
		DeviceID:   dev.DeviceID,
		Channel:    dev.Channel,
		Platform:   dev.Platform,
		Label:      dev.Label,
		Endpoint:   dev.Endpoint,
		CreatedAt:  fmtTime(dev.CreatedAt),
		LastUsedAt: fmtTime(dev.LastUsedAt),
	})
}

func (h Handlers) deletePushDevice(w http.ResponseWriter, r *http.Request, p access.Principal) {
	deviceID := strings.TrimSpace(r.PathValue("deviceId"))
	if deviceID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "notifications.invalid_input")
		return
	}
	if err := h.Store.DeletePushDevice(r.Context(), p.AccountID, deviceID); err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.NoContent(w, r)
}

func (h Handlers) getWebPushKey(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	pushCfg := cfgpkg.LoadPush(r.Context(), h.RuntimeCfg)
	h.Responder.OK(w, r, map[string]any{
		"configured":     pushCfg.VAPIDPublicKey != "",
		"vapidPublicKey": pushCfg.VAPIDPublicKey,
	})
}
