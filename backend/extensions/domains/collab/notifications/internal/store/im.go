package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/push"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/internal/templates"
)

type imChannelDoc struct {
	ChannelID       string   `ds:"channelId"`
	Name            string   `ds:"name"`
	Provider        string   `ds:"provider"`
	WebhookURL      string   `ds:"webhookUrl"`
	SecretEncrypted string   `ds:"secretEncrypted,omitempty"`
	SpaceID         string   `ds:"spaceId,omitempty"`
	Events          []string `ds:"events"`
	Enabled         bool     `ds:"enabled"`
	LastStatus      string   `ds:"lastStatus,omitempty"`
	LastError       string   `ds:"lastError,omitempty"`
	LastSentAt      *int64   `ds:"lastSentAt,omitempty"`
	CreatedAt       int64    `ds:"createdAt"`
	UpdatedAt       int64    `ds:"updatedAt"`
}

type deliverIMJobPayload struct {
	ChannelID      string `json:"channelId"`
	NotificationID string `json:"notificationId,omitempty"`
	Kind           string `json:"kind"`
	Title          string `json:"title"`
	Body           string `json:"body"`
	SpaceID        string `json:"spaceId,omitempty"`
	NodeID         string `json:"nodeId,omitempty"`
	ResourceID     string `json:"resourceId,omitempty"`
	ActorAccountID string `json:"actorAccountId,omitempty"`
}

func imSecretAAD(channelID string) []byte {
	return []byte("notifications:im:" + channelID)
}

func (s *Store) sealIMSecret(channelID, plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	if s != nil && s.cipher != nil && s.cipher.Enabled() {
		return s.cipher.Encrypt([]byte(plain), imSecretAAD(channelID))
	}
	return plain, nil
}

func (s *Store) openIMSecret(channelID, stored string) (string, error) {
	if stored == "" {
		return "", nil
	}
	if !strings.HasPrefix(stored, secrets.EnvelopePrefix) {
		return stored, nil
	}
	if s == nil || s.cipher == nil {
		return "", secrets.ErrCipherDisabled
	}
	plain, err := s.cipher.Decrypt(stored, imSecretAAD(channelID))
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// RotateEnvelopes re-wraps all enterprise IM bot signing secrets under the active KEK.
func (s *Store) RotateEnvelopes(ctx context.Context) (secrets.RotationResult, error) {
	res := secrets.RotationResult{Target: "notifications-im"}
	if s == nil || s.cipher == nil || !s.cipher.Enabled() {
		return res, secrets.ErrCipherDisabled
	}
	st, err := s.ds()
	if err != nil {
		res.Error = "store_unavailable"
		return res, err
	}
	rows, err := datastore.FindAll[imChannelDoc](ctx, st.Collection(colIMChannels), datastore.All(), datastore.WithPrimaryRead())
	if err != nil {
		res.Error = "load_failed"
		return res, err
	}
	for _, row := range rows {
		res.Scanned++
		if row.SecretEncrypted == "" {
			continue
		}
		nextSecret, changed, rErr := s.cipher.Rewrap(row.SecretEncrypted, imSecretAAD(row.ChannelID))
		if rErr != nil {
			res.Failed++
			continue
		}
		if !changed {
			continue
		}
		// rtt-guard:bounded operator-triggered key rotation over configured IM channels (max 500)
		if _, uErr := st.Collection(colIMChannels).UpdateOne(
			ctx,
			datastore.Eq("channelId", row.ChannelID),
			datastore.NewUpdate().Set("secretEncrypted", nextSecret),
		); uErr != nil {
			res.Failed++
			continue
		}
		res.Rotated++
	}
	return res, nil
}

func normalizeIMProvider(raw string) (string, bool) {
	p := strings.ToLower(strings.TrimSpace(raw))
	switch p {
	case push.IMProviderFeishu, push.IMProviderDingTalk, push.IMProviderWeCom, push.IMProviderSlack, push.IMProviderTeams:
		return p, true
	default:
		return "", false
	}
}

func validateWebhookURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return "", api.ErrInvalidInput
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		return "", api.ErrInvalidInput
	}
	return u.String(), nil
}

