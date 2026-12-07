// Package tickets implements a bounded, single-use short-lived ticket store
// for authenticating cross-origin WebSocket and SSE handshakes.
package tickets

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"slices"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/realtime/gateway/api"
)

const (
	CacheNamespaceName = "realtime-gateway-tickets"
	DefaultTTL         = 30 * time.Second
	DefaultMaxEntries  = 16384
)

// ErrCapacityExceeded is returned when the bounded fallback ticket table is full.
var ErrCapacityExceeded = errors.New("realtime ticket capacity exceeded")

// Store issues and atomically redeems short-lived single-use tickets.
type Store struct {
	ttl        time.Duration
	maxEntries int
	clock      clock.Source
	random     io.Reader
	cache      hotcache.Namespace

	mu       sync.Mutex
	fallback map[string]api.TicketIdentity
}

// Options configures ticket Store construction.
type Options struct {
	HotCache   hotcache.Factory
	Clock      clock.Source
	Random     io.Reader
	TTL        time.Duration
	MaxEntries int
}

// NewStore creates a bounded ticket store backed by hotcache when available.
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
		ttl:        ttl,
		maxEntries: maxEntries,
		clock:      opts.Clock,
		random:     opts.Random,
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

// Issue generates a cryptographically random one-time ticket bound to accountID/uid.
func (s *Store) Issue(ctx context.Context, accountID string, uid int64, channels []string) (api.TicketGrant, error) {
	if accountID == "" {
		return api.TicketGrant{}, errors.New("accountID is required to issue a realtime ticket")
	}
	var buf [32]byte
	if _, err := io.ReadFull(entropy.Reader(s.random), buf[:]); err != nil {
		return api.TicketGrant{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(buf[:])
	now := clock.Now(s.clock).UTC()
	expiresAt := now.Add(s.ttl)
	rec := api.TicketIdentity{
		AccountID: accountID,
		UID:       uid,
		Channels:  slices.Clone(channels),
		ExpiresAt: expiresAt,
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cache != nil {
		s.cache.Set(ctx, token, hotcache.Entry{
			Value: rec,
			TTL:   s.ttl,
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
