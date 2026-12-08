package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"html"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/push"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/collab/notifications/internal/config"
)

const (
	OwnerID          = "domains.notifications"
	colNotifications = "user_notifications"
	colPrefs         = "user_notification_prefs"
	colPushDevices   = "user_push_devices"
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
	AccountID    string   `ds:"accountId"`
	InAppEnabled bool     `ds:"inAppEnabled"`
	EmailEnabled bool     `ds:"emailEnabled"`
	PushEnabled  bool     `ds:"pushEnabled"`
	MutedKinds   []string `ds:"mutedKinds,omitempty"`
	UpdatedAt    int64    `ds:"updatedAt"`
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

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "collab",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colNotifications, colPrefs, colPushDevices},
		Order:       52,
		Prepare: func(ctx context.Context, ds datastore.Store) error {
			for _, spec := range Schemas() {
				if err := ds.EnsureSchema(ctx, spec); err != nil {
					return err
				}
			}
			return nil
		},
		Inspect: func(ctx context.Context, ds datastore.Store) ([]datastore.SchemaReport, error) {
			specs := Schemas()
			out := make([]datastore.SchemaReport, 0, len(specs))
			for _, spec := range specs {
				rep, err := ds.InspectSchema(ctx, spec)
				if err != nil {
					return nil, err
				}
				out = append(out, rep)
			}
			return out, nil
		},
	}
}

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colNotifications,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_notification_id", Keys: []datastore.IndexKey{{Field: "notificationId"}}, Unique: true},
				{Name: "idx_notif_recipient_created", Keys: []datastore.IndexKey{{Field: "recipientAccountId"}, {Field: "createdAt", Desc: true}}},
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
	Enqueuer   jobs.Enqueuer
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
}

type Store struct {
	handle     datastore.Handle
	realtime   realtime.Publisher
	mail       MailDelivery
	push       push.Delivery
	accounts   AccountDirectory
	enqueuer   jobs.Enqueuer
	runtimeCfg runtimecfg.Reader
	clock      clock.Source
}

