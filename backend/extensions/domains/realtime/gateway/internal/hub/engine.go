// Package hub manages live WebSocket/SSE sessions, room/user subscriptions,
// platform realtimehub delegation, channel authorization, broker fan-out,
// throttled video room presence counts, and quiescent draining.
package hub

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/realtime/gateway/api"
	"github.com/reina0721/kanri/backend/extensions/domains/realtime/gateway/internal/tickets"
)

const (
	MaxChannelsPerSession   = 16
	DefaultSendBuffer       = 64
	DefaultPresenceInterval = 4 * time.Second
	DefaultHeartbeatSeconds = 25
	DefaultTicketTTLSeconds = 30
	DefaultMaxConnsAccount  = 10
	RuntimeConfigNamespace  = "realtime.gateway"
)

var (
	ErrDraining           = errors.New("realtime gateway is draining")
	ErrInvalidChannel     = errors.New("invalid realtime channel")
	ErrChannelForbidden   = errors.New("realtime channel access forbidden")
	ErrTooManyChannels    = errors.New("channel subscription limit exceeded")
	ErrTooManyConnections = errors.New("max realtime connections per account exceeded")
)

// HubSessionHandle structurally matches platform/realtimehub/api.SessionHandle.
type HubSessionHandle = struct {
	ID          string
	AccountID   string
	Send        <-chan realtime.Envelope
	Done        <-chan struct{}
	CloseReason func() string
	Close       func()
}

// RealtimeHub structurally matches platform/realtimehub/api.Hub ("realtime.hub@1")
// without introducing any cross-leaf Go import.
type RealtimeHub interface {
	Register(accountID string) (HubSessionHandle, error)
	Unregister(connID string)
	JoinRoom(ctx context.Context, connID, roomKey string) error
	LeaveRoom(ctx context.Context, connID, roomKey string)
	PublishRoom(ctx context.Context, roomKey, event string, payload []byte) error
	PublishUser(ctx context.Context, accountID, event string, payload []byte) error
	RoomOnlineCount(roomKey string) int
	Drain(ctx context.Context, grace time.Duration) error
}

// ChannelAuthorizers collects passive channel authorization hooks during assembly.
type ChannelAuthorizers struct {
	mu   sync.RWMutex
	byPx map[string]realtime.ChannelAuthorizer
}

// NewChannelAuthorizers allocates an empty authorizer registry.
func NewChannelAuthorizers() *ChannelAuthorizers {
	return &ChannelAuthorizers{
		byPx: make(map[string]realtime.ChannelAuthorizer),
	}
}

func (*ChannelAuthorizers) AuthorizerPrefix(item realtime.ChannelAuthorizer) string {
	return item.Prefix
}

// AddChannelAuthorizer registers one prefix authorizer for slot "realtime.channel-authorizers@1".
func (c *ChannelAuthorizers) AddChannelAuthorizer(item realtime.ChannelAuthorizer) error {
	px := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(item.Prefix)), ":")
	if px == "" {
		return errors.New("realtime channel authorizer prefix is required")
	}
	if item.Authorize == nil {
		return fmt.Errorf("realtime channel authorizer %q authorize func is required", px)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.byPx[px]; exists {
		return fmt.Errorf("duplicate realtime channel authorizer for prefix %q", px)
	}
	c.byPx[px] = realtime.ChannelAuthorizer{
		Prefix:    px,
		Authorize: item.Authorize,
	}
	return nil
}

