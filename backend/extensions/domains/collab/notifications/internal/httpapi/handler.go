package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/push"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/internal/locales"
)

const (
	PermConfigRead  = "admin.runtimeconfig.read"
	PermConfigWrite = "admin.runtimeconfig.write"
)

type Guard interface {
	RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

// RuntimeConfigStore structurally matches runtimecfg.store@1 without cross-leaf imports.
type RuntimeConfigStore interface {
	runtimecfg.Reader
}

type Handlers struct {
	Store       api.Store
	Guard       Guard
	Responder   transport.Responder
	RuntimeCfg  runtimecfg.Reader
	ConfigStore RuntimeConfigStore
	Clock       clock.Source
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
		{Method: http.MethodPost, Path: "/api/v1/me/push-devices/{deviceId}/test", Handle: h.Guard.RequireActiveSession(h.testMyPushDevice)},
		{Method: http.MethodGet, Path: "/api/v1/notifications/web-push-key", Handle: h.Guard.RequireSession(h.getWebPushKey)},
		{Method: http.MethodGet, Path: "/api/v1/admin/notifications/status", Permission: PermConfigRead, Handle: h.Guard.RequirePermission(PermConfigRead, h.getAdminStatus)},
		{Method: http.MethodPost, Path: "/api/v1/admin/notifications/vapid/generate", Permission: PermConfigWrite, Handle: h.Guard.RequirePermission(PermConfigWrite, h.generateVAPIDKeys)},
		{Method: http.MethodPost, Path: "/api/v1/admin/notifications/push/test", Permission: PermConfigWrite, Handle: h.Guard.RequirePermission(PermConfigWrite, h.adminTestPush)},
		{Method: http.MethodGet, Path: "/api/v1/admin/notifications/im-channels", Permission: PermConfigRead, Handle: h.Guard.RequirePermission(PermConfigRead, h.listIMChannels)},
		{Method: http.MethodPost, Path: "/api/v1/admin/notifications/im-channels", Permission: PermConfigWrite, Handle: h.Guard.RequirePermission(PermConfigWrite, h.createIMChannel)},
		{Method: http.MethodPatch, Path: "/api/v1/admin/notifications/im-channels/{channelId}", Permission: PermConfigWrite, Handle: h.Guard.RequirePermission(PermConfigWrite, h.updateIMChannel)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/notifications/im-channels/{channelId}", Permission: PermConfigWrite, Handle: h.Guard.RequirePermission(PermConfigWrite, h.deleteIMChannel)},
		{Method: http.MethodPost, Path: "/api/v1/admin/notifications/im-channels/{channelId}/test", Permission: PermConfigWrite, Handle: h.Guard.RequirePermission(PermConfigWrite, h.testIMChannel)},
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
	InAppEnabled       bool     `json:"inAppEnabled"`
	EmailEnabled       bool     `json:"emailEnabled"`
	PushEnabled        bool     `json:"pushEnabled"`
	MutedKinds         []string `json:"mutedKinds,omitempty"`
	QuietHoursEnabled  *bool    `json:"quietHoursEnabled,omitempty"`
	QuietHoursStart    *string  `json:"quietHoursStart,omitempty"`
	QuietHoursEnd      *string  `json:"quietHoursEnd,omitempty"`
	QuietHoursTimezone *string  `json:"quietHoursTimezone,omitempty"`
	DigestMode         *string  `json:"digestMode,omitempty"`
	DigestHour         *int     `json:"digestHour,omitempty"`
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

type generateVAPIDRequest struct {
	Apply   bool   `json:"apply,omitempty"`
	Subject string `json:"subject,omitempty"`
}

type inlineSubscriptionRequest struct {
	Channel    string `json:"channel,omitempty"`
	Platform   string `json:"platform,omitempty"`
	Endpoint   string `json:"endpoint"`
	P256DH     string `json:"p256dh,omitempty"`
	AuthSecret string `json:"authSecret,omitempty"`
}

type adminTestPushRequest struct {
	DeviceID     string                     `json:"deviceId,omitempty"`
	Title        string                     `json:"title,omitempty"`
	Body         string                     `json:"body,omitempty"`
	Subscription *inlineSubscriptionRequest `json:"subscription,omitempty"`
}

type testMessageRequest struct {
	Title string `json:"title,omitempty"`
	Body  string `json:"body,omitempty"`
}

type deliveryAttemptDTO struct {
	DeviceID   string `json:"deviceId,omitempty"`
	ChannelID  string `json:"channelId,omitempty"`
	Channel    string `json:"channel"`
	Delivered  bool   `json:"delivered"`
	Expired    bool   `json:"expired,omitempty"`
	StatusCode int    `json:"statusCode,omitempty"`
	LatencyMs  int64  `json:"latencyMs,omitempty"`
	ErrorText  string `json:"errorText,omitempty"`
}

type createIMChannelRequest struct {
	Name       string   `json:"name"`
	Provider   string   `json:"provider"`
	WebhookURL string   `json:"webhookUrl"`
	Secret     string   `json:"secret,omitempty"`
	SpaceID    string   `json:"spaceId,omitempty"`
	Events     []string `json:"events,omitempty"`
	Enabled    *bool    `json:"enabled,omitempty"`
}

type updateIMChannelRequest struct {
	Name       *string   `json:"name,omitempty"`
	Provider   *string   `json:"provider,omitempty"`
	WebhookURL *string   `json:"webhookUrl,omitempty"`
	Secret     *string   `json:"secret,omitempty"`
	SpaceID    *string   `json:"spaceId,omitempty"`
	Events     *[]string `json:"events,omitempty"`
	Enabled    *bool     `json:"enabled,omitempty"`
}

type imChannelDTO struct {
	ChannelID  string   `json:"channelId"`
	Name       string   `json:"name"`
	Provider   string   `json:"provider"`
	WebhookURL string   `json:"webhookUrl"`
	HasSecret  bool     `json:"hasSecret"`
	SpaceID    string   `json:"spaceId,omitempty"`
	Events     []string `json:"events"`
	Enabled    bool     `json:"enabled"`
	LastStatus string   `json:"lastStatus,omitempty"`
	LastError  string   `json:"lastError,omitempty"`
	LastSentAt *string  `json:"lastSentAt,omitempty"`
	CreatedAt  string   `json:"createdAt"`
	UpdatedAt  string   `json:"updatedAt"`
}

func toIMChannelDTO(ch api.IMChannel) imChannelDTO {
	evts := ch.Events
	if evts == nil {
		evts = []string{}
	}
	return imChannelDTO{
		ChannelID:  ch.ChannelID,
		Name:       ch.Name,
		Provider:   ch.Provider,
		WebhookURL: ch.WebhookURL,
		HasSecret:  ch.HasSecret,
		SpaceID:    ch.SpaceID,
		Events:     evts,
		Enabled:    ch.Enabled,
		LastStatus: ch.LastStatus,
		LastError:  ch.LastError,
		LastSentAt: fmtOptTime(ch.LastSentAt),
		CreatedAt:  fmtTime(ch.CreatedAt),
		UpdatedAt:  fmtTime(ch.UpdatedAt),
	}
}

func toDeliveryAttemptDTO(att api.DeliveryAttempt) deliveryAttemptDTO {
	return deliveryAttemptDTO{
		DeviceID:   att.DeviceID,
		ChannelID:  att.ChannelID,
		Channel:    att.Channel,
		Delivered:  att.Delivered,
		Expired:    att.Expired,
		StatusCode: att.StatusCode,
		LatencyMs:  att.LatencyMs,
		ErrorText:  att.ErrorText,
	}
}

func prefsPayload(pref api.Preferences) map[string]any {
	return map[string]any{
		"inAppEnabled":       pref.InAppEnabled,
		"emailEnabled":       pref.EmailEnabled,
		"pushEnabled":        pref.PushEnabled,
		"mutedKinds":         pref.MutedKinds,
		"quietHoursEnabled":  pref.QuietHoursEnabled,
		"quietHoursStart":    pref.QuietHoursStart,
		"quietHoursEnd":      pref.QuietHoursEnd,
		"quietHoursTimezone": pref.QuietHoursTimezone,
		"digestMode":         pref.DigestMode,
		"digestHour":         pref.DigestHour,
		"updatedAt":          fmtTime(pref.UpdatedAt),
	}
}

func (h Handlers) decodeOptional(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.Body == nil || r.ContentLength == 0 {
		return true
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		h.writeErr(w, r, http.StatusBadRequest, "notifications.invalid_input")
		return false
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return true
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	return h.Responder.Decode(w, r, dst)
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
	case errors.Is(err, api.ErrLimitReached):
		h.writeErr(w, r, http.StatusConflict, "notifications.im_limit_reached")
	case errors.Is(err, api.ErrPushNotConfigured):
		h.writeErr(w, r, http.StatusServiceUnavailable, "notifications.push_not_configured")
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
	h.Responder.OK(w, r, prefsPayload(pref))
}

func (h Handlers) updatePreferences(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var req prefsRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	cur, curErr := h.Store.GetPreferences(r.Context(), p.AccountID)
	if curErr != nil {
		h.mapErr(w, r, curErr)
		return
	}
	next := api.Preferences{
		AccountID:          p.AccountID,
		InAppEnabled:       req.InAppEnabled,
		EmailEnabled:       req.EmailEnabled,
		PushEnabled:        req.PushEnabled,
		MutedKinds:         req.MutedKinds,
		QuietHoursEnabled:  cur.QuietHoursEnabled,
		QuietHoursStart:    cur.QuietHoursStart,
		QuietHoursEnd:      cur.QuietHoursEnd,
		QuietHoursTimezone: cur.QuietHoursTimezone,
		DigestMode:         cur.DigestMode,
		DigestHour:         cur.DigestHour,
	}
	if req.QuietHoursEnabled != nil {
		next.QuietHoursEnabled = *req.QuietHoursEnabled
	}
	if req.QuietHoursStart != nil {
		next.QuietHoursStart = *req.QuietHoursStart
	}
	if req.QuietHoursEnd != nil {
		next.QuietHoursEnd = *req.QuietHoursEnd
	}
	if req.QuietHoursTimezone != nil {
		next.QuietHoursTimezone = *req.QuietHoursTimezone
	}
	if req.DigestMode != nil {
		next.DigestMode = *req.DigestMode
	}
	if req.DigestHour != nil {
		next.DigestHour = *req.DigestHour
	}
	updated, err := h.Store.UpdatePreferences(r.Context(), next)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, prefsPayload(updated))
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

func (h Handlers) testMyPushDevice(w http.ResponseWriter, r *http.Request, p access.Principal) {
	deviceID := strings.TrimSpace(r.PathValue("deviceId"))
	if deviceID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "notifications.invalid_input")
		return
	}
	var req testMessageRequest
	if !h.decodeOptional(w, r, &req) {
		return
	}
	attempts, err := h.Store.TestPush(r.Context(), api.TestPushInput{
		AccountID: p.AccountID,
		DeviceID:  deviceID,
		Title:     req.Title,
		Body:      req.Body,
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	if len(attempts) == 0 {
		h.writeErr(w, r, http.StatusNotFound, "notifications.not_found")
		return
	}
	h.Responder.OK(w, r, toDeliveryAttemptDTO(attempts[0]))
}

func (h Handlers) getWebPushKey(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	pushCfg := cfgpkg.LoadPush(r.Context(), h.RuntimeCfg)
	h.Responder.OK(w, r, map[string]any{
		"configured":     pushCfg.VAPIDPublicKey != "",
		"vapidPublicKey": pushCfg.VAPIDPublicKey,
	})
}

func (h Handlers) getAdminStatus(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	notifCfg := cfgpkg.Load(r.Context(), h.RuntimeCfg)
	pushCfg := cfgpkg.LoadPush(r.Context(), h.RuntimeCfg)
	summary, err := h.Store.GetStatusSummary(r.Context())
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, map[string]any{
		"vapidConfigured":           pushCfg.VAPIDPublicKey != "" && pushCfg.VAPIDPrivateKey != "",
		"vapidPublicKey":            pushCfg.VAPIDPublicKey,
		"fcmConfigured":             pushCfg.FCMProjectID != "" && pushCfg.FCMServiceAccountJSON != "",
		"apnsConfigured":            pushCfg.APNsKeyID != "" && pushCfg.APNsTeamID != "" && pushCfg.APNsBundleID != "" && pushCfg.APNsAuthKeyP8 != "",
		"apnsProduction":            pushCfg.APNsProduction,
		"mobileGatewayConfigured":   pushCfg.MobileGatewayURL != "",
		"inAppEnabled":              notifCfg.InAppEnabled,
		"emailEnabled":              notifCfg.EmailEnabled,
		"pushEnabled":               notifCfg.PushEnabled,
		"imEnabled":                 notifCfg.IMEnabled,
		"imChannelCount":            summary.IMChannelCount,
		"imEnabledChannelCount":     summary.IMEnabledCount,
		"activePushDeviceCount":     summary.ActivePushDevices,
		"digestPendingCount":        summary.DigestPendingCount,
		"digestIntervalMinutes":     notifCfg.DigestIntervalMinutes,
		"defaultQuietHoursTimezone": notifCfg.DefaultQuietHoursTimezone,
		"retentionDays":             notifCfg.RetentionDays,
		"maxPerUser":                notifCfg.MaxPerUser,
		"maxImChannels":             notifCfg.MaxIMChannels,
	})
}

func (h Handlers) generateVAPIDKeys(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	var req generateVAPIDRequest
	if !h.decodeOptional(w, r, &req) {
		return
	}
	privateKey, publicKey, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "notifications.unavailable")
		return
	}
	subject := strings.TrimSpace(req.Subject)
	applied := false
	if req.Apply {
		if h.ConfigStore == nil {
			h.writeErr(w, r, http.StatusServiceUnavailable, "notifications.config_write_unavailable")
			return
		}
		values := map[string]any{}
		reader := runtimecfg.Reader(h.ConfigStore)
		if reader == nil {
			reader = h.RuntimeCfg
		}
		if reader != nil {
			if raw, _, found, rErr := reader.GetRaw(r.Context(), cfgpkg.PushNamespace); rErr == nil && found && len(raw) > 0 {
				if uErr := json.Unmarshal(raw, &values); uErr != nil || values == nil {
					values = map[string]any{}
				}
			}
		}
		values["vapidPublicKey"] = publicKey
		values["vapidPrivateKey"] = privateKey
		if subject != "" {
			values["vapidSubject"] = subject
		}
		if err := putRuntimeConfigNamespace(r.Context(), h.ConfigStore, cfgpkg.PushNamespace, values, p.AccountID, "Generated VAPID keypair"); err != nil {
			if errors.Is(err, errConfigWriteUnsupported) {
				h.writeErr(w, r, http.StatusServiceUnavailable, "notifications.config_write_unavailable")
				return
			}
			h.writeErr(w, r, http.StatusServiceUnavailable, "notifications.unavailable")
			return
		}
		applied = true
	}
	h.Responder.OK(w, r, map[string]any{
		"vapidPublicKey":  publicKey,
		"vapidPrivateKey": privateKey,
		"vapidSubject":    subject,
		"applied":         applied,
	})
}

func (h Handlers) adminTestPush(w http.ResponseWriter, r *http.Request, p access.Principal) {
	var req adminTestPushRequest
	if !h.decodeOptional(w, r, &req) {
		return
	}
	in := api.TestPushInput{
		AccountID: p.AccountID,
		DeviceID:  req.DeviceID,
		Title:     req.Title,
		Body:      req.Body,
	}
	if req.Subscription != nil {
		in.Subscription = &push.DeviceSubscription{
			Channel:    req.Subscription.Channel,
			Platform:   req.Subscription.Platform,
			Endpoint:   req.Subscription.Endpoint,
			P256DH:     req.Subscription.P256DH,
			AuthSecret: req.Subscription.AuthSecret,
		}
	}
	attempts, err := h.Store.TestPush(r.Context(), in)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	dtos := make([]deliveryAttemptDTO, 0, len(attempts))
	var delivered, failed int
	for _, att := range attempts {
		if att.Delivered {
			delivered++
		} else {
			failed++
		}
		dtos = append(dtos, toDeliveryAttemptDTO(att))
	}
	h.Responder.OK(w, r, map[string]any{
		"attempted": len(dtos),
		"delivered": delivered,
		"failed":    failed,
		"results":   dtos,
	})
}

func (h Handlers) listIMChannels(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	spaceID := strings.TrimSpace(r.URL.Query().Get("spaceId"))
	items, err := h.Store.ListIMChannels(r.Context(), spaceID)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	dtos := make([]imChannelDTO, 0, len(items))
	for _, it := range items {
		dtos = append(dtos, toIMChannelDTO(it))
	}
	h.Responder.OK(w, r, map[string]any{"items": dtos})
}

func (h Handlers) createIMChannel(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	var req createIMChannelRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	ch, err := h.Store.CreateIMChannel(r.Context(), api.CreateIMChannelInput{
		Name:       req.Name,
		Provider:   req.Provider,
		WebhookURL: req.WebhookURL,
		Secret:     req.Secret,
		SpaceID:    req.SpaceID,
		Events:     req.Events,
		Enabled:    req.Enabled,
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.Created(w, r, toIMChannelDTO(ch))
}

func (h Handlers) updateIMChannel(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	channelID := strings.TrimSpace(r.PathValue("channelId"))
	if channelID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "notifications.invalid_input")
		return
	}
	var req updateIMChannelRequest
	if !h.Responder.Decode(w, r, &req) {
		return
	}
	ch, err := h.Store.UpdateIMChannel(r.Context(), api.UpdateIMChannelInput{
		ChannelID:  channelID,
		Name:       req.Name,
		Provider:   req.Provider,
		WebhookURL: req.WebhookURL,
		Secret:     req.Secret,
		SpaceID:    req.SpaceID,
		Events:     req.Events,
		Enabled:    req.Enabled,
	})
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toIMChannelDTO(ch))
}

