package store

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/integrations/webhooks/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/integrations/webhooks/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/integrations/webhooks/internal/delivery"
	"github.com/reina0721/kanri/backend/kernel/host"
)

const (
	OwnerID       = "domains.webhooks"
	colSubs       = "webhook_subscriptions"
	colDeliveries = "webhook_deliveries"
)

// Structural cross-leaf ports (unnamed struct aliases, zero cross-leaf Go imports).

type ACLDecision = struct {
	Capabilities []string
	TraverseOnly bool
}

type ACLEvaluateInput = struct {
	SpaceID     string
	NodeID      string
	AncestorIDs []string
	AccountID   string
	SuperAdmin  bool
}

type ACLEvaluator interface {
	Evaluate(ctx context.Context, in ACLEvaluateInput) (ACLDecision, error)
}

type subDoc struct {
	WebhookID           string   `ds:"webhookId"`
	Scope               string   `ds:"scope"`
	SpaceID             string   `ds:"spaceId,omitempty"`
	Name                string   `ds:"name"`
	URL                 string   `ds:"url"`
	Secret              string   `ds:"secret"`
	Events              []string `ds:"events"`
	Enabled             bool     `ds:"enabled"`
	ConsecutiveFailures int      `ds:"consecutiveFailures"`
	LastError           string   `ds:"lastError,omitempty"`
	CreatedBy           string   `ds:"createdBy"`
	CreatedAt           int64    `ds:"createdAt"`
	UpdatedAt           int64    `ds:"updatedAt"`
}

type deliveryDoc struct {
	DeliveryID   string `ds:"deliveryId"`
	WebhookID    string `ds:"webhookId"`
	EventID      string `ds:"eventId"`
	EventType    string `ds:"eventType"`
	PayloadJSON  string `ds:"payloadJson"`
	Status       string `ds:"status"`
	Attempts     int    `ds:"attempts"`
	StatusCode   int    `ds:"statusCode,omitempty"`
	DurationMs   int64  `ds:"durationMs,omitempty"`
	ResponseSnip string `ds:"responseSnip,omitempty"`
	ErrorMessage string `ds:"errorMessage,omitempty"`
	CreatedAt    int64     `ds:"createdAt"`
	CompletedAt  *int64    `ds:"completedAt,omitempty"`
	ExpireDate   time.Time `ds:"expireDate,omitempty"`
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "integrations",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colSubs, colDeliveries},
		Order:       54,
	}.WithSchemas(Schemas(), nil)
}

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: colSubs,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_webhook_id", Keys: []datastore.IndexKey{{Field: "webhookId"}}, Unique: true},
				{Name: "idx_webhook_scope_space", Keys: []datastore.IndexKey{{Field: "scope"}, {Field: "spaceId"}}},
			},
		},
		{
			Collection: colDeliveries,
			Indexes: []datastore.IndexSpec{
				{Name: "uniq_delivery_id", Keys: []datastore.IndexKey{{Field: "deliveryId"}}, Unique: true},
				{Name: "idx_delivery_webhook_created", Keys: []datastore.IndexKey{{Field: "webhookId"}, {Field: "createdAt", Desc: true}}},
				{Name: "ttl_delivery_expire_date", Keys: []datastore.IndexKey{{Field: "expireDate"}}, TTL: true, ExpireAfter: 0},
			},
		},
	}
}

type Deps struct {
	Handle     datastore.Handle
	Sender     delivery.Sender
	ACL        ACLEvaluator
	Enqueuer   jobs.Enqueuer
	RuntimeCfg runtimecfg.Reader
	Cache      hotcache.Factory
	Clock      clock.Source
	Broker     realtime.Broker
	Cipher     secrets.EnvelopeCipher
}

const webhooksInvalidChannel = "webhooks:subs-invalidated"

type Store struct {
	handle     datastore.Handle
	sender     delivery.Sender
	acl        ACLEvaluator
	enqueuer   jobs.Enqueuer
	runtimeCfg runtimecfg.Reader
	subCache   hotcache.Namespace
	clock      clock.Source
	broker     realtime.Broker
	cipher     secrets.EnvelopeCipher
}