func (c *ChannelAuthorizers) lookup(prefix string) (realtime.ChannelAuthorizer, bool) {
	if c == nil {
		return realtime.ChannelAuthorizer{}, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	auth, ok := c.byPx[prefix]
	return auth, ok
}

// RuntimeConfigSchema returns the console-editable schema for namespace "realtime.gateway".
func RuntimeConfigSchema() runtimecfg.SchemaSpec {
	minConn, maxConn := 1.0, 200.0
	minTicket, maxTicket := 5.0, 300.0
	minHB, maxHB := 5.0, 120.0
	return runtimecfg.SchemaSpec{
		Namespace: RuntimeConfigNamespace,
		Owner:     "domains.gateway",
		Fields: []runtimecfg.FieldSpec{
			{
				Key:       "allowedOrigins",
				Type:      runtimecfg.TypeStringList,
				Default:   []string{},
				HotReload: true,
			},
			{
				Key:       "maxConnsPerAccount",
				Type:      runtimecfg.TypeInt,
				Default:   DefaultMaxConnsAccount,
				Min:       &minConn,
				Max:       &maxConn,
				HotReload: true,
			},
			{
				Key:       "ticketTtlSeconds",
				Type:      runtimecfg.TypeInt,
				Default:   DefaultTicketTTLSeconds,
				Min:       &minTicket,
				Max:       &maxTicket,
				HotReload: true,
			},
			{
				Key:       "heartbeatSeconds",
				Type:      runtimecfg.TypeInt,
				Default:   DefaultHeartbeatSeconds,
				Min:       &minHB,
				Max:       &maxHB,
				HotReload: true,
			},
		},
	}
}

// Settings holds static configuration loaded for domains.gateway.engine.
type Settings struct {
	AllowedOrigins []string
}

// LoadSettings parses REALTIME_ALLOWED_ORIGINS from configuration.
func LoadSettings(ctx context.Context, section config.Section) (Settings, error) {
	if err := ctx.Err(); err != nil {
		return Settings{}, err
	}
	raw, ok := section.Lookup("REALTIME_ALLOWED_ORIGINS")
	if !ok || strings.TrimSpace(raw) == "" {
		return Settings{}, nil
	}
	return Settings{AllowedOrigins: ParseOriginList(raw)}, nil
}

// ParseOriginList splits and normalizes a comma-separated origin list.
func ParseOriginList(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		norm, ok := NormalizeOrigin(part)
		if !ok || slices.Contains(out, norm) {
			continue
		}
		out = append(out, norm)
	}
	return out
}

// NormalizeOrigin canonicalizes an HTTP(S) origin string (or "*" wildcard).
func NormalizeOrigin(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false
	}
	if s == "*" {
		return "*", true
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", false
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host), true
}

// Options configures Engine construction.
type Options struct {
	Settings         Settings
	Hub              RealtimeHub
	Broker           realtime.Broker
	RemoteCache      cache.RemoteStore
	CacheRouter      cache.Router
	HotCache         hotcache.Factory
	RuntimeCfg       runtimecfg.Reader
	Authorizers      *ChannelAuthorizers
	Clock            clock.Source
	Random           io.Reader
	Logger           *slog.Logger
	TicketTTL        time.Duration
	PresenceInterval time.Duration
}

type brokerSub struct {
	unsub    func()
	refCount int
}

type gatewayPolicy struct {
	allowedOrigins     []string
	maxConnsPerAccount int
	ticketTTL          time.Duration
	heartbeat          time.Duration
}

// Engine coordinates tickets, live room/user channels, platform realtimehub delegation,
// channel authorization, broker subscriptions, presence throttling, and graceful drain.
type Engine struct {
	tickets          *tickets.Store
	hub              RealtimeHub
	broker           realtime.Broker
	runtimeCfg       runtimecfg.Reader
	authorizers      *ChannelAuthorizers
	clock            clock.Source
	random           io.Reader
	logger           *slog.Logger
	staticOrigins    []string
	presenceInterval time.Duration
	defaultTicketTTL time.Duration

	nextID   atomic.Uint64
	draining atomic.Bool
	activeWG sync.WaitGroup

	mu               sync.Mutex
	sessions         map[string]*session
	accountCounts    map[string]int
	anonCount        int
	rooms            map[string]map[string]*session
	brokerSubs       map[string]*brokerSub
	presenceLastSent map[string]time.Time
	presenceTimers   map[string]*time.Timer
}

