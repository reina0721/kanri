// Package resolver implements Personal Access Token verification, bounded L1 caching,
// and throttled async lastUsedAt flushing with quiescent host.Unit draining.
package resolver

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/internal/config"
	"github.com/reina0721/kanri/backend/kernel/host"
)

const (
	tokenCacheName             = "pats-token-lookup"
	tokenCacheEntries          = 4096
	tokenCacheTTL              = 15 * time.Second
	maxPendingLastUsed         = 4096
	maxTrackedThrottle         = 8192
	flushTickInterval          = 5 * time.Second
	flushWriteTimeout          = 5 * time.Second
	rawTokenSecretBytes        = 32
	patRevokedChannel          = "pats:revoked"
	accountsSessionRevokedChan = "accounts:session-revoked"
)

type patRevokedMsg struct {
	TokenHash string `json:"tokenHash,omitempty"`
	AccountID string `json:"accountId,omitempty"`
	PurgeAll  bool   `json:"purgeAll,omitempty"`
}

type accountSessionRevokedMsg struct {
	AccountID string `json:"accountId,omitempty"`
	PurgeAll  bool   `json:"purgeAll,omitempty"`
}

type accountCacheInvalidator interface {
	InvalidateAccount(accountID string)
}

// HashToken returns the lowercase SHA-256 hex digest of rawToken.
func HashToken(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}

// GenerateToken creates a new cryptographically random PAT with prefix "kr_pat_".
func GenerateToken(rng io.Reader) (rawToken, displayPrefix, tokenHash string, err error) {
	if rng == nil {
		rng = rand.Reader
	}
	buf := make([]byte, rawTokenSecretBytes)
	if _, err := io.ReadFull(rng, buf); err != nil {
		return "", "", "", err
	}
	rawToken = api.TokenPrefix + base64.RawURLEncoding.EncodeToString(buf)
	displayPrefix = rawToken
	if len(displayPrefix) > api.DisplayPrefixLen {
		displayPrefix = displayPrefix[:api.DisplayPrefixLen]
	}
	return rawToken, displayPrefix, HashToken(rawToken), nil
}

type cachedLookup struct {
	Found    bool
	LoadedAt int64
	Record   api.TokenRecord
}

// Options configures a Resolver instance.
type Options struct {
	Store         api.Store
	HotCache      hotcache.Factory
	RuntimeCfg    runtimecfg.Reader
	Clock         clock.Source
	Broker        realtime.Broker
	Logger        *slog.Logger
	FlushInterval time.Duration
}

// Resolver verifies kr_pat_ tokens and batches lastUsedAt updates safely.
type Resolver struct {
	store         api.Store
	runtimeCfg    runtimecfg.Reader
	clk           clock.Source
	broker        realtime.Broker
	logger        *slog.Logger
	lookupCache   hotcache.Namespace
	flushInterval time.Duration

	revokedMu           sync.RWMutex
	accountRevokedAfter map[string]int64

	mu           sync.Mutex
	pending      map[string]int64
	lastRecorded map[string]int64
	active       bool
	closed       bool
	signal       chan struct{}
	stop         chan struct{}
	done         chan struct{}
}

// New constructs a Resolver with optional bounded L1 hotcache support.
func New(opts Options) (*Resolver, error) {
	interval := opts.FlushInterval
	if interval <= 0 {
		interval = flushTickInterval
	}
	r := &Resolver{
		store:               opts.Store,
		runtimeCfg:          opts.RuntimeCfg,
		clk:                 opts.Clock,
		broker:              opts.Broker,
		logger:              opts.Logger,
		flushInterval:       interval,
		accountRevokedAfter: make(map[string]int64),
		pending:             make(map[string]int64),
		lastRecorded:        make(map[string]int64),
		signal:              make(chan struct{}, 1),
		stop:                make(chan struct{}),
		done:                make(chan struct{}),
	}
	if opts.HotCache != nil {
		ns, err := opts.HotCache.Namespace(hotcache.Spec{
			Name:       tokenCacheName,
			MaxEntries: tokenCacheEntries,
			DefaultTTL: tokenCacheTTL,
		})
		if err != nil {
			return nil, err
		}
		r.lookupCache = ns
	}
	return r, nil
}