func New(d Deps) *Store {
	var subCache hotcache.Namespace
	if d.Cache != nil {
		if ns, err := d.Cache.Namespace(hotcache.Spec{
			Name:       "webhooks-active-subs",
			MaxEntries: 16,
			DefaultTTL: 120 * time.Second,
		}); err == nil {
			subCache = ns
		}
	}
	return &Store{
		handle:     d.Handle,
		sender:     d.Sender,
		acl:        d.ACL,
		enqueuer:   d.Enqueuer,
		runtimeCfg: d.RuntimeCfg,
		subCache:   subCache,
		clock:      d.Clock,
		broker:     d.Broker,
		cipher:     d.Cipher,
	}
}

func webhookSecretAAD(webhookID string) []byte {
	return []byte("webhook:" + webhookID)
}

func (s *Store) sealSecret(webhookID, plain string) (string, error) {
	if s != nil && s.cipher != nil && s.cipher.Enabled() && plain != "" {
		return s.cipher.Encrypt([]byte(plain), webhookSecretAAD(webhookID))
	}
	return plain, nil
}

func (s *Store) openSecret(webhookID, stored string) string {
	if stored == "" || s == nil || s.cipher == nil {
		return stored
	}
	plain, err := s.cipher.Decrypt(stored, webhookSecretAAD(webhookID))
	if err != nil {
		return stored
	}
	return string(plain)
}

// RotateEnvelopes re-wraps all webhook signing secrets under the active KEK.
func (s *Store) RotateEnvelopes(ctx context.Context) (secrets.RotationResult, error) {
	res := secrets.RotationResult{Target: "webhooks"}
	if s == nil || s.cipher == nil || !s.cipher.Enabled() {
		return res, secrets.ErrCipherDisabled
	}
	st, err := s.ds()
	if err != nil {
		res.Error = "store_unavailable"
		return res, err
	}
	rows, err := datastore.FindAll[subDoc](ctx, st.Collection(colSubs), datastore.All(), datastore.WithPrimaryRead())
	if err != nil {
		res.Error = "load_failed"
		return res, err
	}
	// rtt-guard:bounded operator-triggered key rotation over configured webhook subscriptions
	for _, row := range rows {
		res.Scanned++
		nextSecret, changed, rErr := s.cipher.Rewrap(row.Secret, webhookSecretAAD(row.WebhookID))
		if rErr != nil {
			res.Failed++
			continue
		}
		if !changed {
			continue
		}
		if _, uErr := st.Collection(colSubs).UpdateOne(ctx, datastore.Eq("webhookId", row.WebhookID), datastore.NewUpdate().Set("secret", nextSecret)); uErr != nil {
			res.Failed++
			continue
		}
		res.Rotated++
	}
	if res.Rotated > 0 {
		s.PurgeCaches()
	}
	return res, nil
}

func (s *Store) Unit(id string) host.Unit {
	return host.Unit{
		ID: id,
		Start: func(ctx context.Context, res host.ResourceScope, _ host.TaskScope) error {
			if s == nil || s.broker == nil {
				return nil
			}
			unsub, err := s.broker.Subscribe(ctx, webhooksInvalidChannel, func(_ context.Context, _ []byte) {
				if s.subCache != nil {
					s.subCache.Purge()
				}
			})
			if err != nil {
				return err
			}
			return res.Defer("webhooks-subs-invalidation-unsub", func(context.Context) error {
				unsub()
				return nil
			})
		},
	}
}