// NewEngine constructs an Engine without starting background goroutines or I/O.
func NewEngine(opts Options) (*Engine, error) {
	ticketTTL := opts.TicketTTL
	if ticketTTL <= 0 {
		ticketTTL = tickets.DefaultTTL
	}
	tStore, err := tickets.NewStore(tickets.Options{
		RemoteCache: opts.RemoteCache,
		CacheRouter: opts.CacheRouter,
		OwnerID:     "domains.gateway",
		HotCache:    opts.HotCache,
		Clock:       opts.Clock,
		Random:      opts.Random,
		TTL:         ticketTTL,
	})
	if err != nil {
		return nil, err
	}
	pInterval := opts.PresenceInterval
	if pInterval <= 0 {
		pInterval = DefaultPresenceInterval
	}
	return &Engine{
		tickets:          tStore,
		hub:              opts.Hub,
		broker:           opts.Broker,
		runtimeCfg:       opts.RuntimeCfg,
		authorizers:      opts.Authorizers,
		clock:            opts.Clock,
		random:           opts.Random,
		logger:           opts.Logger,
		staticOrigins:    slices.Clone(opts.Settings.AllowedOrigins),
		presenceInterval: pInterval,
		defaultTicketTTL: ticketTTL,
		sessions:         make(map[string]*session),
		accountCounts:    make(map[string]int),
		rooms:            make(map[string]map[string]*session),
		brokerSubs:       make(map[string]*brokerSub),
		presenceLastSent: make(map[string]time.Time),
		presenceTimers:   make(map[string]*time.Timer),
	}, nil
}

func (e *Engine) now() time.Time {
	return clock.Now(e.clock).UTC()
}

func (e *Engine) IsDraining() bool {
	return e.draining.Load()
}

func (e *Engine) policy(ctx context.Context) gatewayPolicy {
	var settings struct {
		AllowedOrigins     []string `json:"allowedOrigins"`
		MaxConnsPerAccount int      `json:"maxConnsPerAccount"`
		TicketTTLSeconds   int      `json:"ticketTtlSeconds"`
		HeartbeatSeconds   int      `json:"heartbeatSeconds"`
	}
	settings.TicketTTLSeconds = int(e.defaultTicketTTL / time.Second)
	settings, _, _ = runtimecfg.Load(ctx, e.runtimeCfg, RuntimeConfigNamespace, settings)
	if settings.MaxConnsPerAccount <= 0 {
		settings.MaxConnsPerAccount = DefaultMaxConnsAccount
	}
	if settings.TicketTTLSeconds <= 0 {
		settings.TicketTTLSeconds = DefaultTicketTTLSeconds
	}
	if settings.HeartbeatSeconds <= 0 {
		settings.HeartbeatSeconds = DefaultHeartbeatSeconds
	}
	return gatewayPolicy{
		allowedOrigins:     settings.AllowedOrigins,
		maxConnsPerAccount: settings.MaxConnsPerAccount,
		ticketTTL:          time.Duration(settings.TicketTTLSeconds) * time.Second,
		heartbeat:          time.Duration(settings.HeartbeatSeconds) * time.Second,
	}
}