func (h Handlers) deleteIMChannel(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	channelID := strings.TrimSpace(r.PathValue("channelId"))
	if channelID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "notifications.invalid_input")
		return
	}
	if err := h.Store.DeleteIMChannel(r.Context(), channelID); err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.NoContent(w, r)
}

func (h Handlers) testIMChannel(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	channelID := strings.TrimSpace(r.PathValue("channelId"))
	if channelID == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "notifications.invalid_input")
		return
	}
	var req testMessageRequest
	if !h.decodeOptional(w, r, &req) {
		return
	}
	att, err := h.Store.TestIMChannel(r.Context(), channelID, req.Title, req.Body)
	if err != nil {
		h.mapErr(w, r, err)
		return
	}
	h.Responder.OK(w, r, toDeliveryAttemptDTO(att))
}

var errConfigWriteUnsupported = errors.New("runtime config store does not expose PutNamespace")

func putRuntimeConfigNamespace(ctx context.Context, store RuntimeConfigStore, namespace string, values map[string]any, actorAccountID, changeNote string) error {
	if store == nil {
		return errConfigWriteUnsupported
	}
	if narrow, ok := store.(interface {
		PutNamespaceValues(ctx context.Context, namespace string, values map[string]any, actorAccountID, changeNote string) error
	}); ok {
		return narrow.PutNamespaceValues(ctx, namespace, values, actorAccountID, changeNote)
	}
	if direct, ok := store.(interface {
		PutNamespace(ctx context.Context, namespace string, values map[string]any, actorAccountID, changeNote string) error
	}); ok {
		return direct.PutNamespace(ctx, namespace, values, actorAccountID, changeNote)
	}
	// Invoke domains/site/runtimeconfig's PutNamespace(ctx, ns, values, actor, note) (NamespaceRecord, error)
	// structurally without importing the sibling domain leaf.
	rv := reflect.ValueOf(store)
	if !rv.IsValid() {
		return errConfigWriteUnsupported
	}
	method := rv.MethodByName("PutNamespace")
	if !method.IsValid() {
		return errConfigWriteUnsupported
	}
	mt := method.Type()
	errType := reflect.TypeOf((*error)(nil)).Elem()
	if mt.NumIn() != 5 || mt.NumOut() != 2 || !mt.Out(1).Implements(errType) {
		return errConfigWriteUnsupported
	}
	out := method.Call([]reflect.Value{
		reflect.ValueOf(ctx),
		reflect.ValueOf(namespace),
		reflect.ValueOf(values),
		reflect.ValueOf(actorAccountID),
		reflect.ValueOf(changeNote),
	})
	if !out[1].IsNil() {
		if callErr, ok := out[1].Interface().(error); ok {
			return callErr
		}
	}
	return nil
}
