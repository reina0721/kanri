package hub

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"hash/fnv"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/extensions/platform/realtimehub/api"
)

const (
	shardCount              = 64
	defaultMaxAnonConns     = 1024
	presenceBrokerChannel   = "realtime:presence:v1"
	remotePresenceTTL       = 90 * time.Second
	presencePublishInterval = 20 * time.Second
)

type remoteNodePresence struct {
	updatedAt int64
	accounts  map[string]api.OnlineAccountPresence
}

type presenceGossipPayload struct {
	OriginNode string                      `json:"originNode"`
	UpdatedAt  int64                       `json:"updatedAt"`
	Accounts   []api.OnlineAccountPresence `json:"accounts"`
}

// Options configures a new Hub instance.
type Options struct {
	Settings Settings
	Broker   realtime.Broker
	Clock    clock.Source
	Observer telemetry.Observer
	Logger   *slog.Logger
	NodeID   string
}

type roomShard struct {
	mu    sync.RWMutex
	rooms map[string]map[string]*session
}

type brokerSub struct {
	subscribing bool
	unsub       func()
}

type brokerMessage struct {
	OriginNode string            `json:"originNode"`
	Envelope   realtime.Envelope `json:"envelope"`
}

type session struct {
	id               string
	accountID        string
	surface          string
	maskedIP         string
	connectedAt      int64
	lastActivityAt   atomic.Int64
	send             chan realtime.Envelope
	done             chan struct{}
	closeOnce        sync.Once
	closed           atomic.Bool
	closeReason      atomic.Value // string
	consecutiveDrops atomic.Int32

	mu           sync.Mutex
	unregistered bool
	rooms        map[string]struct{}
}

func (s *session) signalClose(reason string) {
	s.closeOnce.Do(func() {
		s.closeReason.Store(reason)
		s.closed.Store(true)
		close(s.done)
	})
}

func (s *session) reason() string {
	if v, ok := s.closeReason.Load().(string); ok {
		return v
	}
	return ""
}

// trySend delivers env without blocking. Returns (delivered, slowKicked).
func (s *session) trySend(env realtime.Envelope) (bool, bool) {
	if s.closed.Load() {
		return false, false
	}
	select {
	case s.send <- env:
		s.consecutiveDrops.Store(0)
		return true, false
	case <-s.done:
		return false, false
	default:
		drops := s.consecutiveDrops.Add(1)
		if drops >= api.MaxConsecutiveDrops {
			s.signalClose(api.CloseReasonSlowConsumer)
			return false, true
		}
		return false, false
	}
}

// Hub implements api.Hub and contracts/infra/realtime.Publisher.
type Hub struct {
	nodeID             string
	maxConnsPerAccount int
	broker             realtime.Broker
	clock              clock.Source
	observer           telemetry.Observer
	logger             *slog.Logger

	shards [shardCount]roomShard

	connsMu   sync.RWMutex
	conns     map[string]*session
	accounts  map[string]map[string]*session
	anonConns int
	emptyCh   chan struct{}

	remoteMu    sync.RWMutex
	remoteNodes map[string]remoteNodePresence

	wg       sync.WaitGroup
	draining atomic.Bool
	seq      atomic.Uint64

	subCtx    context.Context
	subCancel context.CancelFunc
	brokerMu  sync.Mutex
	brokerSubs map[string]*brokerSub
}

// New constructs a ready-to-use sharded Hub without spawning background goroutines or performing I/O.
func New(opts Options) *Hub {
	maxConns := opts.Settings.MaxConnsPerAccount
	if maxConns <= 0 {
		maxConns = api.DefaultMaxConnsPerAccount
	}
	nodeID := opts.NodeID
	if nodeID == "" {
		nodeID = generateNodeID()
	}
	subCtx, subCancel := context.WithCancel(context.Background())
	h := &Hub{
		nodeID:             nodeID,
		maxConnsPerAccount: maxConns,
		broker:             opts.Broker,
		clock:              opts.Clock,
		observer:           opts.Observer,
		logger:             opts.Logger,
		conns:              make(map[string]*session),
		accounts:           make(map[string]map[string]*session),
		remoteNodes:        make(map[string]remoteNodePresence),
		subCtx:             subCtx,
		subCancel:          subCancel,
		brokerSubs:         make(map[string]*brokerSub),
	}
	for i := range h.shards {
		h.shards[i].rooms = make(map[string]map[string]*session)
	}
	return h
}