// AllowedOrigins merges static REALTIME_ALLOWED_ORIGINS with optional dynamic runtimecfg overrides.
func (e *Engine) AllowedOrigins(ctx context.Context) []string {
	cfg := e.policy(ctx)
	if len(cfg.allowedOrigins) > 0 {
		out := make([]string, 0, len(cfg.allowedOrigins))
		for _, item := range cfg.allowedOrigins {
			if norm, ok := NormalizeOrigin(item); ok && !slices.Contains(out, norm) {
				out = append(out, norm)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return slices.Clone(e.staticOrigins)
}

// HeartbeatInterval returns the active ping/keepalive interval from runtimecfg.
func (e *Engine) HeartbeatInterval(ctx context.Context) time.Duration {
	cfg := e.policy(ctx)
	return cfg.heartbeat
}

// ValidateChannel enforces channel naming rules and prevents cross-user channel hijacking.
func (e *Engine) ValidateChannel(channel, accountID string) error {
	ch := strings.TrimSpace(channel)
	if ch == "" || len(ch) > 160 {
		return ErrInvalidChannel
	}
	prefix, rest, ok := strings.Cut(ch, ":")
	if !ok || rest == "" || len(rest) > 128 {
		return ErrInvalidChannel
	}
	switch prefix {
	case "user":
		if !isSafeChannelID(rest) || accountID == "" || rest != accountID {
			return ErrInvalidChannel
		}
		return nil
	case "space":
		if !isSafeChannelID(rest) || accountID == "" {
			return ErrInvalidChannel
		}
		return nil
	case "doc":
		spID, nodeID, ok := strings.Cut(rest, ":")
		if !ok || spID == "" || nodeID == "" || !isSafeChannelID(spID) || !isSafeChannelID(nodeID) || accountID == "" {
			return ErrInvalidChannel
		}
		return nil
	default:
		return ErrInvalidChannel
	}
}

// AuthorizeChannel validates channel syntax and evaluates registered passive ChannelAuthorizers.
// Protected prefixes ("space", "doc") are fail-closed unless explicitly approved by an authorizer.
func (e *Engine) AuthorizeChannel(ctx context.Context, channel, accountID string, superAdmin bool) error {
	if err := e.ValidateChannel(channel, accountID); err != nil {
		return err
	}
	prefix, _, _ := strings.Cut(strings.TrimSpace(channel), ":")
	if auth, ok := e.authorizers.lookup(prefix); ok {
		allowed, err := auth.Authorize(ctx, accountID, strings.TrimSpace(channel), superAdmin)
		if err != nil {
			return err
		}
		if !allowed {
			return ErrChannelForbidden
		}
		return nil
	}
	if prefix == "space" || prefix == "doc" {
		if superAdmin {
			return nil
		}
		return ErrChannelForbidden
	}
	return nil
}

func isSafeChannelID(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func (e *Engine) IssueTicket(ctx context.Context, accountID string, uid int64, requestedChannels []string) (api.TicketGrant, error) {
	return e.IssueTicketWithRole(ctx, accountID, uid, false, requestedChannels)
}

func (e *Engine) IssueTicketWithRole(ctx context.Context, accountID string, uid int64, superAdmin bool, requestedChannels []string) (api.TicketGrant, error) {
	if e.IsDraining() {
		return api.TicketGrant{}, ErrDraining
	}
	if len(requestedChannels) > MaxChannelsPerSession {
		return api.TicketGrant{}, ErrTooManyChannels
	}
	clean := make([]string, 0, len(requestedChannels)+1)
	userChan := "user:" + accountID
	clean = append(clean, userChan)
	for _, ch := range requestedChannels {
		ch = strings.TrimSpace(ch)
		if ch == "" {
			continue
		}
		if err := e.AuthorizeChannel(ctx, ch, accountID, superAdmin); err != nil {
			return api.TicketGrant{}, err
		}
		if !slices.Contains(clean, ch) {
			if len(clean) >= MaxChannelsPerSession {
				return api.TicketGrant{}, ErrTooManyChannels
			}
			clean = append(clean, ch)
		}
	}
	cfg := e.policy(ctx)
	return e.tickets.IssueWithOptions(ctx, accountID, uid, superAdmin, clean, cfg.ticketTTL)
}

func (e *Engine) RedeemTicket(ctx context.Context, token string) (api.TicketIdentity, bool) {
	return e.tickets.Redeem(ctx, token)
}

func (e *Engine) OpenSession(ctx context.Context, accountID string, uid int64, initialChannels []string) (api.Session, error) {
	return e.OpenSessionWithRole(ctx, accountID, uid, false, initialChannels)
}

func (e *Engine) OpenSessionWithRole(ctx context.Context, accountID string, uid int64, superAdmin bool, initialChannels []string) (api.Session, error) {
	return e.OpenSessionWithOptions(ctx, accountID, uid, superAdmin, initialChannels, "")
}

func (e *Engine) OpenSessionWithOptions(ctx context.Context, accountID string, uid int64, superAdmin bool, initialChannels []string, surface string) (api.Session, error) {
	if e.IsDraining() {
		return nil, ErrDraining
	}
	if len(initialChannels) > MaxChannelsPerSession {
		return nil, ErrTooManyChannels
	}
	dedup := make([]string, 0, len(initialChannels)+1)
	if accountID != "" {
		dedup = append(dedup, "user:"+accountID)
	}
	for _, ch := range initialChannels {
		ch = strings.TrimSpace(ch)
		if ch == "" {
			continue
		}
		if err := e.AuthorizeChannel(ctx, ch, accountID, superAdmin); err != nil {
			return nil, err
		}
		if !slices.Contains(dedup, ch) {
			if len(dedup) >= MaxChannelsPerSession {
				return nil, ErrTooManyChannels
			}
			dedup = append(dedup, ch)
		}
	}

	cfg := e.policy(ctx)
	var hubHandle HubSessionHandle
	hasHub := e.hub != nil
	if hasHub {
		var (
			h   HubSessionHandle
			err error
		)
		if optReg, ok := e.hub.(interface {
			RegisterWithOptions(string, int, struct {
				Surface  string
				MaskedIP string
			}) (HubSessionHandle, error)
		}); ok {
			h, err = optReg.RegisterWithOptions(accountID, cfg.maxConnsPerAccount, struct {
				Surface  string
				MaskedIP string
			}{Surface: surface})
		} else if limiter, ok := e.hub.(interface {
			RegisterWithLimit(string, int) (HubSessionHandle, error)
		}); ok {
			h, err = limiter.RegisterWithLimit(accountID, cfg.maxConnsPerAccount)
		} else {
			h, err = e.hub.Register(accountID)
		}
		if err != nil {
			if strings.Contains(err.Error(), "draining") {
				return nil, ErrDraining
			}
			if strings.Contains(err.Error(), "max connections") {
				return nil, ErrTooManyConnections
			}
			return nil, err
		}
		hubHandle = h
	}

	id := "s" + strconv.FormatUint(e.nextID.Add(1), 10)
	if hasHub && hubHandle.ID != "" {
		id = hubHandle.ID
	}
	sess := &session{
		id:         id,
		accountID:  accountID,
		uid:        uid,
		superAdmin: superAdmin,
		engine:     e,
		sendCh:     make(chan api.Frame, DefaultSendBuffer),
		drainCh:    make(chan struct{}),
		channels:   make(map[string]bool, len(dedup)),
		hubHandle:  hubHandle,
		hasHub:     hasHub,
	}

	const maxAnonConns = 64
	e.mu.Lock()
	if e.draining.Load() {
		e.mu.Unlock()
		if hasHub && hubHandle.Close != nil {
			hubHandle.Close()
		}
		return nil, ErrDraining
	}
	if accountID != "" && cfg.maxConnsPerAccount > 0 && e.accountCounts[accountID] >= cfg.maxConnsPerAccount {
		e.mu.Unlock()
		if hasHub && hubHandle.Close != nil {
			hubHandle.Close()
		}
		return nil, ErrTooManyConnections
	}
	if accountID == "" && e.anonCount >= maxAnonConns {
		e.mu.Unlock()
		if hasHub && hubHandle.Close != nil {
			hubHandle.Close()
		}
		return nil, ErrTooManyConnections
	}
	if accountID != "" {
		e.accountCounts[accountID]++
	} else {
		e.anonCount++
	}
	e.activeWG.Add(1)
	e.sessions[id] = sess
	e.mu.Unlock()

	if hasHub {
		sess.pumpDone = make(chan struct{})
		go sess.pumpFromHub()
	}

	for _, ch := range dedup {
		if err := sess.Subscribe(ctx, ch); err != nil {
			sess.Close()
			return nil, err
		}
	}
	return sess, nil
}

// PublishRoom publishes an event to a room channel via platform realtimehub when wired,
// broker when configured, or locally otherwise.
func (e *Engine) PublishRoom(ctx context.Context, roomKey, event string, payload []byte) error {
	if roomKey == "" || event == "" {
		return ErrInvalidChannel
	}
	if e.hub != nil {
		return e.hub.PublishRoom(ctx, roomKey, event, payload)
	}
	return e.publishEnvelope(ctx, roomKey, event, payload)
}

// PublishUser publishes an event to an authenticated user's channel ("user:<accountId>").
func (e *Engine) PublishUser(ctx context.Context, accountID, event string, payload []byte) error {
	if accountID == "" || event == "" {
		return ErrInvalidChannel
	}
	if e.hub != nil {
		return e.hub.PublishUser(ctx, accountID, event, payload)
	}
	return e.publishEnvelope(ctx, "user:"+accountID, event, payload)
}

func (e *Engine) publishEnvelope(ctx context.Context, channel, event string, payload []byte) error {
	env := realtime.Envelope{
		Channel:   channel,
		Event:     event,
		Payload:   payload,
		Timestamp: e.now().UnixMilli(),
	}
	if e.broker != nil {
		raw, err := json.Marshal(env)
		if err != nil {
			return err
		}
		return e.broker.Publish(ctx, channel, raw)
	}
	e.fanoutFrame(channel, envelopeToFrame(env))
	return nil
}

// RoomOnlineCount returns the current number of local active sessions in roomKey.
func (e *Engine) RoomOnlineCount(roomKey string) int {
	if e.hub != nil {
		return e.hub.RoomOnlineCount(roomKey)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.rooms[roomKey])
}

// JitterRetryMillis returns a jittered reconnect backoff in [1000, 4000] ms.
func (e *Engine) JitterRetryMillis() int {
	var b [4]byte
	if _, err := io.ReadFull(entropy.Reader(e.random), b[:]); err != nil {
		return 2000
	}
	n := binary.LittleEndian.Uint32(b[:])
	return 1000 + int(n%3001)
}

// Drain stops accepting new sessions, signals every active session to disconnect cleanly
// (Close 1001 for WebSocket, reconnect event for SSE), and waits up to grace for completion.
func (e *Engine) Drain(ctx context.Context, grace time.Duration) error {
	e.draining.Store(true)

	e.mu.Lock()
	for ch, timer := range e.presenceTimers {
		timer.Stop()
		delete(e.presenceTimers, ch)
	}
	active := make([]*session, 0, len(e.sessions))
	for _, s := range e.sessions {
		active = append(active, s)
	}
	e.mu.Unlock()

	for _, s := range active {
		s.signalDrain()
	}

	waitCtx := ctx
	var cancel context.CancelFunc
	if grace > 0 {
		waitCtx, cancel = context.WithTimeout(ctx, grace)
		defer cancel()
	}

	done := make(chan struct{})
	go func() {
		e.activeWG.Wait()
		close(done)
	}()

	var waitErr error
	select {
	case <-done:
	case <-waitCtx.Done():
		waitErr = waitCtx.Err()
		// Force-close remaining sessions so activeWG.Wait() unwinds instead of leaking the waiter goroutine.
		for _, s := range active {
			s.Close()
		}
		<-done
	}

	// Release any remaining fallback broker subscriptions once drain completes or times out.
	e.mu.Lock()
	for ch, sub := range e.brokerSubs {
		if sub.unsub != nil {
			sub.unsub()
		}
		delete(e.brokerSubs, ch)
	}
	e.mu.Unlock()

	return waitErr
}

func (e *Engine) subscribeSession(ctx context.Context, s *session, channel string) error {
	if err := e.AuthorizeChannel(ctx, channel, s.accountID, s.superAdmin); err != nil {
		return err
	}

	var needBrokerSub bool
	e.mu.Lock()
	if s.closed {
		e.mu.Unlock()
		return ErrDraining
	}
	if s.channels[channel] {
		e.mu.Unlock()
		return nil
	}
	if len(s.channels) >= MaxChannelsPerSession {
		e.mu.Unlock()
		return ErrTooManyChannels
	}
	s.channels[channel] = true
	members := e.rooms[channel]
	if members == nil {
		members = make(map[string]*session)
		e.rooms[channel] = members
	}
	members[s.id] = s

	if !s.hasHub && e.broker != nil {
		if sub, exists := e.brokerSubs[channel]; exists {
			sub.refCount++
		} else {
			e.brokerSubs[channel] = &brokerSub{refCount: 1}
			needBrokerSub = true
		}
	}
	shouldPresence := strings.HasPrefix(channel, "video:")
	e.mu.Unlock()

	if s.hasHub {
		// User personal channel ("user:<accountId>") is already attached by hub.Register(accountID).
		if !strings.HasPrefix(channel, "user:") {
			if err := e.hub.JoinRoom(ctx, s.id, channel); err != nil {
				e.unsubscribeSession(s, channel)
				return err
			}
		}
	} else if needBrokerSub {
		chName := channel
		unsub, err := e.broker.Subscribe(ctx, chName, func(_ context.Context, payload []byte) {
			e.deliverBrokerPayload(chName, payload)
		})
		if err != nil {
			e.unsubscribeSession(s, channel)
			return err
		}
		e.mu.Lock()
		if sub, exists := e.brokerSubs[chName]; exists && sub.refCount > 0 {
			sub.unsub = unsub
		} else {
			e.mu.Unlock()
			unsub()
			return nil
		}
		e.mu.Unlock()
	}

	if shouldPresence {
		e.schedulePresence(channel)
	}
	return nil
}

func (e *Engine) unsubscribeSession(s *session, channel string) {
	var unsub func()
	var shouldPresence bool

	e.mu.Lock()
	if !s.channels[channel] {
		e.mu.Unlock()
		return
	}
	delete(s.channels, channel)
	if members := e.rooms[channel]; members != nil {
		delete(members, s.id)
		if len(members) == 0 {
			delete(e.rooms, channel)
			delete(e.presenceLastSent, channel)
			if t, ok := e.presenceTimers[channel]; ok {
				t.Stop()
				delete(e.presenceTimers, channel)
			}
		} else if strings.HasPrefix(channel, "video:") {
			shouldPresence = true
		}
	}
	if !s.hasHub {
		if sub, exists := e.brokerSubs[channel]; exists {
			sub.refCount--
			if sub.refCount <= 0 {
				unsub = sub.unsub
				delete(e.brokerSubs, channel)
			}
		}
	}
	e.mu.Unlock()

	if s.hasHub && !strings.HasPrefix(channel, "user:") {
		e.hub.LeaveRoom(context.Background(), s.id, channel)
	}
	if unsub != nil {
		unsub()
	}
	if shouldPresence {
		e.schedulePresence(channel)
	}
}

func (e *Engine) closeSession(s *session) {
	e.mu.Lock()
	if s.closed {
		e.mu.Unlock()
		return
	}
	s.closed = true
	delete(e.sessions, s.id)
	if s.accountID != "" {
		if e.accountCounts[s.accountID] > 1 {
			e.accountCounts[s.accountID]--
		} else {
			delete(e.accountCounts, s.accountID)
		}
	} else if e.anonCount > 0 {
		e.anonCount--
	}
	channels := make([]string, 0, len(s.channels))
	for ch := range s.channels {
		channels = append(channels, ch)
	}
	var unsubs []func()
	var presenceRooms []string
	for _, ch := range channels {
		delete(s.channels, ch)
		if members := e.rooms[ch]; members != nil {
			delete(members, s.id)
			if len(members) == 0 {
				delete(e.rooms, ch)
				delete(e.presenceLastSent, ch)
				if t, ok := e.presenceTimers[ch]; ok {
					t.Stop()
					delete(e.presenceTimers, ch)
				}
			} else if strings.HasPrefix(ch, "video:") {
				presenceRooms = append(presenceRooms, ch)
			}
		}
		if !s.hasHub {
			if sub, exists := e.brokerSubs[ch]; exists {
				sub.refCount--
				if sub.refCount <= 0 {
					if sub.unsub != nil {
						unsubs = append(unsubs, sub.unsub)
					}
					delete(e.brokerSubs, ch)
				}
			}
		}
	}
	e.mu.Unlock()

	s.signalDrain()
	if s.hasHub {
		if s.hubHandle.Close != nil {
			s.hubHandle.Close()
		}
		if s.pumpDone != nil {
			<-s.pumpDone
		}
	}
	for _, fn := range unsubs {
		fn()
	}
	for _, ch := range presenceRooms {
		e.schedulePresence(ch)
	}
	e.activeWG.Done()
}

func (e *Engine) schedulePresence(channel string) {
	if e.IsDraining() {
		return
	}
	now := e.now()
	e.mu.Lock()
	if len(e.rooms[channel]) == 0 {
		e.mu.Unlock()
		return
	}
	last := e.presenceLastSent[channel]
	if last.IsZero() || now.Sub(last) >= e.presenceInterval {
		e.presenceLastSent[channel] = now
		if t, ok := e.presenceTimers[channel]; ok {
			t.Stop()
			delete(e.presenceTimers, channel)
		}
		count := len(e.rooms[channel])
		e.mu.Unlock()
		e.emitPresenceFrame(channel, count, now.UnixMilli())
		return
	}
	if _, pending := e.presenceTimers[channel]; !pending {
		delay := e.presenceInterval - now.Sub(last)
		chName := channel
		e.presenceTimers[chName] = time.AfterFunc(delay, func() {
			if e.IsDraining() {
				return
			}
			ts := e.now()
			e.mu.Lock()
			delete(e.presenceTimers, chName)
			count := len(e.rooms[chName])
			if count == 0 {
				e.mu.Unlock()
				return
			}
			e.presenceLastSent[chName] = ts
			e.mu.Unlock()
			e.emitPresenceFrame(chName, count, ts.UnixMilli())
		})
	}
	e.mu.Unlock()
}

func (e *Engine) emitPresenceFrame(channel string, count int, tsMilli int64) {
	raw, err := json.Marshal(struct {
		Online int `json:"online"`
	}{Online: count})
	if err != nil {
		return
	}
	e.fanoutFrame(channel, api.Frame{
		Channel:   channel,
		Event:     "presence",
		Payload:   raw,
		Timestamp: tsMilli,
	})
}

func (e *Engine) deliverBrokerPayload(channel string, payload []byte) {
	var env realtime.Envelope
	if err := json.Unmarshal(payload, &env); err == nil && env.Event != "" {
		if env.Channel == "" {
			env.Channel = channel
		}
		if env.Timestamp == 0 {
			env.Timestamp = e.now().UnixMilli()
		}
		e.fanoutFrame(channel, envelopeToFrame(env))
		return
	}
	var raw []byte
	if json.Valid(payload) {
		raw = slices.Clone(payload)
	} else {
		raw, _ = json.Marshal(string(payload))
	}
	e.fanoutFrame(channel, api.Frame{
		Channel:   channel,
		Event:     "message",
		Payload:   raw,
		Timestamp: e.now().UnixMilli(),
	})
}

func envelopeToFrame(env realtime.Envelope) api.Frame {
	var raw []byte
	switch {
	case len(env.Payload) == 0:
		raw = []byte("{}")
	case json.Valid(env.Payload):
		raw = slices.Clone(env.Payload)
	default:
		raw, _ = json.Marshal(string(env.Payload))
	}
	return api.Frame{
		Channel:   env.Channel,
		Event:     env.Event,
		Payload:   raw,
		Timestamp: env.Timestamp,
	}
}

func (e *Engine) fanoutFrame(channel string, frame api.Frame) {
	e.mu.Lock()
	members := e.rooms[channel]
	targets := make([]*session, 0, len(members))
	for _, s := range members {
		targets = append(targets, s)
	}
	e.mu.Unlock()

	for _, s := range targets {
		select {
		case s.sendCh <- frame:
		default:
			// Drop frame for slow consumer to preserve non-blocking fan-out across healthy peers.
		}
	}
}

type session struct {
	id         string
	accountID  string
	uid        int64
	superAdmin bool
	engine     *Engine
	sendCh     chan api.Frame
	drainCh    chan struct{}
	drainOnce  sync.Once

	hasHub    bool
	hubHandle HubSessionHandle
	pumpDone  chan struct{}

	closed   bool
	channels map[string]bool
}

func (s *session) pumpFromHub() {
	defer close(s.pumpDone)
	for {
		select {
		case <-s.hubHandle.Done:
			s.signalDrain()
			return
		case <-s.drainCh:
			return
		case env := <-s.hubHandle.Send:
			frame := envelopeToFrame(env)
			select {
			case s.sendCh <- frame:
			case <-s.drainCh:
				return
			case <-s.hubHandle.Done:
				s.signalDrain()
				return
			default:
			}
		}
	}
}

func (s *session) ID() string                   { return s.id }
func (s *session) AccountID() string            { return s.accountID }
func (s *session) UID() int64                   { return s.uid }
func (s *session) Send() <-chan api.Frame       { return s.sendCh }
func (s *session) DrainSignal() <-chan struct{} { return s.drainCh }

func (s *session) Channels() []string {
	s.engine.mu.Lock()
	defer s.engine.mu.Unlock()
	out := make([]string, 0, len(s.channels))
	for ch := range s.channels {
		out = append(out, ch)
	}
	slices.Sort(out)
	return out
}

func (s *session) Subscribe(ctx context.Context, channel string) error {
	return s.engine.subscribeSession(ctx, s, channel)
}

func (s *session) Unsubscribe(channel string) {
	s.engine.unsubscribeSession(s, channel)
}

func (s *session) Close() {
	s.engine.closeSession(s)
}

func (s *session) signalDrain() {
	s.drainOnce.Do(func() {
		close(s.drainCh)
	})
}
