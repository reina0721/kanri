// Package tickets implements a bounded, single-use short-lived ticket store
// for authenticating cross-origin WebSocket and SSE handshakes across single-node
// and multi-replica deployments.
package tickets

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/cache"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/realtime/gateway/api"
)

const (
	CacheNamespaceName = "realtime-gateway-tickets"
	remoteKeyPrefix    = "rt:ticket:"
	DefaultTTL         = 30 * time.Second
	DefaultMaxEntries  = 16384
)

// ErrCapacityExceeded is returned when the bounded fallback ticket table is full.
var ErrCapacityExceeded = errors.New("realtime ticket capacity exceeded")

// Store issues and atomically redeems short-lived single-use tickets.
type Store struct {
	ttl        time.Duration
	maxEntries int
	clock       clock.Source
	random      io.Reader
	remote      cache.RemoteStore
	cacheRouter cache.Router
	ownerID     string
	cache       hotcache.Namespace

	mu       sync.Mutex
	fallback map[string]api.TicketIdentity
}

// Options configures ticket Store construction.
type Options struct {
	RemoteCache cache.RemoteStore
	CacheRouter cache.Router
	OwnerID     string
	HotCache    hotcache.Factory
	Clock       clock.Source
	Random      io.Reader
	TTL         time.Duration
	MaxEntries  int
}

type wireTicket struct {
	AccountID  string   `json:"accountId"`
	UID        int64    `json:"uid"`
	SuperAdmin bool     `json:"superAdmin,omitempty"`
	Channels   []string `json:"channels,omitempty"`
	ExpiresAt  int64    `json:"expiresAt"`
}

// NewStore creates a bounded ticket store backed by distributed RemoteCache (when wired)
// or local hotcache / bounded map fallback.
func NewStore(opts Options) (*Store, error) {
	ttl := opts.TTL
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	maxEntries := opts.MaxEntries
	if maxEntries <= 0 {
		maxEntries = DefaultMaxEntries
	}
	s := &Store{
		ttl:         ttl,
		maxEntries:  maxEntries,
		clock:       opts.Clock,
		random:      opts.Random,
		remote:      opts.RemoteCache,
		cacheRouter: opts.CacheRouter,
		ownerID:     opts.OwnerID,
	}
	if opts.HotCache != nil {
		ns, err := opts.HotCache.Namespace(hotcache.Spec{
			Name:       CacheNamespaceName,
			MaxEntries: maxEntries,
			DefaultTTL: ttl,
		})
		if err != nil {
			return nil, err
		}
		s.cache = ns
	} else {
		s.fallback = make(map[string]api.TicketIdentity, 128)
	}
	return s, nil
}

func (s *Store) resolveRemote() cache.RemoteStore {
	if s.cacheRouter != nil {
		if r := s.cacheRouter.For(s.ownerID); cache.IsActive(r) {
			return r
		}
	}
	if cache.IsActive(s.remote) {
		return s.remote
	}
	return nil
}

// Issue generates a cryptographically random one-time ticket bound to accountID/uid.
func (s *Store) Issue(ctx context.Context, accountID string, uid int64, channels []string) (api.TicketGrant, error) {
	return s.IssueWithOptions(ctx, accountID, uid, false, channels, s.ttl)
}

// IssueWithOptions generates a one-time ticket with explicit role flag and TTL override.
func (s *Store) IssueWithOptions(ctx context.Context, accountID string, uid int64, superAdmin bool, channels []string, ttl time.Duration) (api.TicketGrant, error) {
	if accountID == "" {
		return api.TicketGrant{}, errors.New("accountID is required to issue a realtime ticket")
	}
	if ttl <= 0 {
		ttl = s.ttl
	}
	var buf [32]byte
	if _, err := io.ReadFull(entropy.Reader(s.random), buf[:]); err != nil {
		return api.TicketGrant{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(buf[:])
	now := clock.Now(s.clock).UTC()
	expiresAt := now.Add(ttl)
	rec := api.TicketIdentity{
		AccountID:  accountID,
		UID:        uid,
		SuperAdmin: superAdmin,
		Channels:   slices.Clone(channels),
		ExpiresAt:  expiresAt,
	}

	if remote := s.resolveRemote(); remote != nil {
		raw, err := json.Marshal(wireTicket{
			AccountID:  rec.AccountID,
			UID:        rec.UID,
			SuperAdmin: rec.SuperAdmin,
			Channels:   rec.Channels,
			ExpiresAt:  rec.ExpiresAt.UnixMilli(),
		})
		if err != nil {
			return api.TicketGrant{}, err
		}
		if err := remote.Set(ctx, remoteKeyPrefix+token, raw, ttl); err != nil {
			return api.TicketGrant{}, err
		}
		return api.TicketGrant{
			Ticket:    token,
			ExpiresAt: expiresAt.UnixMilli(),
			Channels:  slices.Clone(channels),
		}, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cache != nil {
		s.cache.Set(ctx, token, hotcache.Entry{
			Value: rec,
			TTL:   ttl,
		})
	} else {
		if len(s.fallback) >= s.maxEntries {
			s.sweepLocked(now)
			if len(s.fallback) >= s.maxEntries {
				return api.TicketGrant{}, ErrCapacityExceeded
			}
		}
		s.fallback[token] = rec
	}

	return api.TicketGrant{
		Ticket:    token,
		ExpiresAt: expiresAt.UnixMilli(),
		Channels:  slices.Clone(channels),
	}, nil
}

// Redeem atomically validates and consumes token so each ticket can only be used once.
func (s *Store) Redeem(ctx context.Context, token string) (api.TicketIdentity, bool) {
	if token == "" {
		return api.TicketIdentity{}, false
	}
	now := clock.Now(s.clock).UTC()

	s.mu.Lock()
	defer s.mu.Unlock()

	if remote := s.resolveRemote(); remote != nil {
		key := remoteKeyPrefix + token
		raw, found, err := remote.Get(ctx, key)
		if err != nil || !found || len(raw) == 0 {
			return api.TicketIdentity{}, false
		}
		if delErr := remote.Delete(ctx, key); delErr != nil {
			return api.TicketIdentity{}, false
		}
		var wt wireTicket
		if err := json.Unmarshal(raw, &wt); err != nil || wt.AccountID == "" {
			return api.TicketIdentity{}, false
		}
		rec := api.TicketIdentity{
			AccountID:  wt.AccountID,
			UID:        wt.UID,
			SuperAdmin: wt.SuperAdmin,
			Channels:   wt.Channels,
			ExpiresAt:  time.UnixMilli(wt.ExpiresAt).UTC(),
		}
		if !now.Before(rec.ExpiresAt) {
			return api.TicketIdentity{}, false
		}
		return rec, true
	}

	var rec api.TicketIdentity
	var ok bool
	if s.cache != nil {
		raw, found := s.cache.Get(ctx, token)
		if !found {
			return api.TicketIdentity{}, false
		}
		s.cache.Delete(token)
		rec, ok = raw.(api.TicketIdentity)
		if !ok {
			return api.TicketIdentity{}, false
		}
	} else {
		rec, ok = s.fallback[token]
		if !ok {
			return api.TicketIdentity{}, false
		}
		delete(s.fallback, token)
	}

	if !now.Before(rec.ExpiresAt) {
		return api.TicketIdentity{}, false
	}
	return rec, true
}

func (s *Store) sweepLocked(now time.Time) {
	for k, v := range s.fallback {
		if !now.Before(v.ExpiresAt) {
			delete(s.fallback, k)
		}
	}
}