func generateNodeID() string {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(raw[:])
}

func shardIndex(roomKey string) uint32 {
	h := fnv.New32a()
	// hash.Hash.Write never returns an error per stdlib contract.
	_, _ = h.Write([]byte(roomKey))
	return h.Sum32() % shardCount
}

func roomBrokerChannel(roomKey string) string {
	return "rt:room:" + roomKey
}

func userBrokerChannel(accountID string) string {
	return "rt:user:" + accountID
}

func (h *Hub) now() time.Time {
	return clock.Now(h.clock)
}

func (h *Hub) observe(ctx context.Context, signal, op, outcome string) {
	if h.observer != nil {
		h.observer.Record(ctx, telemetry.Sample{
			Signal:    signal,
			Operation: op,
			Outcome:   outcome,
		})
	}
}

// Register creates a bounded client session tracked by the Hub's internal WaitGroup.
// Callers must invoke SessionHandle.Close() or Hub.Unregister(connID) when the
// connection's read/write loops finish.
func (h *Hub) Register(accountID string) (api.SessionHandle, error) {
	return h.RegisterWithLimit(accountID, h.maxConnsPerAccount)
}

// RegisterWithLimit registers a session enforcing a caller-supplied per-account connection limit
// (falling back to the hub's startup default when limit <= 0), allowing hot-reloaded runtime policies.
func (h *Hub) RegisterWithLimit(accountID string, maxConns int) (api.SessionHandle, error) {
	return h.RegisterWithOptions(accountID, maxConns, api.ConnectionMeta{})
}

// RegisterWithOptions registers a session with optional surface/network metadata for live presence.
func (h *Hub) RegisterWithOptions(accountID string, maxConns int, meta api.ConnectionMeta) (api.SessionHandle, error) {
	if h.draining.Load() {
		return api.SessionHandle{}, api.ErrDraining
	}
	if maxConns <= 0 {
		maxConns = h.maxConnsPerAccount
	}
	nowMs := h.now().UnixMilli()
	surface := strings.ToLower(strings.TrimSpace(meta.Surface))
	switch surface {
	case "web", "console", "desktop":
	default:
		surface = "web"
	}
	id := h.nodeID + "-" + strconv.FormatUint(h.seq.Add(1), 36)
	s := &session{
		id:          id,
		accountID:   accountID,
		surface:     surface,
		maskedIP:    strings.TrimSpace(meta.MaskedIP),
		connectedAt: nowMs,
		send:        make(chan realtime.Envelope, api.DefaultSendBufferSize),
		done:        make(chan struct{}),
		rooms:       make(map[string]struct{}),
	}
	s.lastActivityAt.Store(nowMs)

	h.connsMu.Lock()
	if h.draining.Load() {
		h.connsMu.Unlock()
		return api.SessionHandle{}, api.ErrDraining
	}
	if accountID != "" {
		acctConns := h.accounts[accountID]
		if len(acctConns) >= maxConns {
			h.connsMu.Unlock()
			h.observe(context.Background(), "realtime.connections", "register", "limit_exceeded")
			return api.SessionHandle{}, api.ErrTooManyConnections
		}
		if acctConns == nil {
			acctConns = make(map[string]*session)
			h.accounts[accountID] = acctConns
		}
		acctConns[id] = s
	} else {
		if h.anonConns >= defaultMaxAnonConns {
			h.connsMu.Unlock()
			h.observe(context.Background(), "realtime.connections", "register", "anon_limit_exceeded")
			return api.SessionHandle{}, api.ErrTooManyConnections
		}
		h.anonConns++
	}
	h.conns[id] = s
	h.wg.Add(1)
	h.connsMu.Unlock()

	if accountID != "" && h.broker != nil {
		if err := h.syncBrokerSub(
			userBrokerChannel(accountID),
			func() bool { return h.hasAccountSubscribers(accountID) },
			func(_ context.Context, raw []byte) { h.onBrokerUserMessage(accountID, raw) },
		); err != nil && h.logger != nil {
			h.logger.Warn("realtime broker user subscribe failed", slog.String("account_id", accountID), slog.String("error", err.Error()))
		}
		h.publishPresenceSnapshot(h.subCtx)
	}

	h.observe(context.Background(), "realtime.connections", "register", "ok")
	return api.SessionHandle{
		ID:          id,
		AccountID:   accountID,
		Send:        s.send,
		Done:        s.done,
		CloseReason: s.reason,
		Close:       func() { h.Unregister(id) },
	}, nil
}