// Unit returns the supervised host.Unit that flushes throttled lastUsedAt updates
// periodically and drains all pending writes during Quiesce.
func (r *Resolver) Unit(id string) host.Unit {
	return host.Unit{
		ID:      id,
		Start:   r.start,
		Quiesce: r.quiesce,
	}
}

func (r *Resolver) start(ctx context.Context, res host.ResourceScope, tasks host.TaskScope) error {
	r.mu.Lock()
	if r.active || r.closed {
		r.mu.Unlock()
		return api.ErrClosed
	}
	if r.broker != nil {
		unsubPAT, err := r.broker.Subscribe(ctx, patRevokedChannel, func(_ context.Context, payload []byte) {
			r.applyPATRevoked(payload)
		})
		if err != nil {
			r.mu.Unlock()
			return err
		}
		unsubAcct, err := r.broker.Subscribe(ctx, accountsSessionRevokedChan, func(_ context.Context, payload []byte) {
			r.applyAccountRevoked(payload)
		})
		if err != nil {
			unsubPAT()
			r.mu.Unlock()
			return err
		}
		if err := res.Defer("pats-invalidation-unsub", func(context.Context) error {
			unsubAcct()
			unsubPAT()
			return nil
		}); err != nil {
			unsubAcct()
			unsubPAT()
			r.mu.Unlock()
			return err
		}
	}
	if err := tasks.Go("pats-last-used-flusher", true, r.runFlusher); err != nil {
		r.mu.Unlock()
		return err
	}
	r.active = true
	r.mu.Unlock()
	return nil
}

func (r *Resolver) markAccountRevoked(accountID string) {
	if accountID == "" {
		return
	}
	now := clock.Now(r.clk).UTC().UnixMilli()
	r.revokedMu.Lock()
	if r.accountRevokedAfter == nil {
		r.accountRevokedAfter = make(map[string]int64)
	}
	if prev := r.accountRevokedAfter[accountID]; now >= prev {
		r.accountRevokedAfter[accountID] = now
	}
	if len(r.accountRevokedAfter) > 4096 {
		cutoff := now - tokenCacheTTL.Milliseconds() - 5000
		for k, ts := range r.accountRevokedAfter {
			if ts < cutoff {
				delete(r.accountRevokedAfter, k)
			}
		}
	}
	r.revokedMu.Unlock()
	if inv, ok := r.store.(accountCacheInvalidator); ok {
		inv.InvalidateAccount(accountID)
	}
}

func (r *Resolver) isAccountStale(accountID string, loadedAt int64) bool {
	if accountID == "" {
		return false
	}
	r.revokedMu.RLock()
	revAt := r.accountRevokedAfter[accountID]
	r.revokedMu.RUnlock()
	return revAt > 0 && loadedAt <= revAt
}

func (r *Resolver) applyPATRevoked(payload []byte) {
	var msg patRevokedMsg
	if err := json.Unmarshal(payload, &msg); err != nil || msg.PurgeAll {
		r.Purge()
		if inv, ok := r.store.(accountCacheInvalidator); ok {
			inv.InvalidateAccount("")
		}
		return
	}
	if msg.TokenHash != "" && r.lookupCache != nil {
		r.lookupCache.Delete(msg.TokenHash)
	}
	if msg.AccountID != "" {
		r.markAccountRevoked(msg.AccountID)
	}
}

func (r *Resolver) applyAccountRevoked(payload []byte) {
	var msg accountSessionRevokedMsg
	if err := json.Unmarshal(payload, &msg); err != nil || msg.PurgeAll {
		r.Purge()
		if inv, ok := r.store.(accountCacheInvalidator); ok {
			inv.InvalidateAccount("")
		}
		return
	}
	if msg.AccountID != "" {
		r.markAccountRevoked(msg.AccountID)
	}
}

