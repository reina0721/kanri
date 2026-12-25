package store

import (
	"context"
	"errors"
	"io"
	"slices"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/api"
)

const (
	accountHydrationCacheName    = "pats-account-hydration"
	accountHydrationCacheEntries = 2048
	accountHydrationCacheTTL     = 30 * time.Second
)

type hydratedAccount struct {
	UID            int64
	LifecycleState string
	MutedUntil     *int64
	BannedUntil    *int64
}

// PATStore implements api.Store over an engine-agnostic datastore.Handle.
type PATStore struct {
	Handle       datastore.Handle
	Accounts     api.AccountDirectory
	Lifecycle    api.AccountLifecycle
	Restrictions api.AccountRestrictions
	Clock        clock.Source
	Random       io.Reader

	accountCache hotcache.Namespace
}

// NewPATStore initializes a PATStore and optionally attaches a bounded L1 hydration cache.
func NewPATStore(handle datastore.Handle, cacheFactory hotcache.Factory, accounts api.AccountDirectory, lifecycle api.AccountLifecycle, clk clock.Source, rng io.Reader) (*PATStore, error) {
	return NewPATStoreWithRestrictions(handle, cacheFactory, accounts, lifecycle, nil, clk, rng)
}

// NewPATStoreWithRestrictions initializes a PATStore with optional account restriction hydration.
func NewPATStoreWithRestrictions(handle datastore.Handle, cacheFactory hotcache.Factory, accounts api.AccountDirectory, lifecycle api.AccountLifecycle, restrictions api.AccountRestrictions, clk clock.Source, rng io.Reader) (*PATStore, error) {
	st := &PATStore{
		Handle:       handle,
		Accounts:     accounts,
		Lifecycle:    lifecycle,
		Restrictions: restrictions,
		Clock:        clk,
		Random:       rng,
	}
	if cacheFactory != nil {
		ns, err := cacheFactory.Namespace(hotcache.Spec{
			Name:       accountHydrationCacheName,
			MaxEntries: accountHydrationCacheEntries,
			DefaultTTL: accountHydrationCacheTTL,
		})
		if err != nil {
			return nil, err
		}
		st.accountCache = ns
	}
	return st, nil
}

// PurgeCaches clears domain-local L1 caches after a live store binding switch.
func (s *PATStore) PurgeCaches() {
	if s != nil && s.accountCache != nil {
		s.accountCache.Purge()
	}
}

// InvalidateAccount evicts one account's hydrated lifecycle/restriction state from L1.
func (s *PATStore) InvalidateAccount(accountID string) {
	if s == nil || s.accountCache == nil {
		return
	}
	if accountID == "" {
		s.accountCache.Purge()
		return
	}
	s.accountCache.Delete(accountID)
}

func (s *PATStore) col() (datastore.Collection, error) {
	if s == nil || s.Handle == nil {
		return nil, errors.New("pat store datastore unavailable")
	}
	st, err := s.Handle.Store()
	if err != nil {
		return nil, err
	}
	return st.Collection(colPersonalAccessTokens), nil
}

func (s *PATStore) newID() (string, error) {
	return entropy.UUIDv7(s.Random)
}

func (s *PATStore) CreateToken(ctx context.Context, in api.CreateTokenInput) (api.TokenRecord, error) {
	col, err := s.col()
	if err != nil {
		return api.TokenRecord{}, err
	}
	if in.MaxActive > 0 {
		activeFilter := datastore.And(
			datastore.Eq("accountId", in.AccountID),
			datastore.Eq("revokedAt", nil),
			datastore.Gt("expiresAt", in.Now),
		)
		cnt, err := col.Count(ctx, activeFilter)
		if err != nil {
			return api.TokenRecord{}, err
		}
		if int(cnt) >= in.MaxActive {
			return api.TokenRecord{}, api.ErrLimitReached
		}
	}

	tokenID, err := s.newID()
	if err != nil {
		return api.TokenRecord{}, err
	}
	doc := patDoc{
		TokenID:     tokenID,
		AccountID:   in.AccountID,
		UID:         in.UID,
		Name:        in.Name,
		TokenPrefix: in.TokenPrefix,
		TokenHash:       in.TokenHash,
		Scopes:          slices.Clone(in.Scopes),
		AllowedSpaceIDs: slices.Clone(in.AllowedSpaceIDs),
		ExpiresAt:       in.ExpiresAt,
		CreatedAt:   in.Now,
	}
	if err := col.Insert(ctx, doc); err != nil {
		if errors.Is(err, datastore.ErrDuplicateKey) {
			return api.TokenRecord{}, api.ErrDuplicate
		}
		return api.TokenRecord{}, err
	}
	return doc.toAPI(), nil
}

func (s *PATStore) ListByAccount(ctx context.Context, accountID string) ([]api.TokenRecord, error) {
	col, err := s.col()
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[patDoc](
		ctx,
		col,
		datastore.Eq("accountId", accountID),
		datastore.WithSort(datastore.Desc("createdAt")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.TokenRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.toAPI())
	}
	return out, nil
}

func (s *PATStore) FindByHash(ctx context.Context, tokenHash string) (api.TokenRecord, bool, error) {
	col, err := s.col()
	if err != nil {
		return api.TokenRecord{}, false, err
	}
	if tokenHash == "" {
		return api.TokenRecord{}, false, nil
	}
	var doc patDoc
	found, err := col.FindOne(ctx, datastore.Eq("tokenHash", tokenHash), &doc, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.TokenRecord{}, false, err
	}
	if !found {
		return api.TokenRecord{}, false, nil
	}
	rec := doc.toAPI()
	h, ok, err := s.hydrateAccount(ctx, rec.AccountID)
	if err != nil {
		return api.TokenRecord{}, false, err
	}
	if ok {
		if h.UID > 0 {
			rec.UID = h.UID
		}
		if h.LifecycleState != "" {
			rec.LifecycleState = h.LifecycleState
		}
		rec.MutedUntil = h.MutedUntil
		rec.BannedUntil = h.BannedUntil
	}
	return rec, true, nil
}