// Unregister detaches a session from all rooms, per-account tracking, and decrements
// the internal WaitGroup. Safe to call multiple times.
func (h *Hub) Unregister(connID string) {
	if connID == "" {
		return
	}
	var (
		s                  *session
		accountBecameEmpty bool
	)
	h.connsMu.Lock()
	var ok bool
	s, ok = h.conns[connID]
	if !ok {
		h.connsMu.Unlock()
		return
	}
	delete(h.conns, connID)
	if s.accountID != "" {
		if acctConns := h.accounts[s.accountID]; acctConns != nil {
			delete(acctConns, connID)
			if len(acctConns) == 0 {
				delete(h.accounts, s.accountID)
				accountBecameEmpty = true
			}
		}
	} else if h.anonConns > 0 {
		h.anonConns--
	}
	if h.draining.Load() && len(h.conns) == 0 && h.emptyCh != nil {
		close(h.emptyCh)
		h.emptyCh = nil
	}
	h.connsMu.Unlock()

	if s.accountID != "" && h.broker != nil {
		h.publishPresenceSnapshot(h.subCtx)
	}

	s.signalClose(api.CloseReasonNormal)

	s.mu.Lock()
	s.unregistered = true
	rooms := make([]string, 0, len(s.rooms))
	for roomKey := range s.rooms {
		rooms = append(rooms, roomKey)
	}
	s.rooms = nil
	var emptiedRooms []string
	for _, roomKey := range rooms {
		if h.removeFromShard(roomKey, connID) {
			emptiedRooms = append(emptiedRooms, roomKey)
		}
	}
	s.mu.Unlock()

	if h.broker != nil {
		for _, roomKey := range emptiedRooms {
			rk := roomKey
			_ = h.syncBrokerSub(
				roomBrokerChannel(rk),
				func() bool { return h.hasRoomSubscribers(rk) },
				nil,
			)
		}
		if accountBecameEmpty {
			acctID := s.accountID
			_ = h.syncBrokerSub(
				userBrokerChannel(acctID),
				func() bool { return h.hasAccountSubscribers(acctID) },
				nil,
			)
		}
	}

	h.wg.Done()
}

// JoinRoom subscribes a registered session to roomKey.
func (h *Hub) JoinRoom(ctx context.Context, connID, roomKey string) error {
	if connID == "" || roomKey == "" {
		return api.ErrSessionNotFound
	}
	if h.draining.Load() {
		return api.ErrDraining
	}
	s := h.lookupSession(connID)
	if s == nil {
		return api.ErrSessionNotFound
	}

	s.mu.Lock()
	if s.unregistered || s.closed.Load() {
		s.mu.Unlock()
		return api.ErrSessionNotFound
	}
	if h.draining.Load() {
		s.mu.Unlock()
		return api.ErrDraining
	}
	if _, exists := s.rooms[roomKey]; exists {
		s.mu.Unlock()
		return nil
	}
	s.rooms[roomKey] = struct{}{}
	becameActive := h.addToShard(roomKey, s)
	s.mu.Unlock()

	if becameActive && h.broker != nil {
		rk := roomKey
		if err := h.syncBrokerSub(
			roomBrokerChannel(rk),
			func() bool { return h.hasRoomSubscribers(rk) },
			func(_ context.Context, raw []byte) { h.onBrokerRoomMessage(rk, raw) },
		); err != nil && h.logger != nil {
			h.logger.WarnContext(ctx, "realtime broker room subscribe failed", slog.String("room", rk), slog.String("error", err.Error()))
		}
	}
	return nil
}