func New(d Deps) *Store {
	return &Store{
		handle:     d.Handle,
		realtime:   d.Realtime,
		mail:       d.Mail,
		push:       d.Push,
		accounts:   d.Accounts,
		enqueuer:   d.Enqueuer,
		runtimeCfg: d.RuntimeCfg,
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
}

func (s *Store) Dispatch(ctx context.Context, in api.NotifyInput) error {
	recipient := strings.TrimSpace(in.RecipientAccountID)
	if recipient == "" {
		return nil
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	pref, _ := s.GetPreferences(ctx, recipient)
	if slices.Contains(pref.MutedKinds, in.Kind) {
		return nil
	}
	now := clock.Now(s.clock).UnixMilli()
	nid := "ntf_" + randomHex(12)

	if cfg.InAppEnabled && pref.InAppEnabled {
		if st, err := s.ds(); err == nil {
			doc := notifDoc{
				NotificationID:     nid,
				RecipientAccountID: recipient,
				Kind:               strings.TrimSpace(in.Kind),
				Title:              strings.TrimSpace(in.Title),
				Body:               strings.TrimSpace(in.Body),
				SpaceID:            strings.TrimSpace(in.SpaceID),
				NodeID:             strings.TrimSpace(in.NodeID),
				ResourceID:         strings.TrimSpace(in.ResourceID),
				ActorAccountID:     strings.TrimSpace(in.ActorAccountID),
				CreatedAt:          now,
			}
			_ = st.Collection(colNotifications).Insert(ctx, doc)
			if s.realtime != nil {
				raw, _ := json.Marshal(map[string]any{
					"notificationId": doc.NotificationID,
					"kind":           doc.Kind,
					"title":          doc.Title,
					"body":           doc.Body,
					"spaceId":        doc.SpaceID,
					"nodeId":         doc.NodeID,
					"resourceId":     doc.ResourceID,
					"createdAt":      doc.CreatedAt,
				})
				_ = realtime.PublishUser(ctx, s.realtime, recipient, "notification.created", raw)
			}
		}
	}

	jobData, _ := json.Marshal(deliveryJobPayload{
		RecipientAccountID: recipient,
		NotificationID:     nid,
		Kind:               strings.TrimSpace(in.Kind),
		Title:              strings.TrimSpace(in.Title),
		Body:               strings.TrimSpace(in.Body),
		SpaceID:            strings.TrimSpace(in.SpaceID),
		NodeID:             strings.TrimSpace(in.NodeID),
		ResourceID:         strings.TrimSpace(in.ResourceID),
	})

	if cfg.EmailEnabled && pref.EmailEnabled && s.mail != nil {
		if s.enqueuer != nil {
			_, _ = s.enqueuer.Enqueue(ctx, jobs.Request{
				Queue:       jobs.QueueGeneral,
				Kind:        "notifications.deliver-email",
				DedupeKey:   "notif.email:" + nid,
				Payload:     jobData,
				MaxAttempts: 3,
			})
		} else {
			_ = s.DeliverEmailJob(ctx, jobData)
		}
	}

	if cfg.PushEnabled && pref.PushEnabled && s.push != nil {
		if s.enqueuer != nil {
			_, _ = s.enqueuer.Enqueue(ctx, jobs.Request{
				Queue:       jobs.QueueGeneral,
				Kind:        "notifications.deliver-push",
				DedupeKey:   "notif.push:" + nid,
				Payload:     jobData,
				MaxAttempts: 3,
			})
		} else {
			_ = s.DeliverPushJob(ctx, jobData)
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
	if err != nil || !found || strings.TrimSpace(acc.Email) == "" {
		return nil
	}
	subject := p.Title
	if subject == "" {
		subject = "Kanri Notification"
	}
	safeTitle := html.EscapeString(subject)
	safeBody := html.EscapeString(p.Body)
	_, err = s.mail.Deliver(ctx, MailMessage{
		Recipient: acc.Email,
		Subject:   subject,
		Text:      p.Title + "\n\n" + p.Body,
		HTML:      "<p><strong>" + safeTitle + "</strong></p><p>" + safeBody + "</p>",
	})
	return err
}

func (s *Store) DeliverPushJob(ctx context.Context, payload []byte) error {
	if s.push == nil {
		return nil
	}
	var p deliveryJobPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	devices, err := s.ListPushDevices(ctx, p.RecipientAccountID)
	if err != nil || len(devices) == 0 {
		return nil
	}
	for _, dev := range devices {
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
		})
		if sendErr == nil && res.Expired {
			// Automatically prune dead/revoked push subscriptions (HTTP 404/410).
			_ = s.DeletePushDevice(ctx, p.RecipientAccountID, dev.DeviceID)
		}
	}
	return nil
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
	total, err := st.Collection(colNotifications).Count(ctx, filter)
	if err != nil {
		return nil, 0, 0, err
	}
	unread, err := st.Collection(colNotifications).Count(ctx, unreadFilter)
	if err != nil {
		return nil, 0, 0, err
	}
	cur, err := st.Collection(colNotifications).Find(
		ctx,
		filter,
		datastore.WithSort(datastore.SortKey{Field: "createdAt", Desc: true}),
		datastore.WithSkip(int64((page-1)*pageSize)),
		datastore.WithLimit(int64(pageSize)),
	)
	if err != nil {
		return nil, 0, 0, err
	}
	defer func() {
		// Release notification listing cursor after decoding page.
		_ = cur.Close(ctx)
	}()
	items := make([]api.Notification, 0)
	for cur.Next(ctx) {
		var d notifDoc
		if err := cur.Decode(&d); err != nil {
			continue
		}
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
	return items, total, unread, cur.Err()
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
	return nil
}

func (s *Store) MarkAllRead(ctx context.Context, accountID string) (int64, error) {
	st, err := s.ds()
	if err != nil {
		return 0, err
	}
	now := clock.Now(s.clock).UnixMilli()
	return st.Collection(colNotifications).UpdateMany(
		ctx,
		datastore.And(datastore.Eq("recipientAccountId", accountID), datastore.Exists("readAt", false)),
		datastore.NewUpdate().Set("readAt", now),
	)
}

func (s *Store) GetPreferences(ctx context.Context, accountID string) (api.Preferences, error) {
	def := api.Preferences{
		AccountID:    accountID,
		InAppEnabled: true,
		EmailEnabled: true,
		PushEnabled:  true,
		MutedKinds:   []string{},
	}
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
	return api.Preferences{
		AccountID:    doc.AccountID,
		InAppEnabled: doc.InAppEnabled,
		EmailEnabled: doc.EmailEnabled,
		PushEnabled:  doc.PushEnabled,
		MutedKinds:   muted,
		UpdatedAt:    doc.UpdatedAt,
	}, nil
}

func (s *Store) UpdatePreferences(ctx context.Context, pref api.Preferences) (api.Preferences, error) {
	st, err := s.ds()
	if err != nil {
		return api.Preferences{}, err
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
			Set("updatedAt", now),
		datastore.WithUpsert(true),
	)
	if err != nil {
		return api.Preferences{}, err
	}
	pref.MutedKinds = muted
	pref.UpdatedAt = now
	return pref, nil
}

func (s *Store) ListPushDevices(ctx context.Context, accountID string) ([]api.PushDevice, error) {
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	cur, err := st.Collection(colPushDevices).Find(ctx, datastore.Eq("accountId", accountID))
	if err != nil {
		return nil, err
	}
	defer func() {
		// Release push device cursor after loading subscriptions.
		_ = cur.Close(ctx)
	}()
	out := make([]api.PushDevice, 0)
	for cur.Next(ctx) {
		var d deviceDoc
		if err := cur.Decode(&d); err != nil {
			continue
		}
		out = append(out, api.PushDevice{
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
		})
	}
	return out, cur.Err()
}

func (s *Store) RegisterPushDevice(ctx context.Context, in api.RegisterDeviceInput) (api.PushDevice, error) {
	endpoint := strings.TrimSpace(in.Endpoint)
	if endpoint == "" {
		return api.PushDevice{}, api.ErrInvalidInput
	}
	channel := strings.ToLower(strings.TrimSpace(in.Channel))
	if channel == "" {
		channel = push.ChannelWebPush
	}
	if channel != push.ChannelWebPush && channel != push.ChannelMobile {
		return api.PushDevice{}, api.ErrInvalidInput
	}
	platform := strings.ToLower(strings.TrimSpace(in.Platform))
	if platform == "" {
		platform = "web"
	}
	st, err := s.ds()
	if err != nil {
		return api.PushDevice{}, err
	}
	now := clock.Now(s.clock).UnixMilli()
	devID := "pdev_" + randomHex(10)
	doc := deviceDoc{
		DeviceID:   devID,
		AccountID:  in.AccountID,
		Channel:    channel,
		Platform:   platform,
		Label:      strings.TrimSpace(in.Label),
		Endpoint:   endpoint,
		P256DH:     strings.TrimSpace(in.P256DH),
		AuthSecret: strings.TrimSpace(in.AuthSecret),
		CreatedAt:  now,
		LastUsedAt: now,
	}
	if err := st.Collection(colPushDevices).Insert(ctx, doc); err != nil {
		return api.PushDevice{}, err
	}
	return api.PushDevice{
		DeviceID:   doc.DeviceID,
		AccountID:  doc.AccountID,
		Channel:    doc.Channel,
		Platform:   doc.Platform,
		Label:      doc.Label,
		Endpoint:   doc.Endpoint,
		P256DH:     doc.P256DH,
		AuthSecret: doc.AuthSecret,
		CreatedAt:  doc.CreatedAt,
		LastUsedAt: doc.LastUsedAt,
	}, nil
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

func (s *Store) CleanupAccount(ctx context.Context, accountID string) error {
	st, err := s.ds()
	if err != nil {
		return err
	}
	_, _ = st.Collection(colNotifications).DeleteMany(ctx, datastore.Eq("recipientAccountId", accountID))
	_, _ = st.Collection(colPrefs).DeleteMany(ctx, datastore.Eq("accountId", accountID))
	_, _ = st.Collection(colPushDevices).DeleteMany(ctx, datastore.Eq("accountId", accountID))
	return nil
}

func randomHex(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}
