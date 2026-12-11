package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/push"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/internal/templates"
)

const (
	OwnerID          = "domains.notifications"
	colNotifications = "user_notifications"
	colPrefs         = "user_notification_prefs"
	colPushDevices   = "user_push_devices"
	colDigestQueue   = "notification_digest_queue"
	colIMChannels    = "notification_im_channels"

	defaultQuietStart = "22:00"
	defaultQuietEnd   = "08:00"
	defaultDigestHour = 9
)

// Structural cross-leaf ports (unnamed struct aliases, zero cross-leaf Go imports).

type MailMessage = struct {
	Recipient string
	Subject   string
	Text      string
	HTML      string
}

type MailDeliveryResult = struct {
	Stage string
}

type MailDelivery interface {
	Deliver(ctx context.Context, msg MailMessage) (MailDeliveryResult, error)
}

type AccountSummary = struct {
	AccountID string
	UID       int64
	Email     string
	Roles     []string
	CreatedAt int64
}

type AccountDirectory interface {
	ByAccountID(ctx context.Context, accountID string) (AccountSummary, bool, error)
}

// UserPreferences structurally matches domains/identity/profiles/api.UserPreferences.
type UserPreferences = struct {
	Locale          string
	Timezone        string
	ThemeType       string
	ReducedMotion   bool
	DefaultViewMode string
	EditorMode      string
}

// UserPrefsReader structurally matches "profiles.preferences@1" with zero cross-leaf imports.
type UserPrefsReader interface {
	PreferencesByAccountID(ctx context.Context, accountID string) (UserPreferences, bool, error)
}

type notifDoc struct {
	NotificationID     string `ds:"notificationId"`
	RecipientAccountID string `ds:"recipientAccountId"`
	Kind               string `ds:"kind"`
	Title              string `ds:"title"`
	Body               string `ds:"body"`
	SpaceID            string `ds:"spaceId,omitempty"`
	NodeID             string `ds:"nodeId,omitempty"`
	ResourceID         string `ds:"resourceId,omitempty"`
	ActorAccountID     string `ds:"actorAccountId,omitempty"`
	ReadAt             *int64 `ds:"readAt,omitempty"`
	CreatedAt          int64  `ds:"createdAt"`
}

type prefDoc struct {
	AccountID          string   `ds:"accountId"`
	InAppEnabled       bool     `ds:"inAppEnabled"`
	EmailEnabled       bool     `ds:"emailEnabled"`
	PushEnabled        bool     `ds:"pushEnabled"`
	MutedKinds         []string `ds:"mutedKinds,omitempty"`
	QuietHoursEnabled  bool     `ds:"quietHoursEnabled"`
	QuietHoursStart    string   `ds:"quietHoursStart,omitempty"`
	QuietHoursEnd      string   `ds:"quietHoursEnd,omitempty"`
	QuietHoursTimezone string   `ds:"quietHoursTimezone,omitempty"`
	DigestMode         string   `ds:"digestMode,omitempty"`
	DigestHour         int      `ds:"digestHour"`
	UpdatedAt          int64    `ds:"updatedAt"`
}

type deviceDoc struct {
	DeviceID   string `ds:"deviceId"`
	AccountID  string `ds:"accountId"`
	Channel    string `ds:"channel"`
	Platform   string `ds:"platform"`
	Label      string `ds:"label,omitempty"`
	Endpoint   string `ds:"endpoint"`
	P256DH     string `ds:"p256dh,omitempty"`
	AuthSecret string `ds:"authSecret,omitempty"`
	CreatedAt  int64  `ds:"createdAt"`
	LastUsedAt int64  `ds:"lastUsedAt"`
}

type digestQueueDoc struct {
	EntryID            string `ds:"entryId"`
	RecipientAccountID string `ds:"recipientAccountId"`
	NotificationID     string `ds:"notificationId"`
	Kind               string `ds:"kind"`
	Title              string `ds:"title"`
	Body               string `ds:"body"`
	SpaceID            string `ds:"spaceId,omitempty"`
	NodeID             string `ds:"nodeId,omitempty"`
	ResourceID         string `ds:"resourceId,omitempty"`
	ActorAccountID     string `ds:"actorAccountId,omitempty"`
	CreatedAt          int64  `ds:"createdAt"`
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "collab",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colNotifications, colPrefs, colPushDevices, colDigestQueue, colIMChannels},
		Order:       52,
	}.WithSchemas(Schemas(), nil)
}

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colNotifications,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_notification_id", Keys: []datastore.IndexKey{{Field: "notificationId"}}, Unique: true},
				{Name: "idx_notif_recipient_created", Keys: []datastore.IndexKey{{Field: "recipientAccountId"}, {Field: "createdAt", Desc: true}}},
				{Name: "idx_notif_created", Keys: []datastore.IndexKey{{Field: "createdAt"}}},
			},
		},
		{
			Collection: colPrefs,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_notif_pref_account", Keys: []datastore.IndexKey{{Field: "accountId"}}, Unique: true},
			},
		},
		{
			Collection: colPushDevices,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_push_device_id", Keys: []datastore.IndexKey{{Field: "deviceId"}}, Unique: true},
				{Name: "idx_push_account", Keys: []datastore.IndexKey{{Field: "accountId"}}},
				{Name: "uniq_push_account_endpoint", Keys: []datastore.IndexKey{{Field: "accountId"}, {Field: "endpoint"}}, Unique: true},
			},
		},
		{
			Collection: colDigestQueue,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_digest_entry_id", Keys: []datastore.IndexKey{{Field: "entryId"}}, Unique: true},
				{Name: "idx_digest_recipient_created", Keys: []datastore.IndexKey{{Field: "recipientAccountId"}, {Field: "createdAt"}}},
			},
		},
		{
			Collection: colIMChannels,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_im_channel_id", Keys: []datastore.IndexKey{{Field: "channelId"}}, Unique: true},
				{Name: "idx_im_channel_space_enabled", Keys: []datastore.IndexKey{{Field: "spaceId"}, {Field: "enabled"}}},
			},
		},
	}
}

