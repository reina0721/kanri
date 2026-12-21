package bus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/kernel/host"
)

const (
	OwnerID          = "platform.domainevents"
	OutboxCollection = "domain-events-outbox"
	outboxWakeTopic  = "domainevents:outbox:wake"

	outboxStatusPending    = "pending"
	outboxStatusProcessing = "processing"
	outboxStatusDelivered  = "delivered"
	outboxStatusDeadLetter = "dead_letter"

	defaultOutboxLease = 30 * time.Second
)

type outboxDocument struct {
	EventID            string     `ds:"eventId" json:"eventId"`
	EventType          string     `ds:"eventType" json:"eventType"`
	SpaceID            string     `ds:"spaceId,omitempty" json:"spaceId,omitempty"`
	NodeID             string     `ds:"nodeId,omitempty" json:"nodeId,omitempty"`
	ActorAccountID     string     `ds:"actorAccountId,omitempty" json:"actorAccountId,omitempty"`
	OccurredAt         int64      `ds:"occurredAt" json:"occurredAt"`
	PayloadJSON        string     `ds:"payloadJson,omitempty" json:"payloadJson,omitempty"`
	ProfileScope       string     `ds:"profileScope,omitempty" json:"profileScope,omitempty"`
	ExpectedListeners  []string   `ds:"expectedListeners,omitempty" json:"expectedListeners,omitempty"`
	Status             string     `ds:"status" json:"status"`
	Attempts           int        `ds:"attempts" json:"attempts"`
	MaxAttempts        int        `ds:"maxAttempts" json:"maxAttempts"`
	DeliveredListeners []string   `ds:"deliveredListeners,omitempty" json:"deliveredListeners,omitempty"`
	LastError          string     `ds:"lastError,omitempty" json:"lastError,omitempty"`
	NextAttemptAt      time.Time  `ds:"nextAttemptAt" json:"nextAttemptAt"`
	LeaseUntil         *time.Time `ds:"leaseUntil,omitempty" json:"leaseUntil,omitempty"`
	CreatedAt          time.Time  `ds:"createdAt" json:"createdAt"`
	UpdatedAt          time.Time  `ds:"updatedAt" json:"updatedAt"`
	ExpiresAt          *time.Time `ds:"expiresAt,omitempty" json:"expiresAt,omitempty"`
}

// Schemas returns the datastore schema specification for the transactional event outbox.
func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: OutboxCollection,
			Indexes: []datastore.IndexSpec{
				{
					Name:   "eventId_1",
					Keys:   []datastore.IndexKey{{Field: "eventId"}},
					Unique: true,
				},
				{
					Name: "status_1_nextAttemptAt_1_createdAt_1",
					Keys: []datastore.IndexKey{
						{Field: "status"},
						{Field: "nextAttemptAt"},
						{Field: "createdAt"},
					},
				},
				{
					Name:        "expiresAt_ttl_1",
					Keys:        []datastore.IndexKey{{Field: "expiresAt"}},
					TTL:         true,
					ExpireAfter: 0,
				},
			},
		},
	}
}

// Descriptor returns the storage.descriptors@1 declaration for platform.domainevents.
func Descriptor() storage.DomainDescriptor {
	return storage.DomainDescriptor{
		OwnerID:     OwnerID,
		Group:       "platform",
		DefaultRole: storage.RoleData,
		Needs:       []storage.StoreKind{storage.KindDatastore},
		Collections: []string{OutboxCollection},
		Order:       6,
	}.WithSchemas(Schemas(), nil)
}

// SettingsProviders collects passive outbox settings providers during assembly.
type SettingsProviders struct {
	mu    sync.RWMutex
	items []domainevents.SettingsProvider
	seen  map[string]struct{}
}

// NewSettingsProviders creates an empty outbox settings provider collector.
func NewSettingsProviders() *SettingsProviders {
	return &SettingsProviders{seen: make(map[string]struct{})}
}

// ProviderID returns the stable slot contribution identity.
func (*SettingsProviders) ProviderID(item domainevents.SettingsProvider) string {
	return item.ID
}