func (s *PATStore) hydrateAccount(ctx context.Context, accountID string) (hydratedAccount, bool, error) {
	if accountID == "" || (s.Accounts == nil && s.Lifecycle == nil && s.Restrictions == nil) {
		return hydratedAccount{}, false, nil
	}
	loaded, err := hotcache.GetOrLoad(ctx, s.accountCache, accountID, func(loadCtx context.Context) (hydratedAccount, error) {
		var out hydratedAccount
		if s.Accounts != nil {
			acct, ok, err := s.Accounts.ByAccountID(loadCtx, accountID)
			if err != nil {
				return hydratedAccount{}, err
			}
			if ok {
				out.UID = acct.UID
			}
		}
		if s.Lifecycle != nil {
			lc, ok, err := s.Lifecycle.GetLifecycle(loadCtx, accountID)
			if err != nil {
				return hydratedAccount{}, err
			}
			if ok {
				out.LifecycleState = lc.State
			}
		}
		if s.Restrictions != nil {
			rs, ok, err := s.Restrictions.GetRestriction(loadCtx, accountID)
			if err != nil {
				return hydratedAccount{}, err
			}
			if ok {
				if rs.RestrictionState == "banned" {
					if rs.BannedUntil != nil {
						v := *rs.BannedUntil
						out.BannedUntil = &v
					} else {
						perm := int64(1<<62 - 1)
						out.BannedUntil = &perm
					}
				}
				if rs.RestrictionState == "muted" {
					if rs.MutedUntil != nil {
						v := *rs.MutedUntil
						out.MutedUntil = &v
					} else {
						perm := int64(1<<62 - 1)
						out.MutedUntil = &perm
					}
				}
			}
		}
		return out, nil
	})
	if err != nil {
		return hydratedAccount{}, false, err
	}
	return loaded, true, nil
}

func (s *PATStore) RevokeToken(ctx context.Context, accountID, tokenID string, now int64) (api.TokenRecord, error) {
	col, err := s.col()
	if err != nil {
		return api.TokenRecord{}, err
	}
	var doc patDoc
	found, err := col.FindOneAndUpdate(
		ctx,
		datastore.And(datastore.Eq("tokenId", tokenID), datastore.Eq("accountId", accountID)),
		datastore.NewUpdate().Set("revokedAt", now),
		&doc,
		datastore.WithReturnAfter(true),
	)
	if err != nil {
		return api.TokenRecord{}, err
	}
	if !found {
		return api.TokenRecord{}, api.ErrNotFound
	}
	return doc.toAPI(), nil
}

// RevokeAllForAccount marks all non-revoked PATs of an account as revoked and returns their token hashes for cache eviction.
func (s *PATStore) RevokeAllForAccount(ctx context.Context, accountID string, now int64) ([]string, error) {
	col, err := s.col()
	if err != nil {
		return nil, err
	}
	existing, err := s.ListByAccount(ctx, accountID)
	if err != nil {
		return nil, err
	}
	hashes := make([]string, 0, len(existing))
	for _, rec := range existing {
		if rec.RevokedAt == nil {
			hashes = append(hashes, rec.TokenHash)
		}
	}
	filter := datastore.And(
		datastore.Eq("accountId", accountID),
		datastore.Eq("revokedAt", nil),
	)
	if _, err := col.UpdateMany(ctx, filter, datastore.NewUpdate().Set("revokedAt", now)); err != nil {
		return nil, err
	}
	if s.accountCache != nil {
		s.accountCache.Delete(accountID)
	}
	return hashes, nil
}

func (s *PATStore) BatchUpdateLastUsed(ctx context.Context, updates map[string]int64) error {
	if s == nil || s.Handle == nil || len(updates) == 0 {
		return nil
	}
	col, err := s.col()
	if err != nil {
		return err
	}
	// rtt-guard:bounded distinct per-token lastUsedAt timestamps flushed asynchronously
	for tokenID, ts := range updates {
		if tokenID == "" || ts <= 0 {
			continue
		}
		filter := datastore.And(
			datastore.Eq("tokenId", tokenID),
			datastore.Or(datastore.Eq("lastUsedAt", nil), datastore.Lt("lastUsedAt", ts)),
		)
		if _, err := col.UpdateOne(ctx, filter, datastore.NewUpdate().Set("lastUsedAt", ts)); err != nil {
			return err
		}
	}
	return nil
}

func (s *PATStore) ExportAccountData(ctx context.Context, accountID string) ([]api.TokenRecord, error) {
	return s.ListByAccount(ctx, accountID)
}

func (s *PATStore) CleanupAccountData(ctx context.Context, accountID string) ([]string, error) {
	col, err := s.col()
	if err != nil {
		return nil, err
	}
	if s.accountCache != nil {
		s.accountCache.Delete(accountID)
	}
	existing, err := s.ListByAccount(ctx, accountID)
	if err != nil {
		return nil, err
	}
	hashes := make([]string, 0, len(existing))
	for _, rec := range existing {
		if rec.TokenHash != "" {
			hashes = append(hashes, rec.TokenHash)
		}
	}
	if _, err := col.DeleteMany(ctx, datastore.Eq("accountId", accountID)); err != nil {
		return nil, err
	}
	return hashes, nil
}