func (r *Resolver) quiesce(ctx context.Context) error {
	r.mu.Lock()
	wasActive := r.active
	if !r.closed {
		r.closed = true
		close(r.stop)
	}
	r.mu.Unlock()

	if !wasActive {
		return r.FlushPending(ctx)
	}

	select {
	case <-r.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (r *Resolver) runFlusher(ctx context.Context) error {
	defer close(r.done)
	ticker := time.NewTicker(r.flushInterval)
	defer ticker.Stop()

	flush := func(parent context.Context) {
		runCtx := parent
		if runCtx == nil || runCtx.Err() != nil {
			runCtx = context.Background()
		}
		writeCtx, cancel := context.WithTimeout(runCtx, flushWriteTimeout)
		defer cancel()
		if err := r.FlushPending(writeCtx); err != nil && r.logger != nil {
			r.logger.Warn("pats lastUsedAt flush failed", "error", err)
		}
	}

	for {
		select {
		case <-r.stop:
			flush(context.Background())
			return nil
		case <-ctx.Done():
			flush(context.Background())
			return nil
		case <-ticker.C:
			flush(ctx)
		case <-r.signal:
			// Periodic flush batches writes; only flush immediately when buffer reaches half capacity.
			r.mu.Lock()
			highWater := len(r.pending) >= maxPendingLastUsed/2
			r.mu.Unlock()
			if highWater {
				flush(ctx)
			}
		}
	}
}

// FlushPending persists all buffered lastUsedAt timestamps in a single batch write.
func (r *Resolver) FlushPending(ctx context.Context) error {
	if r.store == nil {
		return nil
	}
	r.mu.Lock()
	if len(r.pending) == 0 {
		r.mu.Unlock()
		return nil
	}
	batch := r.pending
	r.pending = make(map[string]int64)
	r.mu.Unlock()

	return r.store.BatchUpdateLastUsed(ctx, batch)
}

// InvalidateHash evicts one token hash locally and broadcasts cross-node revocation.
func (r *Resolver) InvalidateHash(tokenHash string) {
	if r.lookupCache != nil && tokenHash != "" {
		r.lookupCache.Delete(tokenHash)
	}
	if r.broker != nil && tokenHash != "" {
		if raw, err := json.Marshal(patRevokedMsg{TokenHash: tokenHash}); err == nil {
			pubCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			// Best-effort cross-node PAT revocation broadcast; local cache is already evicted.
			_ = r.broker.Publish(pubCtx, patRevokedChannel, raw)
			cancel()
		}
	}
}

// InvalidateAccount marks all cached PATs and hydrated account state for accountID as stale
// locally and broadcasts an account-level PAT invalidation across nodes.
func (r *Resolver) InvalidateAccount(accountID string) {
	if accountID == "" {
		return
	}
	r.markAccountRevoked(accountID)
	if r.broker != nil {
		if raw, err := json.Marshal(patRevokedMsg{AccountID: accountID}); err == nil {
			pubCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			// Best-effort cross-node account PAT invalidation; local watermark is already updated.
			_ = r.broker.Publish(pubCtx, patRevokedChannel, raw)
			cancel()
		}
	}
}

// Purge clears all cached PAT lookup entries and account revocation watermarks.
func (r *Resolver) Purge() {
	if r.lookupCache != nil {
		r.lookupCache.Purge()
	}
	r.revokedMu.Lock()
	clear(r.accountRevokedAfter)
	r.revokedMu.Unlock()
}

// ResolverFunc returns the access.PATResolver callback contributed to sessionguard.
func (r *Resolver) ResolverFunc() access.PATResolver {
	return r.Resolve
}

// Resolve verifies rawToken, enforces enabled/revoked/expired checks, records throttled
// async lastUsedAt updates, and returns the scoped access.Principal.
func (r *Resolver) Resolve(ctx context.Context, rawToken string) (access.Principal, bool, error) {
	if r.store == nil || !strings.HasPrefix(rawToken, api.TokenPrefix) || len(rawToken) <= len(api.TokenPrefix)+8 {
		return access.Principal{}, false, nil
	}
	cfg := config.Load(ctx, r.runtimeCfg)
	if !cfg.Enabled {
		return access.Principal{}, false, nil
	}

	tokenHash := HashToken(rawToken)
	loadFresh := func(loadCtx context.Context) (cachedLookup, time.Duration, error) {
		loadedAt := clock.Now(r.clk).UTC().UnixMilli()
		rec, found, findErr := r.store.FindByHash(loadCtx, tokenHash)
		if findErr != nil {
			return cachedLookup{}, -1, findErr
		}
		if !found {
			return cachedLookup{Found: false}, -1, nil
		}
		return cachedLookup{Found: true, LoadedAt: loadedAt, Record: rec}, tokenCacheTTL, nil
	}
	loaded, err := hotcache.GetOrLoadWithTTL(ctx, r.lookupCache, tokenHash, loadFresh)
	if err != nil {
		return access.Principal{}, false, err
	}
	if loaded.Found && r.isAccountStale(loaded.Record.AccountID, loaded.LoadedAt) {
		if r.lookupCache != nil {
			r.lookupCache.Delete(tokenHash)
		}
		loaded, _, err = loadFresh(hotcache.WithFreshReads(ctx))
		if err != nil {
			return access.Principal{}, false, err
		}
	}
	if !loaded.Found {
		return access.Principal{}, false, nil
	}

	rec := loaded.Record
	now := clock.Now(r.clk).UTC().UnixMilli()
	if rec.RevokedAt != nil {
		return access.Principal{}, false, nil
	}
	if rec.ExpiresAt > 0 && now >= rec.ExpiresAt {
		return access.Principal{}, false, nil
	}

	r.recordLastUsed(rec.TokenID, now, cfg.LastUsedFlushSeconds)

	effectiveScopes := rec.Scopes
	if r.runtimeCfg != nil {
		allowedList := config.ParseAllowedScopes(cfg.AllowedScopes)
		if len(allowedList) > 0 {
			filtered := make([]string, 0, len(rec.Scopes))
			for _, sc := range rec.Scopes {
				if slices.Contains(allowedList, sc) {
					filtered = append(filtered, sc)
				}
			}
			effectiveScopes = filtered
		}
	}

	return access.Principal{
		AccountID:      rec.AccountID,
		UID:            rec.UID,
		SessionID:      "pat:" + rec.TokenID,
		AuthMethod:     access.AuthPAT,
		MutedUntil:     rec.MutedUntil,
		BannedUntil:    rec.BannedUntil,
		LifecycleState: rec.LifecycleState,
		ScopeList:      strings.Join(effectiveScopes, " "),
		AllowedSpaces:  strings.Join(rec.AllowedSpaceIDs, " "),
		TokenID:        rec.TokenID,
	}, true, nil
}

func (r *Resolver) recordLastUsed(tokenID string, nowMillis int64, flushSeconds int) {
	if tokenID == "" {
		return
	}
	minGapMs := int64(flushSeconds) * 1000
	if minGapMs <= 0 {
		minGapMs = int64(config.DefaultLastUsedFlushSeconds) * 1000
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	if prev, ok := r.lastRecorded[tokenID]; ok && nowMillis-prev < minGapMs {
		return
	}
	if len(r.lastRecorded) >= maxTrackedThrottle {
		clear(r.lastRecorded)
	}
	r.lastRecorded[tokenID] = nowMillis
	if len(r.pending) < maxPendingLastUsed {
		if existing, ok := r.pending[tokenID]; !ok || nowMillis > existing {
			r.pending[tokenID] = nowMillis
		}
	}
	select {
	case r.signal <- struct{}{}:
	default:
	}
}