func normalizeIMEvents(events []string) []string {
	seen := make(map[string]struct{}, len(events))
	out := make([]string, 0, len(events))
	for _, e := range events {
		v := strings.TrimSpace(e)
		if v == "" {
			continue
		}
		if _, dup := seen[v]; dup {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	if len(out) == 0 {
		return []string{"*"}
	}
	return out
}

func matchesIMEvent(patterns []string, kind string) bool {
	k := strings.TrimSpace(kind)
	for _, p := range patterns {
		if p == "*" || p == k {
			return true
		}
		if strings.HasSuffix(p, ".*") {
			prefix := strings.TrimSuffix(p, "*")
			if strings.HasPrefix(k, prefix) {
				return true
			}
		} else if strings.HasSuffix(p, "*") {
			prefix := strings.TrimSuffix(p, "*")
			if strings.HasPrefix(k, prefix) {
				return true
			}
		}
	}
	return false
}

func (s *Store) ListIMChannels(ctx context.Context, spaceID string) ([]api.IMChannel, error) {
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	filter := datastore.All()
	if sp := strings.TrimSpace(spaceID); sp != "" {
		filter = datastore.Eq("spaceId", sp)
	}
	docs, err := datastore.FindAll[imChannelDoc](
		ctx,
		st.Collection(colIMChannels),
		filter,
		datastore.WithSort(datastore.SortKey{Field: "createdAt", Desc: true}),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.IMChannel, 0, len(docs))
	for _, d := range docs {
		out = append(out, toIMChannel(d))
	}
	return out, nil
}

func (s *Store) CreateIMChannel(ctx context.Context, in api.CreateIMChannelInput) (api.IMChannel, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 120 {
		return api.IMChannel{}, api.ErrInvalidInput
	}
	provider, ok := normalizeIMProvider(in.Provider)
	if !ok {
		return api.IMChannel{}, api.ErrInvalidInput
	}
	webhookURL, err := validateWebhookURL(in.WebhookURL)
	if err != nil {
		return api.IMChannel{}, err
	}
	st, err := s.ds()
	if err != nil {
		return api.IMChannel{}, err
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	count, err := st.Collection(colIMChannels).Count(ctx, datastore.All())
	if err != nil {
		return api.IMChannel{}, err
	}
	if count >= int64(cfg.MaxIMChannels) {
		return api.IMChannel{}, api.ErrLimitReached
	}

	channelID := "imch_" + randomHex(10)
	sealedSecret, err := s.sealIMSecret(channelID, strings.TrimSpace(in.Secret))
	if err != nil {
		return api.IMChannel{}, err
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	now := clock.Now(s.clock).UnixMilli()
	doc := imChannelDoc{
		ChannelID:       channelID,
		Name:            name,
		Provider:        provider,
		WebhookURL:      webhookURL,
		SecretEncrypted: sealedSecret,
		SpaceID:         strings.TrimSpace(in.SpaceID),
		Events:          normalizeIMEvents(in.Events),
		Enabled:         enabled,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := st.Collection(colIMChannels).Insert(ctx, doc); err != nil {
		return api.IMChannel{}, err
	}
	return toIMChannel(doc), nil
}

func (s *Store) UpdateIMChannel(ctx context.Context, in api.UpdateIMChannelInput) (api.IMChannel, error) {
	channelID := strings.TrimSpace(in.ChannelID)
	if channelID == "" {
		return api.IMChannel{}, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return api.IMChannel{}, err
	}
	var doc imChannelDoc
	found, err := st.Collection(colIMChannels).FindOne(ctx, datastore.Eq("channelId", channelID), &doc)
	if err != nil {
		return api.IMChannel{}, err
	}
	if !found {
		return api.IMChannel{}, api.ErrNotFound
	}

	upd := datastore.NewUpdate()
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" || utf8.RuneCountInString(name) > 120 {
			return api.IMChannel{}, api.ErrInvalidInput
		}
		doc.Name = name
		upd = upd.Set("name", name)
	}
	if in.Provider != nil {
		provider, ok := normalizeIMProvider(*in.Provider)
		if !ok {
			return api.IMChannel{}, api.ErrInvalidInput
		}
		doc.Provider = provider
		upd = upd.Set("provider", provider)
	}
	if in.WebhookURL != nil {
		webhookURL, vErr := validateWebhookURL(*in.WebhookURL)
		if vErr != nil {
			return api.IMChannel{}, vErr
		}
		doc.WebhookURL = webhookURL
		upd = upd.Set("webhookUrl", webhookURL)
	}
	if in.Secret != nil {
		plain := strings.TrimSpace(*in.Secret)
		if plain == "" {
			doc.SecretEncrypted = ""
			upd = upd.Set("secretEncrypted", "")
		} else {
			sealed, sErr := s.sealIMSecret(channelID, plain)
			if sErr != nil {
				return api.IMChannel{}, sErr
			}
			doc.SecretEncrypted = sealed
			upd = upd.Set("secretEncrypted", sealed)
		}
	}
	if in.SpaceID != nil {
		sp := strings.TrimSpace(*in.SpaceID)
		doc.SpaceID = sp
		upd = upd.Set("spaceId", sp)
	}
	if in.Events != nil {
		evts := normalizeIMEvents(*in.Events)
		doc.Events = evts
		upd = upd.Set("events", evts)
	}
	if in.Enabled != nil {
		doc.Enabled = *in.Enabled
		upd = upd.Set("enabled", *in.Enabled)
	}

	now := clock.Now(s.clock).UnixMilli()
	doc.UpdatedAt = now
	upd = upd.Set("updatedAt", now)
	if _, err := st.Collection(colIMChannels).UpdateOne(ctx, datastore.Eq("channelId", channelID), upd); err != nil {
		return api.IMChannel{}, err
	}
	return toIMChannel(doc), nil
}

func (s *Store) DeleteIMChannel(ctx context.Context, channelID string) error {
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return err
	}
	n, err := st.Collection(colIMChannels).DeleteOne(ctx, datastore.Eq("channelId", channelID))
	if err != nil {
		return err
	}
	if n == 0 {
		return api.ErrNotFound
	}
	return nil
}

func (s *Store) fanoutIM(ctx context.Context, notificationID string, in api.NotifyInput) error {
	st, err := s.ds()
	if err != nil {
		return nil
	}
	filter := datastore.Eq("enabled", true)
	if in.SpaceID != "" {
		filter = datastore.And(
			datastore.Eq("enabled", true),
			datastore.Or(
				datastore.Eq("spaceId", ""),
				datastore.Exists("spaceId", false),
				datastore.Eq("spaceId", in.SpaceID),
			),
		)
	} else {
		filter = datastore.And(
			datastore.Eq("enabled", true),
			datastore.Or(
				datastore.Eq("spaceId", ""),
				datastore.Exists("spaceId", false),
			),
		)
	}
	channels, err := datastore.FindAll[imChannelDoc](ctx, st.Collection(colIMChannels), filter)
	if err != nil {
		return err
	}
	for _, ch := range channels {
		if !matchesIMEvent(ch.Events, in.Kind) {
			continue
		}
		payload, mErr := json.Marshal(deliverIMJobPayload{
			ChannelID:      ch.ChannelID,
			NotificationID: notificationID,
			Kind:           in.Kind,
			Title:          in.Title,
			Body:           in.Body,
			SpaceID:        in.SpaceID,
			NodeID:         in.NodeID,
			ResourceID:     in.ResourceID,
			ActorAccountID: in.ActorAccountID,
		})
		if mErr != nil {
			return mErr
		}
		dedupeKey := "notif.im:" + ch.ChannelID + ":" + notificationID
		if in.ResourceID != "" {
			dedupeKey = "notif.im:" + ch.ChannelID + ":" + in.Kind + ":" + in.ResourceID
		}
		if s.enqueuer != nil {
			if _, enqErr := s.enqueuer.Enqueue(ctx, jobs.Request{
				Queue:       jobs.QueueGeneral,
				Kind:        "notifications.deliver-im",
				DedupeKey:   dedupeKey,
				Payload:     payload,
				MaxAttempts: 3,
			}); enqErr != nil && !errors.Is(enqErr, jobs.ErrDuplicateJob) {
				return enqErr
			}
		} else if delErr := s.DeliverIMJob(ctx, payload); delErr != nil {
			return delErr
		}
	}
	return nil
}

// DeliverIMJob delivers one queued enterprise IM bot card and records status telemetry.
func (s *Store) DeliverIMJob(ctx context.Context, payload []byte) error {
	if s.push == nil {
		return nil
	}
	imSender, ok := s.push.(push.IMDelivery)
	if !ok {
		return nil
	}
	var p deliverIMJobPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	st, err := s.ds()
	if err != nil {
		return err
	}
	var ch imChannelDoc
	found, err := st.Collection(colIMChannels).FindOne(ctx, datastore.Eq("channelId", p.ChannelID), &ch)
	if err != nil {
		return err
	}
	if !found || !ch.Enabled {
		return nil
	}
	secret, decErr := s.openIMSecret(ch.ChannelID, ch.SecretEncrypted)
	if decErr != nil {
		return decErr
	}
	branding := cfgpkg.LoadBranding(ctx, s.runtimeCfg)
	pushCfg := cfgpkg.LoadPush(ctx, s.runtimeCfg)
	actionURL := templates.BuildDeepLink(branding.PublicBaseURL, p.SpaceID, p.NodeID, p.Kind, p.ResourceID)

	actorName := ""
	if p.ActorAccountID != "" {
		if s.accounts != nil {
			if acc, ok, aErr := s.accounts.ByAccountID(ctx, p.ActorAccountID); aErr == nil && ok {
				if acc.Email != "" {
					actorName = acc.Email
				} else if acc.UID > 0 {
					actorName = fmt.Sprintf("User #%d", acc.UID)
				}
			}
		}
		if actorName == "" {
			actorName = "Team Member"
		}
	}
	spaceLabel := branding.SiteName
	if spaceLabel == "" {
		spaceLabel = "Kanri Workspace"
	}

	_, sendErr := imSender.SendIM(ctx, push.IMTarget{
		Provider:             ch.Provider,
		WebhookURL:           ch.WebhookURL,
		Secret:               secret,
		AllowedInternalCIDRs: pushCfg.AllowedInternalCIDRs,
	}, push.IMMessage{
		Title:       p.Title,
		Body:        p.Body,
		Kind:        p.Kind,
		SpaceName:   spaceLabel,
		NodeName:    p.Title,
		ActorName:   actorName,
		ActionLabel: templates.IMActionLabel(p.Kind, branding),
		ActionURL:   actionURL,
		AccentColor: templates.IMAccentColor(p.Kind),
	})

	now := clock.Now(s.clock).UnixMilli()
	status := "ok"
	lastErr := ""
	if sendErr != nil {
		status = "error"
		lastErr = truncateText(sendErr.Error(), 300)
	}
	if _, updErr := st.Collection(colIMChannels).UpdateOne(
		ctx,
		datastore.Eq("channelId", ch.ChannelID),
		datastore.NewUpdate().
			Set("lastStatus", status).
			Set("lastError", lastErr).
			Set("lastSentAt", now).
			Set("updatedAt", now),
	); updErr != nil && sendErr == nil {
		return updErr
	}
	return sendErr
}

// TestIMChannel sends an immediate test card to one enterprise IM bot channel.
func (s *Store) TestIMChannel(ctx context.Context, channelID, title, body string) (api.DeliveryAttempt, error) {
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return api.DeliveryAttempt{}, api.ErrInvalidInput
	}
	if s.push == nil {
		return api.DeliveryAttempt{}, api.ErrPushNotConfigured
	}
	imSender, ok := s.push.(push.IMDelivery)
	if !ok {
		return api.DeliveryAttempt{}, api.ErrPushNotConfigured
	}
	st, err := s.ds()
	if err != nil {
		return api.DeliveryAttempt{}, err
	}
	var ch imChannelDoc
	found, err := st.Collection(colIMChannels).FindOne(ctx, datastore.Eq("channelId", channelID), &ch)
	if err != nil {
		return api.DeliveryAttempt{}, err
	}
	if !found {
		return api.DeliveryAttempt{}, api.ErrNotFound
	}
	secret, decErr := s.openIMSecret(ch.ChannelID, ch.SecretEncrypted)
	if decErr != nil {
		return api.DeliveryAttempt{}, decErr
	}

	branding := cfgpkg.LoadBranding(ctx, s.runtimeCfg)
	pushCfg := cfgpkg.LoadPush(ctx, s.runtimeCfg)
	defTitle, defBody := templates.TestIMCopy(branding)
	if strings.TrimSpace(title) == "" {
		title = defTitle
	}
	if strings.TrimSpace(body) == "" {
		body = defBody
	}
	actionURL := templates.BuildDeepLink(branding.PublicBaseURL, ch.SpaceID, "", "notifications.im-test", "")

	res, sendErr := imSender.SendIM(ctx, push.IMTarget{
		Provider:             ch.Provider,
		WebhookURL:           ch.WebhookURL,
		Secret:               secret,
		AllowedInternalCIDRs: pushCfg.AllowedInternalCIDRs,
	}, push.IMMessage{
		Title:       strings.TrimSpace(title),
		Body:        strings.TrimSpace(body),
		Kind:        "notifications.im-test",
		ActionLabel: templates.IMActionLabel("notifications.im-test", branding),
		ActionURL:   actionURL,
		AccentColor: "blue",
	})

	now := clock.Now(s.clock).UnixMilli()
	status := "ok"
	lastErr := ""
	if sendErr != nil {
		status = "error"
		lastErr = truncateText(sendErr.Error(), 300)
	}
	if _, updErr := st.Collection(colIMChannels).UpdateOne(
		ctx,
		datastore.Eq("channelId", ch.ChannelID),
		datastore.NewUpdate().
			Set("lastStatus", status).
			Set("lastError", lastErr).
			Set("lastSentAt", now).
			Set("updatedAt", now),
	); updErr != nil {
		// Best-effort status telemetry update during admin channel test.
		_ = updErr
	}

	att := api.DeliveryAttempt{
		ChannelID:  ch.ChannelID,
		Channel:    res.ChannelUsed,
		Delivered:  sendErr == nil && res.Delivered,
		StatusCode: res.StatusCode,
		LatencyMs:  res.LatencyMs,
		ErrorText:  lastErr,
	}
	if att.Channel == "" {
		att.Channel = "im:" + ch.Provider
	}
	return att, nil
}

func toIMChannel(d imChannelDoc) api.IMChannel {
	evts := d.Events
	if evts == nil {
		evts = []string{}
	}
	return api.IMChannel{
		ChannelID:  d.ChannelID,
		Name:       d.Name,
		Provider:   d.Provider,
		WebhookURL: d.WebhookURL,
		HasSecret:  d.SecretEncrypted != "",
		SpaceID:    d.SpaceID,
		Events:     evts,
		Enabled:    d.Enabled,
		LastStatus: d.LastStatus,
		LastError:  d.LastError,
		LastSentAt: d.LastSentAt,
		CreatedAt:  d.CreatedAt,
		UpdatedAt:  d.UpdatedAt,
	}
}