// LeaveRoom unsubscribes a session from roomKey.
func (h *Hub) LeaveRoom(_ context.Context, connID, roomKey string) {
	if connID == "" || roomKey == "" {
		return
	}
	s := h.lookupSession(connID)
	if s == nil {
		return
	}

	s.mu.Lock()
	if _, exists := s.rooms[roomKey]; !exists {
		s.mu.Unlock()
		return
	}
	delete(s.rooms, roomKey)
	becameEmpty := h.removeFromShard(roomKey, connID)
	s.mu.Unlock()

	if becameEmpty && h.broker != nil {
		rk := roomKey
		_ = h.syncBrokerSub(
			roomBrokerChannel(rk),
			func() bool { return h.hasRoomSubscribers(rk) },
			nil,
		)
	}
}

// SendToConn enqueues a single frame directly to one local connection.
func (h *Hub) SendToConn(connID, event string, payload []byte) bool {
	if connID == "" || event == "" || len(payload) > api.MaxFrameBytes {
		return false
	}
	s := h.lookupSession(connID)
	if s == nil {
		return false
	}
	env := realtime.Envelope{
		Channel:   "conn:" + connID,
		Event:     event,
		Payload:   bytes.Clone(payload),
		Timestamp: h.now().UnixMilli(),
	}
	delivered, slowKicked := s.trySend(env)
	if slowKicked {
		h.detachSlowSession(s)
		h.observe(context.Background(), "realtime.dropped", "conn", "kicked")
	} else if !delivered {
		h.observe(context.Background(), "realtime.dropped", "conn", "dropped")
	}
	return delivered
}

// PublishRoom broadcasts an event frame to all local sessions in roomKey and
// publishes to the cross-node broker when configured.
func (h *Hub) PublishRoom(ctx context.Context, roomKey, event string, payload []byte) error {
	if roomKey == "" || event == "" {
		return nil
	}
	if len(payload) > api.MaxFrameBytes {
		return api.ErrFrameTooLarge
	}
	env := realtime.Envelope{
		Channel:   roomKey,
		Event:     event,
		Payload:   bytes.Clone(payload),
		Timestamp: h.now().UnixMilli(),
	}
	h.broadcastRoomLocal(ctx, roomKey, env)
	if h.broker == nil {
		return nil
	}
	raw, err := json.Marshal(brokerMessage{OriginNode: h.nodeID, Envelope: env})
	if err != nil {
		return err
	}
	return h.broker.Publish(ctx, roomBrokerChannel(roomKey), raw)
}

// PublishUser delivers an event frame to all local sessions belonging to accountID
// and publishes to the cross-node broker when configured.
func (h *Hub) PublishUser(ctx context.Context, accountID, event string, payload []byte) error {
	if accountID == "" || event == "" {
		return nil
	}
	if len(payload) > api.MaxFrameBytes {
		return api.ErrFrameTooLarge
	}
	env := realtime.Envelope{
		Channel:   "user:" + accountID,
		Event:     event,
		Payload:   bytes.Clone(payload),
		Timestamp: h.now().UnixMilli(),
	}
	h.broadcastUserLocal(ctx, accountID, env)
	if h.broker == nil {
		return nil
	}
	raw, err := json.Marshal(brokerMessage{OriginNode: h.nodeID, Envelope: env})
	if err != nil {
		return err
	}
	return h.broker.Publish(ctx, userBrokerChannel(accountID), raw)
}

// RoomOnlineCount returns the number of active local sessions currently joined to roomKey.
func (h *Hub) RoomOnlineCount(roomKey string) int {
	if roomKey == "" {
		return 0
	}
	sh := &h.shards[shardIndex(roomKey)]
	sh.mu.RLock()
	n := len(sh.rooms[roomKey])
	sh.mu.RUnlock()
	return n
}

// ActiveConnections returns the total number of currently registered local sessions.
func (h *Hub) ActiveConnections() int {
	h.connsMu.RLock()
	n := len(h.conns)
	h.connsMu.RUnlock()
	return n
}