type Deps struct {
	Handle     datastore.Handle
	Realtime   realtime.Publisher
	Mail       MailDelivery
	Push       push.Delivery
	Accounts   AccountDirectory
	UserPrefs  UserPrefsReader
	Enqueuer   jobs.Enqueuer
	RuntimeCfg runtimecfg.Reader
	Cipher     secrets.EnvelopeCipher
	Clock      clock.Source
}

type Store struct {
	handle     datastore.Handle
	realtime   realtime.Publisher
	mail       MailDelivery
	push       push.Delivery
	accounts   AccountDirectory
	userPrefs  UserPrefsReader
	enqueuer   jobs.Enqueuer
	runtimeCfg runtimecfg.Reader
	cipher     secrets.EnvelopeCipher
	clock      clock.Source
}

func New(d Deps) *Store {
	return &Store{
		handle:     d.Handle,
		realtime:   d.Realtime,
		mail:       d.Mail,
		push:       d.Push,
		accounts:   d.Accounts,
		userPrefs:  d.UserPrefs,
		enqueuer:   d.Enqueuer,
		runtimeCfg: d.RuntimeCfg,
		cipher:     d.Cipher,
		clock:      d.Clock,
	}
}

func (s *Store) ds() (datastore.Store, error) {
	if s == nil || s.handle == nil {
		return nil, api.ErrUnavailable
	}
	st, err := s.handle.Store()
	if err != nil {
		return nil, api.ErrUnavailable
	}
	return st, nil
}

type deliveryJobPayload struct {
	RecipientAccountID string `json:"recipientAccountId"`
	NotificationID     string `json:"notificationId"`
	Kind               string `json:"kind"`
	Title              string `json:"title"`
	Body               string `json:"body"`
	SpaceID            string `json:"spaceId,omitempty"`
	NodeID             string `json:"nodeId,omitempty"`
	ResourceID         string `json:"resourceId,omitempty"`
	ActorAccountID     string `json:"actorAccountId,omitempty"`
	CreatedAt          int64  `json:"createdAt,omitempty"`
}

type pushDeliveryCheckpoint struct {
	DeliveredDeviceIDs []string `json:"deliveredDeviceIds,omitempty"`
}

