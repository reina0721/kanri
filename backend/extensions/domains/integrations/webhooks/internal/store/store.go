package store

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/extensions/domains/integrations/webhooks/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/integrations/webhooks/internal/config"
	swh "github.com/standard-webhooks/standard-webhooks/libraries/go"
)

const (
	OwnerID       = "domains.webhooks"
	colSubs       = "webhook_subscriptions"
	colDeliveries = "webhook_deliveries"
)

// Structural cross-leaf ports (unnamed struct aliases, zero cross-leaf Go imports).

type SafeHTTPClient interface {
	DoWithPolicy(req *http.Request, allowedCIDRs []string, allowHTTPForAllowed bool) (*http.Response, error)
}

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
	CreatedAt    int64  `ds:"createdAt"`
	CompletedAt  *int64 `ds:"completedAt,omitempty"`
}

func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "integrations",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{colSubs, colDeliveries},
		Order:       54,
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
			},
		},
	}
}

type Deps struct {
	Handle     datastore.Handle
	HTTPClient SafeHTTPClient
	ACL        ACLEvaluator
	Enqueuer   jobs.Enqueuer
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
}

type Store struct {
	handle     datastore.Handle
	httpClient SafeHTTPClient
	acl        ACLEvaluator
	enqueuer   jobs.Enqueuer
	runtimeCfg runtimecfg.Reader
	clock      clock.Source
}