func summarizeAccountPresence(accountID string, acctConns map[string]*session) api.OnlineAccountPresence {
	p := api.OnlineAccountPresence{
		AccountID:   accountID,
		Connections: len(acctConns),
	}
	for _, s := range acctConns {
		if s.surface != "" && !slices.Contains(p.Surfaces, s.surface) {
			p.Surfaces = append(p.Surfaces, s.surface)
		}
		if p.ConnectedAt == 0 || (s.connectedAt > 0 && s.connectedAt < p.ConnectedAt) {
			p.ConnectedAt = s.connectedAt
		}
		if last := s.lastActivityAt.Load(); last > p.LastActivityAt {
			p.LastActivityAt = last
		}
	}
	slices.Sort(p.Surfaces)
	return p
}

// TouchSession refreshes a live session's lastActivityAt timestamp on heartbeats or inbound traffic.
func (h *Hub) TouchSession(connID string) {
	if connID == "" {
		return
	}
	if s := h.lookupSession(connID); s != nil {
		s.lastActivityAt.Store(h.now().UnixMilli())
	}
}

func mergePresence(dst *api.OnlineAccountPresence, src api.OnlineAccountPresence) {
	if dst.AccountID == "" {
		dst.AccountID = src.AccountID
	}
	dst.Connections += src.Connections
	for _, surf := range src.Surfaces {
		if surf != "" && !slices.Contains(dst.Surfaces, surf) {
			dst.Surfaces = append(dst.Surfaces, surf)
		}
	}
	slices.Sort(dst.Surfaces)
	if dst.ConnectedAt == 0 || (src.ConnectedAt > 0 && src.ConnectedAt < dst.ConnectedAt) {
		dst.ConnectedAt = src.ConnectedAt
	}
	if src.LastActivityAt > dst.LastActivityAt {
		dst.LastActivityAt = src.LastActivityAt
	}
}

func (h *Hub) localPresenceSnapshot() []api.OnlineAccountPresence {
	h.connsMu.RLock()
	out := make([]api.OnlineAccountPresence, 0, len(h.accounts))
	for accountID, acctConns := range h.accounts {
		if accountID == "" || len(acctConns) == 0 {
			continue
		}
		out = append(out, summarizeAccountPresence(accountID, acctConns))
	}
	h.connsMu.RUnlock()
	return out
}

func (h *Hub) publishPresenceSnapshot(ctx context.Context) {
	if h.broker == nil || h.draining.Load() {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	raw, err := json.Marshal(presenceGossipPayload{
		OriginNode: h.nodeID,
		UpdatedAt:  h.now().UnixMilli(),
		Accounts:   h.localPresenceSnapshot(),
	})
	if err != nil {
		return
	}
	_ = h.broker.Publish(ctx, presenceBrokerChannel, raw)
}

// SubscribePresence subscribes to cross-node presence gossip so multi-pod and split
// realtime-gateway deployments expose accurate global OnlineAccounts and BatchAccountPresence.
func (h *Hub) SubscribePresence(ctx context.Context) error {
	if h.broker == nil || h.draining.Load() {
		return nil
	}
	return h.syncBrokerSub(
		presenceBrokerChannel,
		func() bool { return !h.draining.Load() },
		func(_ context.Context, raw []byte) {
			var msg presenceGossipPayload
			if err := json.Unmarshal(raw, &msg); err != nil || msg.OriginNode == "" || msg.OriginNode == h.nodeID {
				return
			}
			nowMs := h.now().UnixMilli()
			acctMap := make(map[string]api.OnlineAccountPresence, len(msg.Accounts))
			for _, p := range msg.Accounts {
				if p.AccountID != "" && p.Connections > 0 {
					acctMap[p.AccountID] = p
				}
			}
			h.remoteMu.Lock()
			if len(acctMap) == 0 {
				delete(h.remoteNodes, msg.OriginNode)
			} else {
				h.remoteNodes[msg.OriginNode] = remoteNodePresence{
					updatedAt: nowMs,
					accounts:  acctMap,
				}
			}
			h.remoteMu.Unlock()
		},
	)
}

// RunPresenceGossip periodically broadcasts local online accounts and prunes stale peer nodes.
func (h *Hub) RunPresenceGossip(ctx context.Context) error {
	if h.broker == nil {
		<-ctx.Done()
		return nil
	}
	h.publishPresenceSnapshot(ctx)
	ticker := time.NewTicker(presencePublishInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if h.draining.Load() {
				return nil
			}
			h.publishPresenceSnapshot(ctx)
			h.pruneStaleRemotePresence()
		}
	}
}