func (s *Store) Dispatch(ctx context.Context, in api.NotifyInput) error {
	recipient := strings.TrimSpace(in.RecipientAccountID)
	if recipient == "" {
		return nil
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	pref, prefErr := s.GetPreferences(ctx, recipient)
	if prefErr != nil {
		pref = defaultPreferences(recipient)
	}
	if slices.Contains(pref.MutedKinds, in.Kind) {
		return nil
	}
	nowTime := clock.Now(s.clock).UTC()
	now := nowTime.UnixMilli()
	nid := "ntf_" + randomHex(12)

	kind := strings.TrimSpace(in.Kind)
	title := strings.TrimSpace(in.Title)
	body := strings.TrimSpace(in.Body)
	spaceID := strings.TrimSpace(in.SpaceID)
	nodeID := strings.TrimSpace(in.NodeID)
	resourceID := strings.TrimSpace(in.ResourceID)
	actorID := strings.TrimSpace(in.ActorAccountID)

	if cfg.InAppEnabled && pref.InAppEnabled {
		if st, err := s.ds(); err == nil {
			doc := notifDoc{
				NotificationID:     nid,
				RecipientAccountID: recipient,
				Kind:               kind,
				Title:              title,
				Body:               body,
				SpaceID:            spaceID,
				NodeID:             nodeID,
				ResourceID:         resourceID,
				ActorAccountID:     actorID,
				CreatedAt:          now,
			}
			if insErr := st.Collection(colNotifications).Insert(ctx, doc); insErr == nil && s.realtime != nil {
				if raw, mErr := json.Marshal(map[string]any{
					"notificationId": doc.NotificationID,
					"kind":           doc.Kind,
					"title":          doc.Title,
					"body":           doc.Body,
					"spaceId":        doc.SpaceID,
					"nodeId":         doc.NodeID,
					"resourceId":     doc.ResourceID,
					"createdAt":      doc.CreatedAt,
				}); mErr == nil {
					if pubErr := realtime.PublishUser(ctx, s.realtime, recipient, "notification.created", raw); pubErr != nil {
						// Best-effort realtime notification; durable notification record is already persisted.
						_ = pubErr
					}
				}
			}
		}
	}

	_, profileTZ := s.resolveUserLocaleAndTimezone(ctx, recipient)
	inQuiet := isInQuietHours(nowTime, pref, profileTZ, cfg.DefaultQuietHoursTimezone)

	jobData, mErr := json.Marshal(deliveryJobPayload{
		RecipientAccountID: recipient,
		NotificationID:     nid,
		Kind:               kind,
		Title:              title,
		Body:               body,
		SpaceID:            spaceID,
		NodeID:             nodeID,
		ResourceID:         resourceID,
		ActorAccountID:     actorID,
		CreatedAt:          now,
	})
	if mErr != nil {
		return mErr
	}

	if cfg.EmailEnabled && pref.EmailEnabled && s.mail != nil && pref.DigestMode != api.DigestModeOff {
		if inQuiet || pref.DigestMode == api.DigestModeHourly || pref.DigestMode == api.DigestModeDaily {
			if st, err := s.ds(); err == nil {
				qDoc := digestQueueDoc{
					EntryID:            "dgst_" + randomHex(12),
					RecipientAccountID: recipient,
					NotificationID:     nid,
					Kind:               kind,
					Title:              title,
					Body:               body,
					SpaceID:            spaceID,
					NodeID:             nodeID,
					ResourceID:         resourceID,
					ActorAccountID:     actorID,
					CreatedAt:          now,
				}
				if qErr := st.Collection(colDigestQueue).Insert(ctx, qDoc); qErr != nil {
					return qErr
				}
			}
		} else if s.enqueuer != nil {
			if _, enqErr := s.enqueuer.Enqueue(ctx, jobs.Request{
				Queue:       jobs.QueueGeneral,
				Kind:        "notifications.deliver-email",
				DedupeKey:   "notif.email:" + nid,
				Payload:     jobData,
				MaxAttempts: 3,
			}); enqErr != nil && !errors.Is(enqErr, jobs.ErrDuplicateJob) {
				return enqErr
			}
		} else if delErr := s.DeliverEmailJob(ctx, jobData); delErr != nil {
			return delErr
		}
	}

	if cfg.PushEnabled && pref.PushEnabled && s.push != nil && !inQuiet {
		if s.enqueuer != nil {
			if _, enqErr := s.enqueuer.Enqueue(ctx, jobs.Request{
				Queue:       jobs.QueueGeneral,
				Kind:        "notifications.deliver-push",
				DedupeKey:   "notif.push:" + nid,
				Payload:     jobData,
				MaxAttempts: 3,
			}); enqErr != nil && !errors.Is(enqErr, jobs.ErrDuplicateJob) {
				return enqErr
			}
		} else if delErr := s.DeliverPushJob(ctx, jobs.JobContext{Payload: jobData}); delErr != nil {
			return delErr
		}
	}

	if cfg.IMEnabled && s.push != nil {
		if _, ok := s.push.(push.IMDelivery); ok {
			if imErr := s.fanoutIM(ctx, nid, api.NotifyInput{
				RecipientAccountID: recipient,
				Kind:               kind,
				Title:              title,
				Body:               body,
				SpaceID:            spaceID,
				NodeID:             nodeID,
				ResourceID:         resourceID,
				ActorAccountID:     actorID,
			}); imErr != nil {
				return imErr
			}
		}
	}

	return nil
}

func (s *Store) DeliverEmailJob(ctx context.Context, payload []byte) error {
	if s.mail == nil || s.accounts == nil {
		return nil
	}
	var p deliveryJobPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	acc, found, err := s.accounts.ByAccountID(ctx, p.RecipientAccountID)
	if err != nil {
		return err
	}
	if !found || strings.TrimSpace(acc.Email) == "" {
		return nil
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	branding := cfgpkg.LoadBranding(ctx, s.runtimeCfg)
	userLocale, userTZ := s.resolveUserLocaleAndTimezone(ctx, p.RecipientAccountID)
	if userTZ == "" {
		userTZ = cfg.DefaultQuietHoursTimezone
	}
	createdAt := time.Time{}
	if p.CreatedAt > 0 {
		createdAt = time.UnixMilli(p.CreatedAt).UTC()
	}
	rendered, err := templates.RenderNotification(userLocale, userTZ, branding, templates.NotificationData{
		Kind:       p.Kind,
		Title:      p.Title,
		Body:       p.Body,
		SpaceID:    p.SpaceID,
		NodeID:     p.NodeID,
		ResourceID: p.ResourceID,
		CreatedAt:  createdAt,
	})
	if err != nil {
		return err
	}
	_, err = s.mail.Deliver(ctx, MailMessage{
		Recipient: acc.Email,
		Subject:   rendered.Subject,
		Text:      rendered.Text,
		HTML:      rendered.HTML,
	})
	return err
}

func (s *Store) DeliverPushJob(ctx context.Context, job jobs.JobContext) error {
	if s.push == nil {
		return nil
	}
	var p deliveryJobPayload
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		return err
	}
	devices, err := s.ListPushDevices(ctx, p.RecipientAccountID)
	if err != nil {
		return err
	}
	if len(devices) == 0 {
		return nil
	}

	var cp pushDeliveryCheckpoint
	if len(job.Checkpoint) > 0 {
		if cpErr := json.Unmarshal(job.Checkpoint, &cp); cpErr != nil {
			cp = pushDeliveryCheckpoint{}
		}
	}
	deliveredSet := make(map[string]bool, len(cp.DeliveredDeviceIDs))
	for _, id := range cp.DeliveredDeviceIDs {
		if id != "" {
			deliveredSet[id] = true
		}
	}

	branding := cfgpkg.LoadBranding(ctx, s.runtimeCfg)
	pushURL := templates.BuildPushURL(branding.PublicBaseURL, p.SpaceID, p.NodeID, p.Kind, p.ResourceID)

	var (
		succeededIDs    []string
		expiredIDs      []string
		errs            []error
		checkpointDirty bool
	)

	for _, dev := range devices {
		if deliveredSet[dev.DeviceID] {
			continue
		}
		res, sendErr := s.push.Send(ctx, push.Message{
			Subscription: push.DeviceSubscription{
				Channel:    dev.Channel,
				Platform:   dev.Platform,
				Endpoint:   dev.Endpoint,
				P256DH:     dev.P256DH,
				AuthSecret: dev.AuthSecret,
			},
			Title:      p.Title,
			Body:       p.Body,
			Kind:       p.Kind,
			SpaceID:    p.SpaceID,
			NodeID:     p.NodeID,
			ResourceID: p.ResourceID,
			URL:        pushURL,
		})
		if res.Expired {
			expiredIDs = append(expiredIDs, dev.DeviceID)
			deliveredSet[dev.DeviceID] = true
			checkpointDirty = true
			continue
		}
		if sendErr != nil {
			errs = append(errs, fmt.Errorf("device %s: %w", dev.DeviceID, sendErr))
			continue
		}
		succeededIDs = append(succeededIDs, dev.DeviceID)
		deliveredSet[dev.DeviceID] = true
		checkpointDirty = true
	}

	if len(expiredIDs) > 0 || len(succeededIDs) > 0 {
		st, dsErr := s.ds()
		if dsErr != nil {
			errs = append(errs, dsErr)
		} else {
			if len(expiredIDs) > 0 {
				if _, delErr := st.Collection(colPushDevices).DeleteMany(
					ctx,
					datastore.And(
						datastore.Eq("accountId", p.RecipientAccountID),
						datastore.In("deviceId", expiredIDs...),
					),
				); delErr != nil {
					errs = append(errs, delErr)
				}
			}
			if len(succeededIDs) > 0 {
				now := clock.Now(s.clock).UnixMilli()
				if _, updErr := st.Collection(colPushDevices).UpdateMany(
					ctx,
					datastore.And(
						datastore.Eq("accountId", p.RecipientAccountID),
						datastore.In("deviceId", succeededIDs...),
					),
					datastore.NewUpdate().Set("lastUsedAt", now),
				); updErr != nil {
					errs = append(errs, updErr)
				}
			}
		}
	}

	if len(errs) > 0 {
		if checkpointDirty && job.SaveCheckpoint != nil {
			nextCP := pushDeliveryCheckpoint{
				DeliveredDeviceIDs: slices.Sorted(maps.Keys(deliveredSet)),
			}
			if saveErr := job.SaveCheckpoint(ctx, nextCP); saveErr != nil {
				errs = append(errs, saveErr)
			}
		}
		return errors.Join(errs...)
	}
	return nil
}

// RunCleanupSweep enforces retentionDays and maxPerUser across persisted in-app notifications.
func (s *Store) RunCleanupSweep(ctx context.Context) (api.CleanupSweepReport, error) {
	st, err := s.ds()
	if err != nil {
		return api.CleanupSweepReport{}, err
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	now := clock.Now(s.clock).UTC()
	cutoff := now.Add(-time.Duration(cfg.RetentionDays) * 24 * time.Hour).UnixMilli()

	var report api.CleanupSweepReport
	expiredDeleted, err := st.Collection(colNotifications).DeleteMany(ctx, datastore.Lt("createdAt", cutoff))
	if err != nil {
		return report, err
	}
	report.ExpiredDeleted = expiredDeleted

	buckets, err := datastore.GroupCount(ctx, st, datastore.GroupCountSpec{
		Collection:  colNotifications,
		Filter:      datastore.All(),
		GroupFields: []string{"recipientAccountId"},
	})
	if err != nil {
		return report, err
	}
	maxCap := int64(cfg.MaxPerUser)
	for _, b := range buckets {
		if b.Count <= maxCap {
			continue
		}
		accID := b.Keys["recipientAccountId"]
		if accID == "" {
			continue
		}
		// rtt-guard:bounded cleanup sweep only queries accounts exceeding configured maxPerUser cap
		overflow, findErr := datastore.FindAll[notifDoc](
			ctx,
			st.Collection(colNotifications),
			datastore.Eq("recipientAccountId", accID),
			datastore.WithSort(datastore.SortKey{Field: "createdAt", Desc: true}, datastore.SortKey{Field: "notificationId", Desc: true}),
			datastore.WithSkip(maxCap),
			datastore.WithProjection("notificationId"),
		)
		if findErr != nil {
			return report, findErr
		}
		if len(overflow) == 0 {
			continue
		}
		ids := make([]string, 0, len(overflow))
		for _, row := range overflow {
			if row.NotificationID != "" {
				ids = append(ids, row.NotificationID)
			}
		}
		if len(ids) == 0 {
			continue
		}
		// rtt-guard:bounded one batched delete per overflowing recipient during background sweep
		deleted, delErr := st.Collection(colNotifications).DeleteMany(
			ctx,
			datastore.And(
				datastore.Eq("recipientAccountId", accID),
				datastore.In("notificationId", ids...),
			),
		)
		if delErr != nil {
			return report, delErr
		}
		report.OverflowDeleted += deleted
	}
	return report, nil
}

// RunDigestSweep batches queued digest emails per recipient and sends one localized summary email per due user.
func (s *Store) RunDigestSweep(ctx context.Context) (api.DigestSweepReport, error) {
	var report api.DigestSweepReport
	if s.mail == nil || s.accounts == nil {
		return report, nil
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.EmailEnabled {
		return report, nil
	}
	st, err := s.ds()
	if err != nil {
		return report, err
	}

	rows, err := datastore.FindAll[digestQueueDoc](
		ctx,
		st.Collection(colDigestQueue),
		datastore.All(),
		datastore.WithSort(datastore.SortKey{Field: "createdAt", Desc: false}),
		datastore.WithLimit(5000),
	)
	if err != nil {
		return report, err
	}
	if len(rows) == 0 {
		return report, nil
	}

	byUser := make(map[string][]digestQueueDoc)
	for _, r := range rows {
		if r.RecipientAccountID == "" {
			continue
		}
		byUser[r.RecipientAccountID] = append(byUser[r.RecipientAccountID], r)
	}

	branding := cfgpkg.LoadBranding(ctx, s.runtimeCfg)
	now := clock.Now(s.clock).UTC()
	var errs []error

	for _, accID := range slices.Sorted(maps.Keys(byUser)) {
		entries := byUser[accID]
		// rtt-guard:bounded digest sweep iterates distinct recipients with queued digest rows (capped at 5000 rows)
		pref, pErr := s.GetPreferences(ctx, accID)
		if pErr != nil {
			pref = defaultPreferences(accID)
		}
		userLocale, profileTZ := s.resolveUserLocaleAndTimezone(ctx, accID)
		effectiveTZ := resolveEffectiveTimezone(pref.QuietHoursTimezone, profileTZ, cfg.DefaultQuietHoursTimezone)

		entryIDs := make([]string, 0, len(entries))
		for _, e := range entries {
			entryIDs = append(entryIDs, e.EntryID)
		}

		if !pref.EmailEnabled || pref.DigestMode == api.DigestModeOff {
			// rtt-guard:bounded cleanup of queued digest rows for users who disabled email
			if _, delErr := st.Collection(colDigestQueue).DeleteMany(ctx, datastore.In("entryId", entryIDs...)); delErr != nil {
				errs = append(errs, delErr)
			}
			continue
		}

		if isInQuietHours(now, pref, profileTZ, cfg.DefaultQuietHoursTimezone) {
			report.SkippedQuietHours++
			continue
		}

		if pref.DigestMode == api.DigestModeDaily {
			loc := loadLocationOrUTC(effectiveTZ)
			localNow := now.In(loc)
			oldestAge := now.UnixMilli() - entries[0].CreatedAt
			if localNow.Hour() != pref.DigestHour && oldestAge < int64(24*time.Hour/time.Millisecond) {
				report.SkippedNotDue++
				continue
			}
		}

		acc, found, accErr := s.accounts.ByAccountID(ctx, accID)
		if accErr != nil {
			report.Failed++
			errs = append(errs, accErr)
			continue
		}
		if !found || strings.TrimSpace(acc.Email) == "" {
			// rtt-guard:bounded cleanup of undeliverable queued digest rows
			if _, delErr := st.Collection(colDigestQueue).DeleteMany(ctx, datastore.In("entryId", entryIDs...)); delErr != nil {
				errs = append(errs, delErr)
			}
			continue
		}

		items := make([]templates.DigestItemData, 0, len(entries))
		for _, e := range entries {
			items = append(items, templates.DigestItemData{
				Kind:       e.Kind,
				Title:      e.Title,
				Body:       e.Body,
				SpaceID:    e.SpaceID,
				NodeID:     e.NodeID,
				ResourceID: e.ResourceID,
				CreatedAt:  time.UnixMilli(e.CreatedAt).UTC(),
			})
		}

		rendered, renErr := templates.RenderDigest(userLocale, effectiveTZ, branding, items)
		if renErr != nil {
			report.Failed++
			errs = append(errs, renErr)
			continue
		}

		if _, mailErr := s.mail.Deliver(ctx, MailMessage{
			Recipient: acc.Email,
			Subject:   rendered.Subject,
			Text:      rendered.Text,
			HTML:      rendered.HTML,
		}); mailErr != nil {
			report.Failed++
			errs = append(errs, mailErr)
			continue
		}

		// rtt-guard:bounded remove flushed digest items after successful batch email delivery
		if _, delErr := st.Collection(colDigestQueue).DeleteMany(ctx, datastore.In("entryId", entryIDs...)); delErr != nil {
			errs = append(errs, delErr)
			continue
		}
		report.SentEmails++
		report.ItemsFlushed += int64(len(entries))
	}

	return report, errors.Join(errs...)
}

func (s *Store) ListNotifications(ctx context.Context, accountID string, unreadOnly bool, page, pageSize int) ([]api.Notification, int64, int64, error) {
	st, err := s.ds()
	if err != nil {
		return nil, 0, 0, err
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	baseFilter := datastore.Eq("recipientAccountId", accountID)
	unreadFilter := datastore.And(baseFilter, datastore.Exists("readAt", false))
	filter := baseFilter
	if unreadOnly {
		filter = unreadFilter
	}
	var total, unread int64
	if err := datastore.ExecuteReadBatch(ctx, st, []datastore.ReadOp{
		datastore.CountOp(colNotifications, filter, &total),
		datastore.CountOp(colNotifications, unreadFilter, &unread),
	}); err != nil {
		return nil, 0, 0, err
	}
	docs, err := datastore.FindAll[notifDoc](
		ctx,
		st.Collection(colNotifications),
		filter,
		datastore.WithSort(datastore.SortKey{Field: "createdAt", Desc: true}),
		datastore.WithSkip(int64((page-1)*pageSize)),
		datastore.WithLimit(int64(pageSize)),
	)
	if err != nil {
		return nil, 0, 0, err
	}
	items := make([]api.Notification, 0, len(docs))
	for _, d := range docs {
		items = append(items, api.Notification{
			NotificationID:     d.NotificationID,
			RecipientAccountID: d.RecipientAccountID,
			Kind:               d.Kind,
			Title:              d.Title,
			Body:               d.Body,
			SpaceID:            d.SpaceID,
			NodeID:             d.NodeID,
			ResourceID:         d.ResourceID,
			ActorAccountID:     d.ActorAccountID,
			ReadAt:             d.ReadAt,
			CreatedAt:          d.CreatedAt,
		})
	}
	return items, total, unread, nil
}

func (s *Store) MarkRead(ctx context.Context, accountID, notificationID string) error {
	st, err := s.ds()
	if err != nil {
		return err
	}
	now := clock.Now(s.clock).UnixMilli()
	n, err := st.Collection(colNotifications).UpdateOne(
		ctx,
		datastore.And(datastore.Eq("recipientAccountId", accountID), datastore.Eq("notificationId", notificationID)),
		datastore.NewUpdate().Set("readAt", now),
	)
	if err != nil {
		return err
	}
	if n == 0 {
		return api.ErrNotFound
	}
	if s.realtime != nil {
		if raw, mErr := json.Marshal(map[string]any{
			"notificationId": notificationID,
			"readAt":         now,
		}); mErr == nil {
			if pubErr := realtime.PublishUser(ctx, s.realtime, accountID, "notification.read", raw); pubErr != nil {
				// Best-effort realtime read sync; notification readAt is already persisted.
				_ = pubErr
			}
		}
	}
	return nil
}

func (s *Store) MarkAllRead(ctx context.Context, accountID string) (int64, error) {
	st, err := s.ds()
	if err != nil {
		return 0, err
	}
	now := clock.Now(s.clock).UnixMilli()
	marked, err := st.Collection(colNotifications).UpdateMany(
		ctx,
		datastore.And(datastore.Eq("recipientAccountId", accountID), datastore.Exists("readAt", false)),
		datastore.NewUpdate().Set("readAt", now),
	)
	if err != nil {
		return 0, err
	}
	if marked > 0 && s.realtime != nil {
		if raw, mErr := json.Marshal(map[string]any{
			"all":    true,
			"marked": marked,
			"readAt": now,
		}); mErr == nil {
			if pubErr := realtime.PublishUser(ctx, s.realtime, accountID, "notification.read", raw); pubErr != nil {
				// Best-effort realtime read-all sync; notifications are already marked read.
				_ = pubErr
			}
		}
	}
	return marked, nil
}

func defaultPreferences(accountID string) api.Preferences {
	return api.Preferences{
		AccountID:         accountID,
		InAppEnabled:      true,
		EmailEnabled:      true,
		PushEnabled:       true,
		MutedKinds:        []string{},
		QuietHoursEnabled: false,
		QuietHoursStart:   defaultQuietStart,
		QuietHoursEnd:     defaultQuietEnd,
		DigestMode:        api.DigestModeImmediate,
		DigestHour:        defaultDigestHour,
	}
}

func (s *Store) GetPreferences(ctx context.Context, accountID string) (api.Preferences, error) {
	def := defaultPreferences(accountID)
	st, err := s.ds()
	if err != nil {
		return def, nil
	}
	var doc prefDoc
	found, err := st.Collection(colPrefs).FindOne(ctx, datastore.Eq("accountId", accountID), &doc)
	if err != nil || !found {
		return def, nil
	}
	muted := doc.MutedKinds
	if muted == nil {
		muted = []string{}
	}
	qStart := strings.TrimSpace(doc.QuietHoursStart)
	if qStart == "" {
		qStart = defaultQuietStart
	}
	qEnd := strings.TrimSpace(doc.QuietHoursEnd)
	if qEnd == "" {
		qEnd = defaultQuietEnd
	}
	dMode := strings.TrimSpace(doc.DigestMode)
	dHour := doc.DigestHour
	if dMode == "" {
		dMode = api.DigestModeImmediate
		dHour = defaultDigestHour
	}
	return api.Preferences{
		AccountID:          doc.AccountID,
		InAppEnabled:       doc.InAppEnabled,
		EmailEnabled:       doc.EmailEnabled,
		PushEnabled:        doc.PushEnabled,
		MutedKinds:         muted,
		QuietHoursEnabled:  doc.QuietHoursEnabled,
		QuietHoursStart:    qStart,
		QuietHoursEnd:      qEnd,
		QuietHoursTimezone: strings.TrimSpace(doc.QuietHoursTimezone),
		DigestMode:         dMode,
		DigestHour:         dHour,
		UpdatedAt:          doc.UpdatedAt,
	}, nil
}

func (s *Store) UpdatePreferences(ctx context.Context, pref api.Preferences) (api.Preferences, error) {
	st, err := s.ds()
	if err != nil {
		return api.Preferences{}, err
	}
	qStart := strings.TrimSpace(pref.QuietHoursStart)
	if qStart == "" {
		qStart = defaultQuietStart
	}
	if _, ok := parseHHMM(qStart); !ok {
		return api.Preferences{}, api.ErrInvalidInput
	}
	qEnd := strings.TrimSpace(pref.QuietHoursEnd)
	if qEnd == "" {
		qEnd = defaultQuietEnd
	}
	if _, ok := parseHHMM(qEnd); !ok {
		return api.Preferences{}, api.ErrInvalidInput
	}
	qTZ := strings.TrimSpace(pref.QuietHoursTimezone)
	if qTZ != "" {
		if _, tzErr := time.LoadLocation(qTZ); tzErr != nil {
			return api.Preferences{}, api.ErrInvalidInput
		}
	}
	dMode := strings.ToLower(strings.TrimSpace(pref.DigestMode))
	if dMode == "" {
		dMode = api.DigestModeImmediate
	}
	switch dMode {
	case api.DigestModeImmediate, api.DigestModeHourly, api.DigestModeDaily, api.DigestModeOff:
	default:
		return api.Preferences{}, api.ErrInvalidInput
	}
	if pref.DigestHour < 0 || pref.DigestHour > 23 {
		return api.Preferences{}, api.ErrInvalidInput
	}
	now := clock.Now(s.clock).UnixMilli()
	muted := pref.MutedKinds
	if muted == nil {
		muted = []string{}
	}
	_, err = st.Collection(colPrefs).UpdateOne(
		ctx,
		datastore.Eq("accountId", pref.AccountID),
		datastore.NewUpdate().
			Set("accountId", pref.AccountID).
			Set("inAppEnabled", pref.InAppEnabled).
			Set("emailEnabled", pref.EmailEnabled).
			Set("pushEnabled", pref.PushEnabled).
			Set("mutedKinds", muted).
			Set("quietHoursEnabled", pref.QuietHoursEnabled).
			Set("quietHoursStart", qStart).
			Set("quietHoursEnd", qEnd).
			Set("quietHoursTimezone", qTZ).
			Set("digestMode", dMode).
			Set("digestHour", pref.DigestHour).
			Set("updatedAt", now),
		datastore.WithUpsert(true),
	)
	if err != nil {
		return api.Preferences{}, err
	}
	pref.MutedKinds = muted
	pref.QuietHoursStart = qStart
	pref.QuietHoursEnd = qEnd
	pref.QuietHoursTimezone = qTZ
	pref.DigestMode = dMode
	pref.UpdatedAt = now
	return pref, nil
}

func (s *Store) ListPushDevices(ctx context.Context, accountID string) ([]api.PushDevice, error) {
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[deviceDoc](ctx, st.Collection(colPushDevices), datastore.Eq("accountId", accountID))
	if err != nil {
		return nil, err
	}
	out := make([]api.PushDevice, 0, len(docs))
	for _, d := range docs {
		out = append(out, toPushDevice(d))
	}
	return out, nil
}

func normalizePushChannel(raw string) (string, bool) {
	ch := strings.ToLower(strings.TrimSpace(raw))
	if ch == "" {
		return push.ChannelWebPush, true
	}
	switch ch {
	case push.ChannelWebPush, push.ChannelMobile, push.ChannelFCM, push.ChannelAPNs:
		return ch, true
	default:
		return "", false
	}
}

func (s *Store) RegisterPushDevice(ctx context.Context, in api.RegisterDeviceInput) (api.PushDevice, error) {
	accountID := strings.TrimSpace(in.AccountID)
	endpoint := strings.TrimSpace(in.Endpoint)
	if accountID == "" || endpoint == "" {
		return api.PushDevice{}, api.ErrInvalidInput
	}
	channel, ok := normalizePushChannel(in.Channel)
	if !ok {
		return api.PushDevice{}, api.ErrInvalidInput
	}
	platform := strings.ToLower(strings.TrimSpace(in.Platform))
	if platform == "" {
		switch channel {
		case push.ChannelAPNs:
			platform = "ios"
		case push.ChannelFCM:
			platform = "android"
		default:
			platform = "web"
		}
	}
	st, err := s.ds()
	if err != nil {
		return api.PushDevice{}, err
	}
	now := clock.Now(s.clock).UnixMilli()
	label := strings.TrimSpace(in.Label)
	p256dh := strings.TrimSpace(in.P256DH)
	authSecret := strings.TrimSpace(in.AuthSecret)

	// Deduplicate by (accountId, endpoint): update existing subscription in place.
	var existing deviceDoc
	filter := datastore.And(datastore.Eq("accountId", accountID), datastore.Eq("endpoint", endpoint))
	found, findErr := st.Collection(colPushDevices).FindOne(ctx, filter, &existing)
	if findErr != nil {
		return api.PushDevice{}, findErr
	}
	if found {
		if _, updErr := st.Collection(colPushDevices).UpdateOne(
			ctx,
			datastore.And(datastore.Eq("accountId", accountID), datastore.Eq("deviceId", existing.DeviceID)),
			datastore.NewUpdate().
				Set("channel", channel).
				Set("platform", platform).
				Set("label", label).
				Set("p256dh", p256dh).
				Set("authSecret", authSecret).
				Set("lastUsedAt", now),
		); updErr != nil {
			return api.PushDevice{}, updErr
		}
		existing.Channel = channel
		existing.Platform = platform
		existing.Label = label
		existing.P256DH = p256dh
		existing.AuthSecret = authSecret
		existing.LastUsedAt = now
		return toPushDevice(existing), nil
	}

	devID := "pdev_" + randomHex(10)
	doc := deviceDoc{
		DeviceID:   devID,
		AccountID:  accountID,
		Channel:    channel,
		Platform:   platform,
		Label:      label,
		Endpoint:   endpoint,
		P256DH:     p256dh,
		AuthSecret: authSecret,
		CreatedAt:  now,
		LastUsedAt: now,
	}
	if err := st.Collection(colPushDevices).Insert(ctx, doc); err != nil {
		if errors.Is(err, datastore.ErrDuplicateKey) {
			if foundRetry, rErr := st.Collection(colPushDevices).FindOne(ctx, filter, &existing); rErr == nil && foundRetry {
				if _, updErr := st.Collection(colPushDevices).UpdateOne(
					ctx,
					datastore.And(datastore.Eq("accountId", accountID), datastore.Eq("deviceId", existing.DeviceID)),
					datastore.NewUpdate().
						Set("channel", channel).
						Set("platform", platform).
						Set("label", label).
						Set("p256dh", p256dh).
						Set("authSecret", authSecret).
						Set("lastUsedAt", now),
				); updErr != nil {
					return api.PushDevice{}, updErr
				}
				existing.Channel = channel
				existing.Platform = platform
				existing.Label = label
				existing.P256DH = p256dh
				existing.AuthSecret = authSecret
				existing.LastUsedAt = now
				return toPushDevice(existing), nil
			}
		}
		return api.PushDevice{}, err
	}
	return toPushDevice(doc), nil
}

func (s *Store) DeletePushDevice(ctx context.Context, accountID, deviceID string) error {
	st, err := s.ds()
	if err != nil {
		return err
	}
	n, err := st.Collection(colPushDevices).DeleteOne(
		ctx,
		datastore.And(datastore.Eq("accountId", accountID), datastore.Eq("deviceId", deviceID)),
	)
	if err != nil {
		return err
	}
	if n == 0 {
		return api.ErrNotFound
	}
	return nil
}

// TestPush sends an immediate test push notification to an inline subscription, a single device,
// or all registered push devices owned by in.AccountID.
func (s *Store) TestPush(ctx context.Context, in api.TestPushInput) ([]api.DeliveryAttempt, error) {
	if s.push == nil {
		return nil, api.ErrPushNotConfigured
	}
	branding := cfgpkg.LoadBranding(ctx, s.runtimeCfg)
	userLocale, _ := s.resolveUserLocaleAndTimezone(ctx, in.AccountID)
	defTitle, defBody := templates.TestPushCopy(userLocale, branding)
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = defTitle
	}
	body := strings.TrimSpace(in.Body)
	if body == "" {
		body = defBody
	}
	targetURL := templates.BuildDeepLink(branding.PublicBaseURL, "", "", "system.test", "")

	if in.Subscription != nil {
		ep := strings.TrimSpace(in.Subscription.Endpoint)
		if ep == "" {
			return nil, api.ErrInvalidInput
		}
		ch, ok := normalizePushChannel(in.Subscription.Channel)
		if !ok {
			return nil, api.ErrInvalidInput
		}
		platform := strings.ToLower(strings.TrimSpace(in.Subscription.Platform))
		if platform == "" {
			platform = "web"
		}
		res, sendErr := s.push.Send(ctx, push.Message{
			Subscription: push.DeviceSubscription{
				Channel:    ch,
				Platform:   platform,
				Endpoint:   ep,
				P256DH:     strings.TrimSpace(in.Subscription.P256DH),
				AuthSecret: strings.TrimSpace(in.Subscription.AuthSecret),
			},
			Title: title,
			Body:  body,
			Kind:  "notifications.push-test",
			URL:   targetURL,
		})
		att := api.DeliveryAttempt{
			Channel:    res.ChannelUsed,
			Delivered:  sendErr == nil && res.Delivered,
			Expired:    res.Expired,
			StatusCode: res.StatusCode,
			LatencyMs:  res.LatencyMs,
		}
		if att.Channel == "" {
			att.Channel = ch
		}
		if sendErr != nil {
			att.ErrorText = truncateText(sendErr.Error(), 300)
		}
		return []api.DeliveryAttempt{att}, nil
	}

	var targets []api.PushDevice
	if devID := strings.TrimSpace(in.DeviceID); devID != "" {
		st, err := s.ds()
		if err != nil {
			return nil, err
		}
		var doc deviceDoc
		found, err := st.Collection(colPushDevices).FindOne(
			ctx,
			datastore.And(datastore.Eq("accountId", in.AccountID), datastore.Eq("deviceId", devID)),
			&doc,
		)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, api.ErrNotFound
		}
		targets = []api.PushDevice{toPushDevice(doc)}
	} else {
		devs, err := s.ListPushDevices(ctx, in.AccountID)
		if err != nil {
			return nil, err
		}
		targets = devs
	}

	results := make([]api.DeliveryAttempt, 0, len(targets))
	var succeededIDs, expiredIDs []string
	for _, dev := range targets {
		res, sendErr := s.push.Send(ctx, push.Message{
			Subscription: push.DeviceSubscription{
				Channel:    dev.Channel,
				Platform:   dev.Platform,
				Endpoint:   dev.Endpoint,
				P256DH:     dev.P256DH,
				AuthSecret: dev.AuthSecret,
			},
			Title: title,
			Body:  body,
			Kind:  "notifications.push-test",
			URL:   targetURL,
		})
		att := api.DeliveryAttempt{
			DeviceID:   dev.DeviceID,
			Channel:    res.ChannelUsed,
			Delivered:  sendErr == nil && res.Delivered,
			Expired:    res.Expired,
			StatusCode: res.StatusCode,
			LatencyMs:  res.LatencyMs,
		}
		if att.Channel == "" {
			att.Channel = dev.Channel
		}
		if sendErr != nil {
			att.ErrorText = truncateText(sendErr.Error(), 300)
		}
		if res.Expired {
			expiredIDs = append(expiredIDs, dev.DeviceID)
		} else if sendErr == nil {
			succeededIDs = append(succeededIDs, dev.DeviceID)
		}
		results = append(results, att)
	}

	if len(expiredIDs) > 0 || len(succeededIDs) > 0 {
		if st, dsErr := s.ds(); dsErr == nil {
			if len(expiredIDs) > 0 {
				if _, delErr := st.Collection(colPushDevices).DeleteMany(
					ctx,
					datastore.And(datastore.Eq("accountId", in.AccountID), datastore.In("deviceId", expiredIDs...)),
				); delErr != nil {
					// Best-effort prune during test push; test result already captures expired flag.
					_ = delErr
				}
			}
			if len(succeededIDs) > 0 {
				now := clock.Now(s.clock).UnixMilli()
				if _, updErr := st.Collection(colPushDevices).UpdateMany(
					ctx,
					datastore.And(datastore.Eq("accountId", in.AccountID), datastore.In("deviceId", succeededIDs...)),
					datastore.NewUpdate().Set("lastUsedAt", now),
				); updErr != nil {
					// Best-effort lastUsedAt update during test push.
					_ = updErr
				}
			}
		}
	}
	return results, nil
}

func (s *Store) GetStatusSummary(ctx context.Context) (api.StatusSummary, error) {
	st, err := s.ds()
	if err != nil {
		return api.StatusSummary{}, err
	}
	var sum api.StatusSummary
	if err := datastore.ExecuteReadBatch(ctx, st, []datastore.ReadOp{
		datastore.CountOp(colPushDevices, datastore.All(), &sum.ActivePushDevices),
		datastore.CountOp(colIMChannels, datastore.All(), &sum.IMChannelCount),
		datastore.CountOp(colIMChannels, datastore.Eq("enabled", true), &sum.IMEnabledCount),
		datastore.CountOp(colDigestQueue, datastore.All(), &sum.DigestPendingCount),
	}); err != nil {
		return api.StatusSummary{}, err
	}
	return sum, nil
}

func (s *Store) CleanupAccount(ctx context.Context, accountID string) error {
	st, err := s.ds()
	if err != nil {
		return err
	}
	var errs []error
	if _, err := st.Collection(colNotifications).DeleteMany(ctx, datastore.Eq("recipientAccountId", accountID)); err != nil {
		errs = append(errs, err)
	}
	if _, err := st.Collection(colPrefs).DeleteMany(ctx, datastore.Eq("accountId", accountID)); err != nil {
		errs = append(errs, err)
	}
	if _, err := st.Collection(colPushDevices).DeleteMany(ctx, datastore.Eq("accountId", accountID)); err != nil {
		errs = append(errs, err)
	}
	if _, err := st.Collection(colDigestQueue).DeleteMany(ctx, datastore.Eq("recipientAccountId", accountID)); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (s *Store) resolveUserLocaleAndTimezone(ctx context.Context, accountID string) (string, string) {
	if s.userPrefs == nil || strings.TrimSpace(accountID) == "" {
		return "", ""
	}
	prefs, found, err := s.userPrefs.PreferencesByAccountID(ctx, accountID)
	if err != nil || !found {
		return "", ""
	}
	return strings.TrimSpace(prefs.Locale), strings.TrimSpace(prefs.Timezone)
}

func resolveEffectiveTimezone(prefTZ, profileTZ, defaultTZ string) string {
	for _, candidate := range []string{prefTZ, profileTZ, defaultTZ, "UTC"} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed
		}
	}
	return "UTC"
}

func loadLocationOrUTC(tz string) *time.Location {
	if trimmed := strings.TrimSpace(tz); trimmed != "" {
		if loc, err := time.LoadLocation(trimmed); err == nil {
			return loc
		}
	}
	return time.UTC
}

func parseHHMM(raw string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 2 || len(parts[0]) != 2 || len(parts[1]) != 2 {
		return 0, false
	}
	hh, errH := strconv.Atoi(parts[0])
	mm, errM := strconv.Atoi(parts[1])
	if errH != nil || errM != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, false
	}
	return hh*60 + mm, true
}