func (s *Store) PurgeCaches() {
	if s == nil {
		return
	}
	if s.subCache != nil {
		s.subCache.Purge()
	}
	if s.broker != nil {
		pubCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		// Best-effort cross-node webhook subscription cache purge; local cache is already cleared.
		_ = s.broker.Publish(pubCtx, webhooksInvalidChannel, []byte(`{"purgeAll":true}`))
		cancel()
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

func (s *Store) authorizeScope(ctx context.Context, spaceID string, actor api.Actor) error {
	if actor.SuperAdmin {
		return nil
	}
	if strings.TrimSpace(spaceID) == "" {
		return api.ErrForbidden
	}
	if s.acl == nil {
		return api.ErrForbidden
	}
	dec, err := s.acl.Evaluate(ctx, ACLEvaluateInput{
		SpaceID:    spaceID,
		AccountID:  actor.AccountID,
		SuperAdmin: false,
	})
	if err != nil || !slices.Contains(dec.Capabilities, "manage_acl") {
		return api.ErrForbidden
	}
	return nil
}

func validateTargetURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", api.ErrInvalidInput
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", api.ErrInvalidInput
	}
	return u.String(), nil
}

func normalizeEvents(events []string) []string {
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

func matchesEvent(subEvents []string, evtType string) bool {
	for _, pattern := range subEvents {
		if pattern == "*" || pattern == evtType {
			return true
		}
		if strings.HasSuffix(pattern, ".*") {
			prefix := strings.TrimSuffix(pattern, "*")
			if strings.HasPrefix(evtType, prefix) {
				return true
			}
		}
	}
	return false
}

func generateWebhookSecret() string {
	buf := make([]byte, 32)
	_, _ = rand.Read(buf)
	return "whsec_" + base64.StdEncoding.EncodeToString(buf)
}

func (s *Store) List(ctx context.Context, spaceID string, actor api.Actor) ([]api.Subscription, error) {
	trimmedSpaceID := strings.TrimSpace(spaceID)
	if trimmedSpaceID == "" {
		return s.ListWithFilter(ctx, api.ListFilter{Scope: api.ScopeGlobal}, actor)
	}
	return s.ListWithFilter(ctx, api.ListFilter{Scope: api.ScopeSpace, SpaceID: trimmedSpaceID}, actor)
}

func (s *Store) ListWithFilter(ctx context.Context, in api.ListFilter, actor api.Actor) ([]api.Subscription, error) {
	scope := strings.ToLower(strings.TrimSpace(in.Scope))
	spaceID := strings.TrimSpace(in.SpaceID)
	if scope == "" {
		if spaceID != "" {
			scope = api.ScopeSpace
		} else {
			scope = api.ScopeGlobal
		}
	}
	authSpaceID := ""
	if scope == api.ScopeSpace && spaceID != "" {
		authSpaceID = spaceID
	}
	if err := s.authorizeScope(ctx, authSpaceID, actor); err != nil {
		return nil, err
	}
	var filter datastore.Filter
	switch scope {
	case api.ScopeGlobal:
		filter = datastore.Eq("scope", api.ScopeGlobal)
	case api.ScopeSpace:
		if spaceID != "" {
			filter = datastore.And(datastore.Eq("scope", api.ScopeSpace), datastore.Eq("spaceId", spaceID))
		} else {
			filter = datastore.Eq("scope", api.ScopeSpace)
		}
	case api.ScopeAll:
		if spaceID != "" {
			filter = datastore.Or(
				datastore.Eq("scope", api.ScopeGlobal),
				datastore.And(datastore.Eq("scope", api.ScopeSpace), datastore.Eq("spaceId", spaceID)),
			)
		} else {
			filter = datastore.All()
		}
	default:
		return nil, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	cur, err := st.Collection(colSubs).Find(ctx, filter, datastore.WithSort(datastore.SortKey{Field: "createdAt", Desc: true}))
	if err != nil {
		return nil, err
	}
	defer func() {
		// Release webhook subscription cursor after decoding list.
		_ = cur.Close(ctx)
	}()
	out := make([]api.Subscription, 0)
	for cur.Next(ctx) {
		var d subDoc
		if err := cur.Decode(&d); err != nil {
			continue
		}
		d.Secret = s.openSecret(d.WebhookID, d.Secret)
		out = append(out, toSub(d, false))
	}
	return out, cur.Err()
}

func (s *Store) Create(ctx context.Context, in api.CreateInput) (api.Subscription, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled {
		return api.Subscription{}, api.ErrDisabled
	}
	if err := s.authorizeScope(ctx, in.SpaceID, in.Actor); err != nil {
		return api.Subscription{}, err
	}
	targetURL, err := validateTargetURL(in.URL)
	if err != nil {
		return api.Subscription{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "Webhook"
	}
	st, err := s.ds()
	if err != nil {
		return api.Subscription{}, err
	}
	scope := "global"
	countFilter := datastore.Eq("scope", "global")
	limit := cfg.MaxGlobalSubscriptions
	if strings.TrimSpace(in.SpaceID) != "" {
		scope = "space"
		countFilter = datastore.And(datastore.Eq("scope", "space"), datastore.Eq("spaceId", in.SpaceID))
		limit = cfg.MaxSubscriptionsPerSpace
	}
	cnt, err := st.Collection(colSubs).Count(ctx, countFilter)
	if err != nil {
		return api.Subscription{}, err
	}
	if int(cnt) >= limit {
		return api.Subscription{}, api.ErrLimitReached
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	now := clock.Now(s.clock).UnixMilli()
	webhookID := "wh_" + randomHex(12)
	plainSecret := generateWebhookSecret()
	storedSecret, err := s.sealSecret(webhookID, plainSecret)
	if err != nil {
		return api.Subscription{}, err
	}
	doc := subDoc{
		WebhookID: webhookID,
		Scope:     scope,
		SpaceID:   strings.TrimSpace(in.SpaceID),
		Name:      name,
		URL:       targetURL,
		Secret:    storedSecret,
		Events:    normalizeEvents(in.Events),
		Enabled:   enabled,
		CreatedBy: in.Actor.AccountID,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := st.Collection(colSubs).Insert(ctx, doc); err != nil {
		return api.Subscription{}, err
	}
	s.PurgeCaches()
	doc.Secret = plainSecret
	return toSub(doc, true), nil
}

func (s *Store) Update(ctx context.Context, in api.UpdateInput) (api.Subscription, error) {
	if err := s.authorizeScope(ctx, in.SpaceID, in.Actor); err != nil {
		return api.Subscription{}, err
	}
	st, err := s.ds()
	if err != nil {
		return api.Subscription{}, err
	}
	filter := subFilter(in.SpaceID, in.WebhookID)
	now := clock.Now(s.clock).UnixMilli()
	upd := datastore.NewUpdate().Set("updatedAt", now)
	if in.Name != nil {
		if trimmed := strings.TrimSpace(*in.Name); trimmed != "" {
			upd = upd.Set("name", trimmed)
		}
	}
	if in.URL != nil {
		u, uErr := validateTargetURL(*in.URL)
		if uErr != nil {
			return api.Subscription{}, uErr
		}
		upd = upd.Set("url", u)
	}
	if len(in.Events) > 0 {
		upd = upd.Set("events", normalizeEvents(in.Events))
	}
	if in.Enabled != nil {
		upd = upd.Set("enabled", *in.Enabled)
		if *in.Enabled {
			upd = upd.Set("consecutiveFailures", 0).Set("lastError", "")
		}
	}
	var updated subDoc
	found, err := st.Collection(colSubs).FindOneAndUpdate(ctx, filter, upd, &updated, datastore.WithReturnAfter(true))
	if err != nil {
		return api.Subscription{}, err
	}
	if !found {
		return api.Subscription{}, api.ErrNotFound
	}
	s.PurgeCaches()
	updated.Secret = s.openSecret(updated.WebhookID, updated.Secret)
	return toSub(updated, false), nil
}

func (s *Store) Delete(ctx context.Context, spaceID, webhookID string, actor api.Actor) error {
	if err := s.authorizeScope(ctx, spaceID, actor); err != nil {
		return err
	}
	st, err := s.ds()
	if err != nil {
		return err
	}
	n, err := st.Collection(colSubs).DeleteOne(ctx, subFilter(spaceID, webhookID))
	if err != nil {
		return err
	}
	if n == 0 {
		return api.ErrNotFound
	}
	_, _ = st.Collection(colDeliveries).DeleteMany(ctx, datastore.Eq("webhookId", webhookID))
	s.PurgeCaches()
	return nil
}

func (s *Store) RotateSecret(ctx context.Context, spaceID, webhookID string, actor api.Actor) (api.Subscription, error) {
	if err := s.authorizeScope(ctx, spaceID, actor); err != nil {
		return api.Subscription{}, err
	}
	st, err := s.ds()
	if err != nil {
		return api.Subscription{}, err
	}
	now := clock.Now(s.clock).UnixMilli()
	newSecret := generateWebhookSecret()
	storedSecret, err := s.sealSecret(webhookID, newSecret)
	if err != nil {
		return api.Subscription{}, err
	}
	var updated subDoc
	found, err := st.Collection(colSubs).FindOneAndUpdate(
		ctx,
		subFilter(spaceID, webhookID),
		datastore.NewUpdate().Set("secret", storedSecret).Set("updatedAt", now),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.Subscription{}, err
	}
	if !found {
		return api.Subscription{}, api.ErrNotFound
	}
	s.PurgeCaches()
	updated.Secret = newSecret
	return toSub(updated, true), nil
}

func (s *Store) SendTest(ctx context.Context, spaceID, webhookID string, actor api.Actor) (api.Delivery, error) {
	if err := s.authorizeScope(ctx, spaceID, actor); err != nil {
		return api.Delivery{}, err
	}
	st, err := s.ds()
	if err != nil {
		return api.Delivery{}, err
	}
	var sub subDoc
	found, err := st.Collection(colSubs).FindOne(ctx, subFilter(spaceID, webhookID), &sub)
	if err != nil {
		return api.Delivery{}, err
	}
	if !found {
		return api.Delivery{}, api.ErrNotFound
	}
	now := clock.Now(s.clock).UnixMilli()
	payloadBytes, _ := json.Marshal(map[string]any{
		"id":         "evt_test_" + randomHex(6),
		"type":       "webhook.test",
		"spaceId":    sub.SpaceID,
		"occurredAt": time.UnixMilli(now).UTC().Format(time.RFC3339),
		"data":       map[string]any{"message": "Kanri webhook connectivity test"},
	})
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	del := deliveryDoc{
		DeliveryID:  "del_" + randomHex(12),
		WebhookID:   sub.WebhookID,
		EventID:     "evt_test_" + randomHex(6),
		EventType:   "webhook.test",
		PayloadJSON: string(payloadBytes),
		Status:      api.StatusPending,
		CreatedAt:   now,
		ExpireDate:  time.UnixMilli(now).UTC().Add(time.Duration(cfg.DeliveryRetentionDays) * 24 * time.Hour),
	}
	_ = st.Collection(colDeliveries).Insert(ctx, del)
	out, _ := s.deliverOnce(ctx, sub, del)
	return toDelivery(out), nil
}

func isValidDeliveryStatus(status string) bool {
	switch status {
	case api.StatusPending, api.StatusSucceeded, api.StatusFailed, api.StatusDeadLetter:
		return true
	default:
		return false
	}
}

func (s *Store) ListDeliveries(ctx context.Context, spaceID, webhookID string, page, pageSize int, actor api.Actor, filters ...api.DeliveryFilter) ([]api.Delivery, int64, error) {
	if err := s.authorizeScope(ctx, spaceID, actor); err != nil {
		return nil, 0, err
	}
	var statusFilter, eventTypeFilter string
	for _, flt := range filters {
		if v := strings.ToLower(strings.TrimSpace(flt.Status)); v != "" {
			statusFilter = v
		}
		if v := strings.TrimSpace(flt.EventType); v != "" {
			eventTypeFilter = v
		}
	}
	if statusFilter != "" && !isValidDeliveryStatus(statusFilter) {
		return nil, 0, api.ErrInvalidInput
	}
	st, err := s.ds()
	if err != nil {
		return nil, 0, err
	}
	var sub subDoc
	found, err := st.Collection(colSubs).FindOne(ctx, subFilter(spaceID, webhookID), &sub)
	if err != nil {
		return nil, 0, err
	}
	if !found {
		return nil, 0, api.ErrNotFound
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	preds := []datastore.Filter{datastore.Eq("webhookId", webhookID)}
	if statusFilter != "" {
		preds = append(preds, datastore.Eq("status", statusFilter))
	}
	if eventTypeFilter != "" {
		preds = append(preds, datastore.Eq("eventType", eventTypeFilter))
	}
	f := datastore.And(preds...)
	total, err := st.Collection(colDeliveries).Count(ctx, f)
	if err != nil {
		return nil, 0, err
	}
	cur, err := st.Collection(colDeliveries).Find(
		ctx,
		f,
		datastore.WithSort(datastore.SortKey{Field: "createdAt", Desc: true}),
		datastore.WithSkip(int64((page-1)*pageSize)),
		datastore.WithLimit(int64(pageSize)),
	)
	if err != nil {
		return nil, 0, err
	}
	defer func() {
		// Release webhook delivery cursor after loading page.
		_ = cur.Close(ctx)
	}()
	items := make([]api.Delivery, 0)
	for cur.Next(ctx) {
		var d deliveryDoc
		if err := cur.Decode(&d); err != nil {
			continue
		}
		items = append(items, toDelivery(d))
	}
	return items, total, cur.Err()
}

func (s *Store) Redeliver(ctx context.Context, spaceID, webhookID, deliveryID string, actor api.Actor) (api.Delivery, error) {
	if err := s.authorizeScope(ctx, spaceID, actor); err != nil {
		return api.Delivery{}, err
	}
	st, err := s.ds()
	if err != nil {
		return api.Delivery{}, err
	}
	var sub subDoc
	found, err := st.Collection(colSubs).FindOne(ctx, subFilter(spaceID, webhookID), &sub)
	if err != nil {
		return api.Delivery{}, err
	}
	if !found {
		return api.Delivery{}, api.ErrNotFound
	}
	var orig deliveryDoc
	found, err = st.Collection(colDeliveries).FindOne(
		ctx,
		datastore.And(datastore.Eq("webhookId", webhookID), datastore.Eq("deliveryId", deliveryID)),
		&orig,
	)
	if err != nil {
		return api.Delivery{}, err
	}
	if !found {
		return api.Delivery{}, api.ErrNotFound
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	now := clock.Now(s.clock).UnixMilli()
	next := deliveryDoc{
		DeliveryID:  "del_" + randomHex(12),
		WebhookID:   sub.WebhookID,
		EventID:     orig.EventID,
		EventType:   orig.EventType,
		PayloadJSON: orig.PayloadJSON,
		Status:      api.StatusPending,
		CreatedAt:   now,
		ExpireDate:  time.UnixMilli(now).UTC().Add(time.Duration(cfg.DeliveryRetentionDays) * 24 * time.Hour),
	}
	if err := st.Collection(colDeliveries).Insert(ctx, next); err != nil {
		return api.Delivery{}, err
	}
	// Remote delivery failure is persisted in out.Status and out.ErrorMessage for caller inspection.
	out, _ := s.deliverOnce(ctx, sub, next)
	return toDelivery(out), nil
}

type deliverJobPayload struct {
	WebhookID  string `json:"webhookId"`
	DeliveryID string `json:"deliveryId"`
}

func (s *Store) activeSubscriptions(ctx context.Context, st datastore.Store) ([]subDoc, error) {
	load := func(loadCtx context.Context) ([]subDoc, error) {
		return datastore.FindAll[subDoc](loadCtx, st.Collection(colSubs), datastore.Eq("enabled", true))
	}
	if s.subCache == nil {
		return load(ctx)
	}
	return hotcache.GetOrLoad(ctx, s.subCache, "enabled", load)
}

func (s *Store) HandleDomainEvent(ctx context.Context, evt domainevents.Event) error {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.Enabled {
		return nil
	}
	st, err := s.ds()
	if err != nil {
		return nil
	}
	subs, err := s.activeSubscriptions(ctx, st)
	if err != nil {
		return err
	}
	if len(subs) == 0 {
		return nil
	}

	now := evt.OccurredAt
	if now <= 0 {
		now = clock.Now(s.clock).UnixMilli()
	}
	evtID := evt.ID
	if evtID == "" {
		evtID = "evt_" + randomHex(12)
	}
	var matched []subDoc
	for _, sub := range subs {
		if sub.Scope == "space" && (evt.SpaceID == "" || sub.SpaceID != evt.SpaceID) {
			continue
		}
		if sub.Scope != "global" && sub.Scope != "space" {
			continue
		}
		if !matchesEvent(sub.Events, evt.Type) {
			continue
		}
		matched = append(matched, sub)
	}
	if len(matched) == 0 {
		return nil
	}
	payloadBytes, _ := json.Marshal(map[string]any{
		"id":             evtID,
		"type":           evt.Type,
		"spaceId":        evt.SpaceID,
		"nodeId":         evt.NodeID,
		"actorAccountId": evt.ActorAccountID,
		"occurredAt":     time.UnixMilli(now).UTC().Format(time.RFC3339),
		"data":           evt.Payload,
	})

	type queuedDelivery struct {
		sub subDoc
		del deliveryDoc
	}
	deliveries := make([]queuedDelivery, 0, len(matched))
	batchDocs := make([]any, 0, len(matched))
	expireDate := time.UnixMilli(now).UTC().Add(time.Duration(cfg.DeliveryRetentionDays) * 24 * time.Hour)
	for _, sub := range matched {
		del := deliveryDoc{
			DeliveryID:  "del_" + randomHex(12),
			WebhookID:   sub.WebhookID,
			EventID:     evtID,
			EventType:   evt.Type,
			PayloadJSON: string(payloadBytes),
			Status:      api.StatusPending,
			CreatedAt:   now,
			ExpireDate:  expireDate,
		}
		deliveries = append(deliveries, queuedDelivery{sub: sub, del: del})
		batchDocs = append(batchDocs, del)
	}
	if err := datastore.InsertBatch(ctx, st, colDeliveries, batchDocs); err != nil {
		return err
	}
	for _, item := range deliveries {
		jobRaw, _ := json.Marshal(deliverJobPayload{WebhookID: item.sub.WebhookID, DeliveryID: item.del.DeliveryID})
		if s.enqueuer != nil {
			_, _ = s.enqueuer.Enqueue(ctx, jobs.Request{
				Queue:       jobs.QueueGeneral,
				Kind:        "webhook.deliver",
				DedupeKey:   "webhook.del:" + item.del.DeliveryID,
				Payload:     jobRaw,
				MaxAttempts: cfg.MaxRetries,
			})
		} else {
			_, _ = s.deliverOnce(ctx, item.sub, item.del)
		}
	}
	return nil
}

func (s *Store) ExecuteDeliveryJob(ctx context.Context, payload []byte) error {
	var p deliverJobPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	st, err := s.ds()
	if err != nil {
		return err
	}
	var sub subDoc
	found, err := st.Collection(colSubs).FindOne(ctx, datastore.Eq("webhookId", p.WebhookID), &sub)
	if err != nil || !found || !sub.Enabled {
		return nil
	}
	var del deliveryDoc
	found, err = st.Collection(colDeliveries).FindOne(ctx, datastore.Eq("deliveryId", p.DeliveryID), &del)
	if err != nil || !found {
		return nil
	}
	out, dErr := s.deliverOnce(ctx, sub, del)
	if dErr != nil || out.Status != api.StatusSucceeded {
		return errors.New("webhook delivery failed")
	}
	return nil
}

func (s *Store) deliverOnce(ctx context.Context, sub subDoc, del deliveryDoc) (deliveryDoc, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	receipt, sendErr := s.sender.Send(ctx, delivery.Attempt{
		URL:                      sub.URL,
		Secret:                   s.openSecret(sub.WebhookID, sub.Secret),
		DeliveryID:               del.DeliveryID,
		EventType:                del.EventType,
		Payload:                  []byte(del.PayloadJSON),
		Timestamp:                clock.Now(s.clock),
		Timeout:                  time.Duration(cfg.DeliveryTimeoutSeconds) * time.Second,
		AllowedInternalCIDRs:     cfg.AllowedInternalCIDRs,
		AllowHTTPForAllowedCIDRs: cfg.AllowHTTPForAllowedCIDRs,
	})
	now := clock.Now(s.clock).UnixMilli()
	del.Attempts++
	del.StatusCode = receipt.StatusCode
	del.DurationMs = receipt.Duration.Milliseconds()
	del.ResponseSnip = receipt.ResponseSnippet
	del.ErrorMessage = ""
	del.CompletedAt = &now
	if sendErr == nil {
		del.Status = api.StatusSucceeded
	} else {
		del.Status = api.StatusFailed
		del.ErrorMessage = sendErr.Error()
	}

	if st, err := s.ds(); err == nil {
		_, _ = st.Collection(colDeliveries).UpdateOne(
			ctx,
			datastore.Eq("deliveryId", del.DeliveryID),
			datastore.NewUpdate().
				Set("status", del.Status).
				Set("attempts", del.Attempts).
				Set("statusCode", del.StatusCode).
				Set("durationMs", del.DurationMs).
				Set("responseSnip", del.ResponseSnip).
				Set("errorMessage", del.ErrorMessage).
				Set("completedAt", now),
		)
		if sendErr == nil {
			if sub.ConsecutiveFailures > 0 || sub.LastError != "" {
				_, _ = st.Collection(colSubs).UpdateOne(
					ctx,
					datastore.Eq("webhookId", sub.WebhookID),
					datastore.NewUpdate().Set("consecutiveFailures", 0).Set("lastError", "").Set("updatedAt", now),
				)
			}
		} else {
			nextFail := sub.ConsecutiveFailures + 1
			upd := datastore.NewUpdate().
				Set("consecutiveFailures", nextFail).
				Set("lastError", del.ErrorMessage).
				Set("updatedAt", now)
			autoDisabled := false
			if cfg.AutoDisableAfterFailures > 0 && nextFail >= cfg.AutoDisableAfterFailures {
				upd = upd.Set("enabled", false)
				autoDisabled = true
			}
			_, _ = st.Collection(colSubs).UpdateOne(ctx, datastore.Eq("webhookId", sub.WebhookID), upd)
			if autoDisabled {
				s.PurgeCaches()
			}
		}
	}
	return del, sendErr
}

func subFilter(spaceID, webhookID string) datastore.Filter {
	if strings.TrimSpace(spaceID) == "" {
		return datastore.And(datastore.Eq("scope", "global"), datastore.Eq("webhookId", webhookID))
	}
	return datastore.And(datastore.Eq("scope", "space"), datastore.Eq("spaceId", spaceID), datastore.Eq("webhookId", webhookID))
}

func toSub(d subDoc, includeSecret bool) api.Subscription {
	evts := d.Events
	if evts == nil {
		evts = []string{}
	}
	prefix := d.Secret
	if len(prefix) > 12 {
		prefix = prefix[:12] + "..."
	}
	out := api.Subscription{
		WebhookID:           d.WebhookID,
		Scope:               d.Scope,
		SpaceID:             d.SpaceID,
		Name:                d.Name,
		URL:                 d.URL,
		SecretPrefix:        prefix,
		Events:              evts,
		Enabled:             d.Enabled,
		ConsecutiveFailures: d.ConsecutiveFailures,
		LastError:           d.LastError,
		CreatedBy:           d.CreatedBy,
		CreatedAt:           d.CreatedAt,
		UpdatedAt:           d.UpdatedAt,
	}
	if includeSecret {
		out.Secret = d.Secret
	}
	return out
}

func toDelivery(d deliveryDoc) api.Delivery {
	return api.Delivery{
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
		CreatedAt:    d.CreatedAt,
		CompletedAt:  d.CompletedAt,
	}
}

func randomHex(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}