func (h *Hub) pruneStaleRemotePresence() {
	cutoff := h.now().Add(-remotePresenceTTL).UnixMilli()
	h.remoteMu.Lock()
	for nodeID, snap := range h.remoteNodes {
		if snap.updatedAt < cutoff {
			delete(h.remoteNodes, nodeID)
		}
	}
	h.remoteMu.Unlock()
}

// OnlineAccounts returns live presence snapshots for all currently connected accounts across the cluster.
func (h *Hub) OnlineAccounts() []api.OnlineAccountPresence {
	merged := make(map[string]api.OnlineAccountPresence)
	h.connsMu.RLock()
	for accountID, acctConns := range h.accounts {
		if accountID == "" || len(acctConns) == 0 {
			continue
		}
		merged[accountID] = summarizeAccountPresence(accountID, acctConns)
	}
	h.connsMu.RUnlock()

	cutoff := h.now().Add(-remotePresenceTTL).UnixMilli()
	h.remoteMu.RLock()
	for _, snap := range h.remoteNodes {
		if snap.updatedAt < cutoff {
			continue
		}
		for accountID, p := range snap.accounts {
			cur := merged[accountID]
			mergePresence(&cur, p)
			merged[accountID] = cur
		}
	}
	h.remoteMu.RUnlock()

	out := make([]api.OnlineAccountPresence, 0, len(merged))
	for _, p := range merged {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b api.OnlineAccountPresence) int {
		if a.LastActivityAt != b.LastActivityAt {
			if a.LastActivityAt > b.LastActivityAt {
				return -1
			}
			return 1
		}
		return strings.Compare(a.AccountID, b.AccountID)
	})
	return out
}

// BatchAccountPresence returns live presence snapshots for the requested account IDs across the cluster.
func (h *Hub) BatchAccountPresence(accountIDs []string) map[string]api.OnlineAccountPresence {
	out := make(map[string]api.OnlineAccountPresence, len(accountIDs))
	if len(accountIDs) == 0 {
		return out
	}
	h.connsMu.RLock()
	for _, accountID := range accountIDs {
		if acctConns := h.accounts[accountID]; len(acctConns) > 0 {
			out[accountID] = summarizeAccountPresence(accountID, acctConns)
		}
	}
	h.connsMu.RUnlock()

	cutoff := h.now().Add(-remotePresenceTTL).UnixMilli()
	h.remoteMu.RLock()
	for _, snap := range h.remoteNodes {
		if snap.updatedAt < cutoff {
			continue
		}
		for _, accountID := range accountIDs {
			if p, ok := snap.accounts[accountID]; ok {
				cur := out[accountID]
				mergePresence(&cur, p)
				out[accountID] = cur
			}
		}
	}
	h.remoteMu.RUnlock()
	return out
}

// Drain stops new session admission, signals all active sessions with GoingAway,
// waits up to grace for all session loops to unregister, and cleans up broker subscriptions.
func (h *Hub) Drain(ctx context.Context, grace time.Duration) error {
	h.draining.Store(true)

	h.connsMu.Lock()
	active := make([]*session, 0, len(h.conns))
	for _, s := range h.conns {
		active = append(active, s)
	}
	var waitCh chan struct{}
	if len(active) > 0 {
		if h.emptyCh == nil {
			h.emptyCh = make(chan struct{})
		}
		waitCh = h.emptyCh
	}
	h.connsMu.Unlock()

	for _, s := range active {
		s.signalClose(api.CloseReasonGoingAway)
	}

	if waitCh == nil {
		h.wg.Wait()
		h.cleanupBrokerSubs()
		return nil
	}

	drainCtx := ctx
	var cancel context.CancelFunc
	if grace > 0 {
		drainCtx, cancel = context.WithTimeout(ctx, grace)
		defer cancel()
	}

	select {
	case <-waitCh:
		h.wg.Wait()
		h.cleanupBrokerSubs()
		return nil
	case <-drainCtx.Done():
		h.cleanupBrokerSubs()
		return drainCtx.Err()
	}
}