func isInQuietHours(now time.Time, pref api.Preferences, profileTZ, defaultTZ string) bool {
	if !pref.QuietHoursEnabled {
		return false
	}
	startMin, okStart := parseHHMM(pref.QuietHoursStart)
	endMin, okEnd := parseHHMM(pref.QuietHoursEnd)
	if !okStart || !okEnd || startMin == endMin {
		return false
	}
	tz := resolveEffectiveTimezone(pref.QuietHoursTimezone, profileTZ, defaultTZ)
	local := now.In(loadLocationOrUTC(tz))
	curMin := local.Hour()*60 + local.Minute()
	if startMin < endMin {
		return curMin >= startMin && curMin < endMin
	}
	// Overnight wrap-around window (e.g. 22:00 to 08:00).
	return curMin >= startMin || curMin < endMin
}

func toPushDevice(d deviceDoc) api.PushDevice {
	return api.PushDevice{
		DeviceID:   d.DeviceID,
		AccountID:  d.AccountID,
		Channel:    d.Channel,
		Platform:   d.Platform,
		Label:      d.Label,
		Endpoint:   d.Endpoint,
		P256DH:     d.P256DH,
		AuthSecret: d.AuthSecret,
		CreatedAt:  d.CreatedAt,
		LastUsedAt: d.LastUsedAt,
	}
}

func truncateText(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes])
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return hex.EncodeToString(buf)
}