// AddSettingsProvider registers one passive outbox settings provider.
func (p *SettingsProviders) AddSettingsProvider(item domainevents.SettingsProvider) error {
	id := strings.TrimSpace(item.ID)
	if id == "" || item.Load == nil {
		return errors.New("domainevents settings provider requires id and load callback")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, exists := p.seen[id]; exists {
		return fmt.Errorf("duplicate domainevents settings provider %q", id)
	}
	p.seen[id] = struct{}{}
	p.items = append(p.items, domainevents.SettingsProvider{ID: id, Load: item.Load})
	return nil
}

func (p *SettingsProviders) load(ctx context.Context) domainevents.OutboxSettings {
	def := domainevents.DefaultOutboxSettings()
	if p == nil {
		return def
	}
	p.mu.RLock()
	items := slices.Clone(p.items)
	p.mu.RUnlock()
	for _, item := range items {
		cfg, found, err := item.Load(ctx)
		if err == nil && found {
			return normalizeOutboxSettings(cfg)
		}
	}
	return def
}

func normalizeOutboxSettings(in domainevents.OutboxSettings) domainevents.OutboxSettings {
	def := domainevents.DefaultOutboxSettings()
	if in.PollIntervalMs < 100 {
		in.PollIntervalMs = def.PollIntervalMs
	}
	if in.PollIntervalMs > 60000 {
		in.PollIntervalMs = 60000
	}
	if in.BatchSize < 1 {
		in.BatchSize = def.BatchSize
	}
	if in.BatchSize > 500 {
		in.BatchSize = 500
	}
	if in.MaxAttempts < 1 {
		in.MaxAttempts = def.MaxAttempts
	}
	if in.MaxAttempts > 50 {
		in.MaxAttempts = 50
	}
	if in.RetentionDays < 1 {
		in.RetentionDays = def.RetentionDays
	}
	if in.RetentionDays > 365 {
		in.RetentionDays = 365
	}
	if in.DeadLetterMaxKeep < 1 {
		in.DeadLetterMaxKeep = def.DeadLetterMaxKeep
	}
	return in
}

func (b *Bus) SetSettingsProviders(p *SettingsProviders) {
	b.providers.Store(p)
}

func (b *Bus) effectiveSettings(ctx context.Context) domainevents.OutboxSettings {
	if p := b.providers.Load(); p != nil {
		return p.load(ctx)
	}
	return domainevents.DefaultOutboxSettings()
}

func (b *Bus) signalWake() {
	select {
	case b.wakeCh <- struct{}{}:
	default:
	}
}

func (b *Bus) publishWakeNotice(ctx context.Context) {
	b.signalWake()
	if b.broker != nil {
		// Best-effort pub/sub wakeup across replicas; relay polling guarantees eventual delivery.
		_ = b.broker.Publish(ctx, outboxWakeTopic, []byte("1"))
	}
}

func (b *Bus) matchingListenerIDs(eventType string) []string {
	listeners := b.listeners.snapshot()
	var ids []string
	for _, l := range listeners {
		if len(l.EventTypes) > 0 && !slices.Contains(l.EventTypes, eventType) {
			continue
		}
		ids = append(ids, l.ID)
	}
	return ids
}

func (b *Bus) persistOutbox(ctx context.Context, evt domainevents.Event, cfg domainevents.OutboxSettings) error {
	st, err := b.handle.Store()
	if err != nil {
		return err
	}
	var payloadJSON string
	if len(evt.Payload) > 0 {
		raw, mErr := json.Marshal(evt.Payload)
		if mErr != nil {
			return mErr
		}
		payloadJSON = string(raw)
	}
	now := clock.Now(b.clock).UTC()
	doc := outboxDocument{
		EventID:           evt.ID,
		EventType:         evt.Type,
		SpaceID:           evt.SpaceID,
		NodeID:            evt.NodeID,
		ActorAccountID:    evt.ActorAccountID,
		OccurredAt:        evt.OccurredAt,
		PayloadJSON:       payloadJSON,
		ProfileScope:      b.profileScope,
		ExpectedListeners: b.matchingListenerIDs(evt.Type),
		Status:            outboxStatusPending,
		Attempts:          0,
		MaxAttempts:       cfg.MaxAttempts,
		NextAttemptAt:     now,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := st.Collection(OutboxCollection).Insert(ctx, doc); err != nil {
		if errors.Is(err, datastore.ErrDuplicateKey) {
			return nil
		}
		return err
	}
	if st.InTx(ctx) {
		datastore.AfterCommit(ctx, func() {
			wakeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			b.publishWakeNotice(wakeCtx)
		})
	} else {
		wakeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		b.publishWakeNotice(wakeCtx)
	}
	if b.observer != nil {
		b.observer.Record(ctx, telemetry.Sample{
			Signal:    "domainevents.outbox",
			Operation: "enqueue",
			Outcome:   "ok",
		})
	}
	return nil
}

// FlushOnce claims and dispatches up to one batch of due outbox events.
// Returns the number of events processed in this batch.
func (b *Bus) FlushOnce(ctx context.Context) (int, error) {
	if b.handle == nil {
		return 0, nil
	}
	st, err := b.handle.Store()
	if err != nil {
		return 0, err
	}
	cfg := b.effectiveSettings(ctx)
	col := st.Collection(OutboxCollection)
	now := clock.Now(b.clock).UTC()

	dueFilter := datastore.Or(
		datastore.And(
			datastore.Eq("status", outboxStatusPending),
			datastore.Lte("nextAttemptAt", now),
		),
		datastore.And(
			datastore.Eq("status", outboxStatusProcessing),
			datastore.Exists("leaseUntil", true),
			datastore.Lte("leaseUntil", now),
		),
	)
	docs, err := datastore.FindAll[outboxDocument](
		ctx,
		col,
		dueFilter,
		datastore.WithSort(datastore.Asc("nextAttemptAt"), datastore.Asc("createdAt")),
		datastore.WithLimit(int64(cfg.BatchSize)),
		datastore.WithPrimaryRead(),
	)
	if err != nil || len(docs) == 0 {
		return 0, err
	}

	processed := 0
	leaseDur := b.leaseDuration
	if leaseDur <= 0 {
		leaseDur = defaultOutboxLease
	}
	for _, candidate := range docs {
		if ctx.Err() != nil {
			break
		}
		// Skip events scoped exclusively to another profile.
		if candidate.ProfileScope != "" && b.profileScope != "" && candidate.ProfileScope != b.profileScope {
			continue
		}
		// Skip claiming if this process has no pending local listeners for an event that still awaits other listeners.
		if !b.hasActionableListeners(candidate) {
			continue
		}
		claimTime := clock.Now(b.clock).UTC()
		leaseUntil := claimTime.Add(leaseDur)
		var claimed outboxDocument
		ok, claimErr := col.FindOneAndUpdate(
			ctx,
			datastore.And(datastore.Eq("eventId", candidate.EventID), dueFilter),
			datastore.NewUpdate().
				Set("status", outboxStatusProcessing).
				Set("leaseUntil", leaseUntil).
				Inc("attempts", 1).
				Set("updatedAt", claimTime),
			&claimed,
			datastore.WithReturnAfter(true),
		)
		if claimErr != nil || !ok {
			continue
		}
		processed++
		b.dispatchOutboxDoc(ctx, col, claimed, cfg)
	}
	return processed, nil
}

func (b *Bus) hasActionableListeners(doc outboxDocument) bool {
	localIDs := b.matchingListenerIDs(doc.EventType)
	// If any local listener hasn't delivered this event yet, this process can make progress.
	for _, id := range localIDs {
		if !slices.Contains(doc.DeliveredListeners, id) {
			return true
		}
	}
	// If expected listeners exist and some are still missing locally, do not claim & prematurely close!
	for _, expID := range doc.ExpectedListeners {
		if !slices.Contains(doc.DeliveredListeners, expID) {
			return false
		}
	}
	// If profile scope is explicitly set and does not match this process, leave for target profile.
	if doc.ProfileScope != "" && doc.ProfileScope != b.profileScope {
		return false
	}
	return true
}

func (b *Bus) startLeaseHeartbeat(ctx context.Context, col datastore.Collection, eventID string) func() {
	leaseDur := b.leaseDuration
	if leaseDur <= 0 {
		leaseDur = defaultOutboxLease
	}
	interval := max(leaseDur/2, 5*time.Millisecond)
	hbCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-hbCtx.Done():
				return
			case <-ticker.C:
				now := clock.Now(b.clock).UTC()
				_, _ = col.UpdateOne(hbCtx,
					datastore.And(datastore.Eq("eventId", eventID), datastore.Eq("status", outboxStatusProcessing)),
					datastore.NewUpdate().Set("leaseUntil", now.Add(leaseDur)).Set("updatedAt", now),
				)
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

func (b *Bus) pruneDeadLetters(ctx context.Context, col datastore.Collection, maxKeep int) {
	if maxKeep <= 0 {
		return
	}
	total, err := col.Count(ctx, datastore.Eq("status", outboxStatusDeadLetter))
	if err != nil || total <= int64(maxKeep) {
		return
	}
	excess := min(total-int64(maxKeep), 500)
	oldest, err := datastore.FindAll[outboxDocument](
		ctx,
		col,
		datastore.Eq("status", outboxStatusDeadLetter),
		datastore.WithSort(datastore.Asc("updatedAt"), datastore.Asc("createdAt")),
		datastore.WithLimit(excess),
		datastore.WithProjection("eventId"),
		datastore.WithPrimaryRead(),
	)
	if err != nil || len(oldest) == 0 {
		return
	}
	ids := make([]any, 0, len(oldest))
	for _, item := range oldest {
		if item.EventID != "" {
			ids = append(ids, item.EventID)
		}
	}
	if len(ids) > 0 {
		_, _ = col.DeleteMany(ctx, datastore.In("eventId", ids...))
	}
}

func (b *Bus) dispatchOutboxDoc(ctx context.Context, col datastore.Collection, doc outboxDocument, cfg domainevents.OutboxSettings) {
	started := clock.Now(b.clock)
	evt := domainevents.Event{
		ID:             doc.EventID,
		Type:           doc.EventType,
		SpaceID:        doc.SpaceID,
		NodeID:         doc.NodeID,
		ActorAccountID: doc.ActorAccountID,
		OccurredAt:     doc.OccurredAt,
	}
	if doc.PayloadJSON != "" {
		var payload map[string]any
		if err := json.Unmarshal([]byte(doc.PayloadJSON), &payload); err == nil {
			evt.Payload = payload
		}
	}

	stopHeartbeat := b.startLeaseHeartbeat(ctx, col, doc.EventID)
	listeners := b.listeners.snapshot()
	delivered := slices.Clone(doc.DeliveredListeners)
	var firstErr error
	var failedCount int
	for _, listener := range listeners {
		if len(listener.EventTypes) > 0 && !slices.Contains(listener.EventTypes, evt.Type) {
			continue
		}
		if slices.Contains(delivered, listener.ID) {
			continue
		}
		if err := b.invokeWithError(ctx, listener, evt.Clone()); err != nil {
			failedCount++
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", listener.ID, err)
			}
			continue
		}
		delivered = append(delivered, listener.ID)
	}
	stopHeartbeat()

	// Verify all expected listeners (if declared) are satisfied before marking delivered.
	allExpectedDone := true
	for _, expID := range doc.ExpectedListeners {
		if !slices.Contains(delivered, expID) {
			allExpectedDone = false
			break
		}
	}

	now := clock.Now(b.clock).UTC()
	outcome := "ok"
	if failedCount == 0 && allExpectedDone {
		exp := now.Add(time.Duration(cfg.RetentionDays) * 24 * time.Hour)
		_, updErr := col.UpdateOne(ctx, datastore.Eq("eventId", doc.EventID),
			datastore.NewUpdate().
				Set("status", outboxStatusDelivered).
				Set("deliveredListeners", delivered).
				Set("lastError", "").
				Unset("leaseUntil").
				Set("expiresAt", exp).
				Set("updatedAt", now),
		)
		if updErr != nil && b.logger != nil {
			b.logger.WarnContext(ctx, "domainevents outbox mark delivered failed", slog.String("event_id", doc.EventID), slog.String("error", updErr.Error()))
		}
	} else if failedCount == 0 && !allExpectedDone {
		// Local listeners succeeded, but another profile still owns undelivered expected listeners.
		// Release back to pending without burning retry attempts.
		outcome = "partial"
		prevAttempts := max(doc.Attempts-1, 0)
		_, updErr := col.UpdateOne(ctx, datastore.Eq("eventId", doc.EventID),
			datastore.NewUpdate().
				Set("status", outboxStatusPending).
				Set("attempts", prevAttempts).
				Set("deliveredListeners", delivered).
				Set("nextAttemptAt", now.Add(2*time.Second)).
				Unset("leaseUntil").
				Set("updatedAt", now),
		)
		if updErr != nil && b.logger != nil {
			b.logger.WarnContext(ctx, "domainevents outbox partial release failed", slog.String("event_id", doc.EventID), slog.String("error", updErr.Error()))
		}
	} else {
		limit := doc.MaxAttempts
		if limit <= 0 {
			limit = cfg.MaxAttempts
		}
		upd := datastore.NewUpdate().
			Set("deliveredListeners", delivered).
			Set("lastError", truncateOutboxErr(firstErr.Error())).
			Unset("leaseUntil").
			Set("updatedAt", now)
		if doc.Attempts >= limit {
			outcome = "dead_letter"
			exp := now.Add(time.Duration(max(cfg.RetentionDays, 30)) * 24 * time.Hour)
			upd = upd.Set("status", outboxStatusDeadLetter).Set("expiresAt", exp)
		} else {
			outcome = "retry"
			delay := outboxBackoff(doc.Attempts)
			upd = upd.Set("status", outboxStatusPending).Set("nextAttemptAt", now.Add(delay))
		}
		_, updErr := col.UpdateOne(ctx, datastore.Eq("eventId", doc.EventID), upd)
		if updErr != nil && b.logger != nil {
			b.logger.WarnContext(ctx, "domainevents outbox failure update failed", slog.String("event_id", doc.EventID), slog.String("error", updErr.Error()))
		}
		if outcome == "dead_letter" {
			b.pruneDeadLetters(ctx, col, cfg.DeadLetterMaxKeep)
		}
	}
	if b.observer != nil {
		b.observer.Record(ctx, telemetry.Sample{
			Signal:    "domainevents.outbox",
			Operation: "relay",
			Outcome:   outcome,
			Duration:  max(clock.Now(b.clock).Sub(started), time.Duration(0)),
		})
	}
}

func outboxBackoff(attempt int) time.Duration {
	delay := 2 * time.Second
	maxDelay := 5 * time.Minute
	for i := 1; i < attempt && delay < maxDelay; i++ {
		if delay > maxDelay/2 {
			return maxDelay
		}
		delay *= 2
	}
	return delay
}

func truncateOutboxErr(msg string) string {
	runes := []rune(msg)
	if len(runes) <= 1024 {
		return msg
	}
	return string(runes[:1024])
}

// Unit returns a supervised host.Unit that relays durable outbox events asynchronously
// and drains cleanly during Quiesce.
func (b *Bus) Unit(unitID string) host.Unit {
	return host.Unit{
		ID:      unitID,
		Start:   b.startRelay,
		Quiesce: b.quiesceRelay,
	}
}

func (b *Bus) startRelay(_ context.Context, resources host.ResourceScope, tasks host.TaskScope) error {
	if b.handle == nil {
		return nil
	}
	b.relayMu.Lock()
	if b.relayStarted || b.relayStopping {
		b.relayMu.Unlock()
		return nil
	}
	if err := resources.Defer("domainevents-outbox-drain", b.quiesceRelay); err != nil {
		b.relayMu.Unlock()
		return err
	}
	b.relayStarted = true
	b.relayDone = make(chan struct{})
	b.relayMu.Unlock()

	if b.broker != nil {
		unsub, err := b.broker.Subscribe(context.Background(), outboxWakeTopic, func(context.Context, []byte) {
			b.signalWake()
		})
		if err == nil {
			b.relayMu.Lock()
			b.unsubWake = unsub
			b.relayMu.Unlock()
		}
	}

	var stopFn atomic.Pointer[context.CancelFunc]
	err := tasks.Go("domainevents-outbox-relay", false, func(taskCtx context.Context) error {
		relayCtx, cancel := context.WithCancel(taskCtx)
		stopFn.Store(&cancel)
		b.relayMu.Lock()
		b.relayCancel = cancel
		if b.relayStopping {
			b.relayMu.Unlock()
			cancel()
			close(b.relayDone)
			<-taskCtx.Done()
			return nil
		}
		b.relayMu.Unlock()

		b.relayRunning.Store(true)
		func() {
			defer func() {
				b.relayRunning.Store(false)
				cancel()
				close(b.relayDone)
			}()
			b.relayLoop(relayCtx)
		}()
		<-taskCtx.Done()
		return nil
	})
	if err != nil {
		b.relayMu.Lock()
		b.relayStopping = true
		unsub := b.unsubWake
		b.unsubWake = nil
		b.relayMu.Unlock()
		if unsub != nil {
			unsub()
		}
		close(b.relayDone)
		return err
	}
	return nil
}

func (b *Bus) quiesceRelay(ctx context.Context) error {
	b.relayMu.Lock()
	started := b.relayStarted
	b.relayStopping = true
	cancel := b.relayCancel
	b.relayCancel = nil
	unsub := b.unsubWake
	b.unsubWake = nil
	done := b.relayDone
	b.relayMu.Unlock()

	if unsub != nil {
		unsub()
	}
	if cancel != nil {
		cancel()
	}
	if !started || done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (b *Bus) relayLoop(ctx context.Context) {
	for ctx.Err() == nil {
		n, err := b.FlushOnce(ctx)
		if err != nil && ctx.Err() == nil && b.logger != nil {
			b.logger.WarnContext(ctx, "domainevents outbox relay failed", slog.String("error", err.Error()))
		}
		if n > 0 && ctx.Err() == nil {
			continue
		}
		cfg := b.effectiveSettings(ctx)
		wait := time.Duration(cfg.PollIntervalMs) * time.Millisecond
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-b.wakeCh:
			timer.Stop()
		case <-timer.C:
		}
	}
}

// Keep realtime import used cleanly.
var _ realtime.Broker = nil