// DisconnectAccount closes all active realtime sessions belonging to accountID with reason
// and returns the number of connections signaled to close.
func (h *Hub) DisconnectAccount(accountID, reason string) int {
	if accountID == "" {
		return 0
	}
	if reason == "" {
		reason = api.CloseReasonSessionRevoked
	}
	h.connsMu.RLock()
	acctConns := h.accounts[accountID]
	targets := make([]*session, 0, len(acctConns))
	for _, s := range acctConns {
		targets = append(targets, s)
	}
	h.connsMu.RUnlock()
	for _, s := range targets {
		s.signalClose(reason)
		h.detachSlowSession(s)
	}
	if len(targets) > 0 {
		h.observe(context.Background(), "realtime.connections", "disconnect_account", reason)
	}
	return len(targets)
}

type sessionRevokedPayload struct {
	AccountID          string `json:"accountId"`
	DisconnectRealtime bool   `json:"disconnectRealtime"`
}

// SubscribeSessionRevocations subscribes to cross-node session revocation events so
// soft-deleted, hard-deleted, banned, or logged-out accounts lose live WS/SSE streams immediately.
func (h *Hub) SubscribeSessionRevocations(ctx context.Context) error {
	if h.broker == nil || h.draining.Load() {
		return nil
	}
	return h.syncBrokerSub(
		realtime.ChannelSessionRevoked,
		func() bool { return !h.draining.Load() },
		func(_ context.Context, raw []byte) {
			var msg sessionRevokedPayload
			if err := json.Unmarshal(raw, &msg); err != nil {
				return
			}
			if msg.DisconnectRealtime && msg.AccountID != "" {
				h.DisconnectAccount(msg.AccountID, api.CloseReasonSessionRevoked)
			}
		},
	)
}

// Close releases broker subscriptions and marks the hub draining during resource teardown.
func (h *Hub) Close(ctx context.Context) error {
	h.draining.Store(true)
	h.connsMu.RLock()
	active := make([]*session, 0, len(h.conns))
	for _, s := range h.conns {
		active = append(active, s)
	}
	h.connsMu.RUnlock()
	for _, s := range active {
		s.signalClose(api.CloseReasonGoingAway)
	}
	h.cleanupBrokerSubs()
	return nil
}

func (h *Hub) lookupSession(connID string) *session {
	h.connsMu.RLock()
	s := h.conns[connID]
	h.connsMu.RUnlock()
	return s
}

func (h *Hub) addToShard(roomKey string, s *session) (becameActive bool) {
	sh := &h.shards[shardIndex(roomKey)]
	sh.mu.Lock()
	members := sh.rooms[roomKey]
	if members == nil {
		members = make(map[string]*session)
		sh.rooms[roomKey] = members
	}
	members[s.id] = s
	becameActive = len(members) == 1
	sh.mu.Unlock()
	return becameActive
}

func (h *Hub) removeFromShard(roomKey, connID string) (becameEmpty bool) {
	sh := &h.shards[shardIndex(roomKey)]
	sh.mu.Lock()
	if members := sh.rooms[roomKey]; members != nil {
		delete(members, connID)
		if len(members) == 0 {
			delete(sh.rooms, roomKey)
			becameEmpty = true
		}
	}
	sh.mu.Unlock()
	return becameEmpty
}

func (h *Hub) hasRoomSubscribers(roomKey string) bool {
	return h.RoomOnlineCount(roomKey) > 0
}

func (h *Hub) hasAccountSubscribers(accountID string) bool {
	h.connsMu.RLock()
	n := len(h.accounts[accountID])
	h.connsMu.RUnlock()
	return n > 0
}

func (h *Hub) broadcastRoomLocal(ctx context.Context, roomKey string, env realtime.Envelope) {
	sh := &h.shards[shardIndex(roomKey)]
	var (
		slow    []*session
		dropped int
	)
	sh.mu.RLock()
	for _, s := range sh.rooms[roomKey] {
		delivered, kicked := s.trySend(env)
		if kicked {
			slow = append(slow, s)
			dropped++
		} else if !delivered {
			dropped++
		}
	}
	sh.mu.RUnlock()

	if dropped > 0 {
		h.observe(ctx, "realtime.dropped", "room", "dropped")
	}
	for _, s := range slow {
		h.detachSlowSession(s)
		h.observe(ctx, "realtime.dropped", "room", "kicked")
	}
}