func New(d Deps) *Store {
	return &Store{
		handle:     d.Handle,
		httpClient: d.HTTPClient,
		acl:        d.ACL,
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
	if err := s.authorizeScope(ctx, spaceID, actor); err != nil {
		return nil, err
	}
	st, err := s.ds()
	if err != nil {
		return nil, err
	}
	var filter datastore.Filter
	if strings.TrimSpace(spaceID) == "" {
		filter = datastore.Eq("scope", "global")
	} else {
		filter = datastore.And(datastore.Eq("scope", "space"), datastore.Eq("spaceId", spaceID))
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
	doc := subDoc{
		WebhookID: "wh_" + randomHex(12),
		Scope:     scope,
		SpaceID:   strings.TrimSpace(in.SpaceID),
		Name:      name,
		URL:       targetURL,
		Secret:    generateWebhookSecret(),
		Events:    normalizeEvents(in.Events),
		Enabled:   enabled,
		CreatedBy: in.Actor.AccountID,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := st.Collection(colSubs).Insert(ctx, doc); err != nil {
		return api.Subscription{}, err
	}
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
	var updated subDoc
	found, err := st.Collection(colSubs).FindOneAndUpdate(
		ctx,
		subFilter(spaceID, webhookID),
		datastore.NewUpdate().Set("secret", newSecret).Set("updatedAt", now),
		&updated,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.Subscription{}, err
	}
	if !found {
		return api.Subscription{}, api.ErrNotFound
	}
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
	del := deliveryDoc{
		DeliveryID:  "del_" + randomHex(12),
		WebhookID:   sub.WebhookID,
		EventID:     "evt_test_" + randomHex(6),
		EventType:   "webhook.test",
		PayloadJSON: string(payloadBytes),
		Status:      api.StatusPending,
		CreatedAt:   now,
	}
	_ = st.Collection(colDeliveries).Insert(ctx, del)
	out, _ := s.deliverOnce(ctx, sub, del)
	return toDelivery(out), nil
}

func (s *Store) ListDeliveries(ctx context.Context, spaceID, webhookID string, page, pageSize int, actor api.Actor) ([]api.Delivery, int64, error) {
	if err := s.authorizeScope(ctx, spaceID, actor); err != nil {
		return nil, 0, err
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
	f := datastore.Eq("webhookId", webhookID)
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
	now := clock.Now(s.clock).UnixMilli()
	next := deliveryDoc{
		DeliveryID:  "del_" + randomHex(12),
		WebhookID:   sub.WebhookID,
		EventID:     orig.EventID,
		EventType:   orig.EventType,
		PayloadJSON: orig.PayloadJSON,
		Status:      api.StatusPending,
		CreatedAt:   now,
	}
	_ = st.Collection(colDeliveries).Insert(ctx, next)
	out, _ := s.deliverOnce(ctx, sub, next)
	return toDelivery(out), nil
}

type deliverJobPayload struct {
	WebhookID  string `json:"webhookId"`
	DeliveryID string `json:"deliveryId"`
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
	var scopeFilter datastore.Filter
	if evt.SpaceID != "" {
		scopeFilter = datastore.Or(
			datastore.Eq("scope", "global"),
			datastore.And(datastore.Eq("scope", "space"), datastore.Eq("spaceId", evt.SpaceID)),
		)
	} else {
		scopeFilter = datastore.Eq("scope", "global")
	}
	cur, err := st.Collection(colSubs).Find(ctx, datastore.And(datastore.Eq("enabled", true), scopeFilter))
	if err != nil {
		return err
	}
	defer func() {
		// Release webhook fanout cursor after enqueueing matching subscriptions.
		_ = cur.Close(ctx)
	}()

	now := evt.OccurredAt
	if now <= 0 {
		now = clock.Now(s.clock).UnixMilli()
	}
	evtID := evt.ID
	if evtID == "" {
		evtID = "evt_" + randomHex(12)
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

	for cur.Next(ctx) {
		var sub subDoc
		if err := cur.Decode(&sub); err != nil {
			continue
		}
		if !matchesEvent(sub.Events, evt.Type) {
			continue
		}
		del := deliveryDoc{
			DeliveryID:  "del_" + randomHex(12),
			WebhookID:   sub.WebhookID,
			EventID:     evtID,
			EventType:   evt.Type,
			PayloadJSON: string(payloadBytes),
			Status:      api.StatusPending,
			CreatedAt:   now,
		}
		_ = st.Collection(colDeliveries).Insert(ctx, del)
		jobRaw, _ := json.Marshal(deliverJobPayload{WebhookID: sub.WebhookID, DeliveryID: del.DeliveryID})
		if s.enqueuer != nil {
			_, _ = s.enqueuer.Enqueue(ctx, jobs.Request{
				Queue:       jobs.QueueGeneral,
				Kind:        "webhook.deliver",
				DedupeKey:   "webhook.del:" + del.DeliveryID,
				Payload:     jobRaw,
				MaxAttempts: cfg.MaxRetries,
			})
		} else {
			_, _ = s.deliverOnce(ctx, sub, del)
		}
	}
	return cur.Err()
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
	if err != nil || !found {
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

// SignPayload generates Standard Webhooks headers (`webhook-id`, `webhook-timestamp`,
// `webhook-signature`) and `X-Kanri-Signature-256` HMAC-SHA256 hex digest.
func SignPayload(secret, msgID string, ts time.Time, payload []byte) (stdSig string, sha256Hex string, err error) {
	wh, err := swh.NewWebhook(secret)
	if err != nil {
		return "", "", err
	}
	stdSig, err = wh.Sign(msgID, ts, payload)
	if err != nil {
		return "", "", err
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	sha256Hex = "sha256=" + hex.EncodeToString(mac.Sum(nil))
	return stdSig, sha256Hex, nil
}

func (s *Store) deliverOnce(ctx context.Context, sub subDoc, del deliveryDoc) (deliveryDoc, error) {
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	now := clock.Now(s.clock)
	payload := []byte(del.PayloadJSON)

	stdSig, hexSig, sigErr := SignPayload(sub.Secret, del.DeliveryID, now, payload)
	if sigErr != nil {
		return s.recordDeliveryResult(ctx, sub, del, 0, 0, "", sigErr.Error(), false, cfg)
	}
	if s.httpClient == nil {
		return s.recordDeliveryResult(ctx, sub, del, 0, 0, "", "outbound safe http client unavailable", false, cfg)
	}
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(cfg.DeliveryTimeoutSeconds)*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, sub.URL, bytes.NewReader(payload))
	if err != nil {
		return s.recordDeliveryResult(ctx, sub, del, 0, 0, "", err.Error(), false, cfg)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Kanri-Webhooks/1.0")
	req.Header.Set("webhook-id", del.DeliveryID)
	req.Header.Set("webhook-timestamp", strconv.FormatInt(now.Unix(), 10))
	req.Header.Set("webhook-signature", stdSig)
	req.Header.Set("X-Kanri-Event", del.EventType)
	req.Header.Set("X-Kanri-Delivery", del.DeliveryID)
	req.Header.Set("X-Kanri-Signature-256", hexSig)

	start := time.Now()
	resp, err := s.httpClient.DoWithPolicy(req, cfg.AllowedInternalCIDRs, cfg.AllowHTTPForAllowedCIDRs)
	durMs := time.Since(start).Milliseconds()
	if err != nil {
		return s.recordDeliveryResult(ctx, sub, del, 0, durMs, "", err.Error(), false, cfg)
	}
	defer func() {
		// Release webhook target HTTP response body after reading snippet.
		_ = resp.Body.Close()
	}()
	snipBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	ok := resp.StatusCode >= 200 && resp.StatusCode < 300
	errMsg := ""
	if !ok {
		errMsg = "non-2xx response status " + strconv.Itoa(resp.StatusCode)
	}
	return s.recordDeliveryResult(ctx, sub, del, resp.StatusCode, durMs, string(snipBytes), errMsg, ok, cfg)
}

func (s *Store) recordDeliveryResult(ctx context.Context, sub subDoc, del deliveryDoc, statusCode int, durMs int64, snip, errMsg string, ok bool, cfg cfgpkg.Settings) (deliveryDoc, error) {
	now := clock.Now(s.clock).UnixMilli()
	del.Attempts++
	del.StatusCode = statusCode
	del.DurationMs = durMs
	del.ResponseSnip = snip
	del.ErrorMessage = errMsg
	del.CompletedAt = &now
	if ok {
		del.Status = api.StatusSucceeded
	} else {
		del.Status = api.StatusFailed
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
		if ok {
			_, _ = st.Collection(colSubs).UpdateOne(
				ctx,
				datastore.Eq("webhookId", sub.WebhookID),
				datastore.NewUpdate().Set("consecutiveFailures", 0).Set("lastError", "").Set("updatedAt", now),
			)
		} else {
			nextFail := sub.ConsecutiveFailures + 1
			upd := datastore.NewUpdate().
				Set("consecutiveFailures", nextFail).
				Set("lastError", errMsg).
				Set("updatedAt", now)
			if cfg.AutoDisableAfterFailures > 0 && nextFail >= cfg.AutoDisableAfterFailures {
				upd = upd.Set("enabled", false)
			}
			_, _ = st.Collection(colSubs).UpdateOne(ctx, datastore.Eq("webhookId", sub.WebhookID), upd)
		}
	}
	if !ok {
		return del, errors.New(errMsg)
	}
	return del, nil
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