func (h *Hub) broadcastUserLocal(ctx context.Context, accountID string, env realtime.Envelope) {
	var (
		slow    []*session
		dropped int
	)
	h.connsMu.RLock()
	for _, s := range h.accounts[accountID] {
		delivered, kicked := s.trySend(env)
		if kicked {
			slow = append(slow, s)
			dropped++
		} else if !delivered {
			dropped++
		}
	}
	h.connsMu.RUnlock()

	if dropped > 0 {
		h.observe(ctx, "realtime.dropped", "user", "dropped")
	}
	for _, s := range slow {
		h.detachSlowSession(s)
		h.observe(ctx, "realtime.dropped", "user", "kicked")
	}
}

// detachSlowSession removes a kicked slow consumer from all room shards immediately
// so subsequent broadcasts skip it, while leaving WaitGroup release to Unregister.
func (h *Hub) detachSlowSession(s *session) {
	s.mu.Lock()
	rooms := make([]string, 0, len(s.rooms))
	for roomKey := range s.rooms {
		rooms = append(rooms, roomKey)
		delete(s.rooms, roomKey)
	}
	var emptiedRooms []string
	for _, roomKey := range rooms {
		if h.removeFromShard(roomKey, s.id) {
			emptiedRooms = append(emptiedRooms, roomKey)
		}
	}
	s.mu.Unlock()

	if h.broker != nil {
		for _, roomKey := range emptiedRooms {
			rk := roomKey
			_ = h.syncBrokerSub(
				roomBrokerChannel(rk),
				func() bool { return h.hasRoomSubscribers(rk) },
				nil,
			)
		}
	}
}

func (h *Hub) onBrokerRoomMessage(roomKey string, raw []byte) {
	var msg brokerMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		return
	}
	if msg.OriginNode == h.nodeID {
		return
	}
	h.broadcastRoomLocal(h.subCtx, roomKey, msg.Envelope)
}

func (h *Hub) onBrokerUserMessage(accountID string, raw []byte) {
	var msg brokerMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		return
	}
	if msg.OriginNode == h.nodeID {
		return
	}
	h.broadcastUserLocal(h.subCtx, accountID, msg.Envelope)
}

func (h *Hub) syncBrokerSub(channel string, wantFn func() bool, handler func(context.Context, []byte)) error {
	h.brokerMu.Lock()
	want := !h.draining.Load() && wantFn()
	entry := h.brokerSubs[channel]
	switch {
	case want && entry == nil && handler != nil:
		entry = &brokerSub{subscribing: true}
		h.brokerSubs[channel] = entry
		h.brokerMu.Unlock()

		unsub, err := h.broker.Subscribe(h.subCtx, channel, handler)
		h.brokerMu.Lock()
		if err != nil {
			if h.brokerSubs[channel] == entry {
				delete(h.brokerSubs, channel)
			}
			h.brokerMu.Unlock()
			return err
		}
		if h.draining.Load() || !wantFn() {
			if h.brokerSubs[channel] == entry {
				delete(h.brokerSubs, channel)
			}
			h.brokerMu.Unlock()
			if unsub != nil {
				unsub()
			}
			return nil
		}
		entry.subscribing = false
		entry.unsub = unsub
		h.brokerMu.Unlock()
		return nil

	case !want && entry != nil:
		if entry.subscribing {
			h.brokerMu.Unlock()
			return nil
		}
		unsub := entry.unsub
		delete(h.brokerSubs, channel)
		h.brokerMu.Unlock()
		if unsub != nil {
			unsub()
		}
		return nil

	default:
		h.brokerMu.Unlock()
		return nil
	}
}

func (h *Hub) cleanupBrokerSubs() {
	h.subCancel()
	h.brokerMu.Lock()
	unsubs := make([]func(), 0, len(h.brokerSubs))
	for ch, entry := range h.brokerSubs {
		if entry.unsub != nil {
			unsubs = append(unsubs, entry.unsub)
		}
		delete(h.brokerSubs, ch)
	}
	h.brokerMu.Unlock()
	for _, unsub := range unsubs {
		unsub()
	}
}
