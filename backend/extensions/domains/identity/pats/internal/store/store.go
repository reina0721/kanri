package store

import (
	"context"
	"errors"
	"io"
	"slices"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/api"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

const (
	accountHydrationCacheName    = "pats-account-hydration"
	accountHydrationCacheEntries = 2048
	accountHydrationCacheTTL     = 30 * time.Second
)

type hydratedAccount struct {
	UID            int64
	LifecycleState string
}

// PATStore implements api.Store on MongoDB collection personal-access-tokens.
type PATStore struct {
	DB        dbconn.Connection
	Accounts  api.AccountDirectory
	Lifecycle api.AccountLifecycle
	Clock     clock.Source
	Random    io.Reader

	accountCache hotcache.Namespace
}

// NewPATStore initializes a PATStore and optionally attaches a bounded L1 hydration cache.
func NewPATStore(db dbconn.Connection, cacheFactory hotcache.Factory, accounts api.AccountDirectory, lifecycle api.AccountLifecycle, clk clock.Source, rng io.Reader) (*PATStore, error) {
	st := &PATStore{
		DB:        db,
		Accounts:  accounts,
		Lifecycle: lifecycle,
		Clock:     clk,
		Random:    rng,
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

func (s *PATStore) col() *mongo.Collection {
	return dbconn.Database(s.DB).Collection(colPersonalAccessTokens, options.Collection().SetReadPreference(readpref.Primary()))
}

func (s *PATStore) newID() (string, error) {
	return entropy.UUIDv7(s.Random)
}

func (s *PATStore) CreateToken(ctx context.Context, in api.CreateTokenInput) (api.TokenRecord, error) {
	if s.DB == nil {
		return api.TokenRecord{}, errors.New("pat store database unavailable")
	}
	if in.MaxActive > 0 {
		activeFilter := bson.M{
			"accountId": in.AccountID,
			"revokedAt": nil,
			"expiresAt": bson.M{"$gt": in.Now},
		}
		cnt, err := s.col().CountDocuments(ctx, activeFilter)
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
		TokenHash:   in.TokenHash,
		Scopes:      slices.Clone(in.Scopes),
		ExpiresAt:   in.ExpiresAt,
		CreatedAt:   in.Now,
	}
	if _, err := s.col().InsertOne(ctx, doc); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return api.TokenRecord{}, api.ErrDuplicate
		}
		return api.TokenRecord{}, err
	}
	return doc.toAPI(), nil
}

func (s *PATStore) ListByAccount(ctx context.Context, accountID string) ([]api.TokenRecord, error) {
	if s.DB == nil {
		return nil, errors.New("pat store database unavailable")
	}
	cur, err := s.col().Find(
		ctx,
		bson.M{"accountId": accountID},
		options.Find().SetSort(bson.D{{Key: "createdAt", Value: -1}}),
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		// Cursor iteration completed or failed; close error does not alter decoded records.
		_ = cur.Close(ctx)
	}()
	out := []api.TokenRecord{}
	for cur.Next(ctx) {
		var row patDoc
		if err := cur.Decode(&row); err != nil {
			return nil, err
		}
		out = append(out, row.toAPI())
	}
	return out, cur.Err()
}

func (s *PATStore) FindByHash(ctx context.Context, tokenHash string) (api.TokenRecord, bool, error) {
	if s.DB == nil {
		return api.TokenRecord{}, false, errors.New("pat store database unavailable")
	}
	if tokenHash == "" {
		return api.TokenRecord{}, false, nil
	}
	var doc patDoc
	err := s.col().FindOne(ctx, bson.M{"tokenHash": tokenHash}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.TokenRecord{}, false, nil
	}
	if err != nil {
		return api.TokenRecord{}, false, err
	}
	rec := doc.toAPI()
	if h, ok := s.hydrateAccount(ctx, rec.AccountID); ok {
		if h.UID > 0 {
			rec.UID = h.UID
		}
		if h.LifecycleState != "" {
			rec.LifecycleState = h.LifecycleState
		}
	}
	return rec, true, nil
}

func (s *PATStore) hydrateAccount(ctx context.Context, accountID string) (hydratedAccount, bool) {
	if accountID == "" || (s.Accounts == nil && s.Lifecycle == nil) {
		return hydratedAccount{}, false
	}
	loaded, err := hotcache.GetOrLoad(ctx, s.accountCache, accountID, func(loadCtx context.Context) (hydratedAccount, error) {
		var out hydratedAccount
		if s.Accounts != nil {
			if acct, ok, err := s.Accounts.ByAccountID(loadCtx, accountID); err == nil && ok {
				out.UID = acct.UID
			}
		}
		if s.Lifecycle != nil {
			if lc, ok, err := s.Lifecycle.GetLifecycle(loadCtx, accountID); err == nil && ok {
				out.LifecycleState = lc.State
			}
		}
		return out, nil
	})
	if err != nil {
		return hydratedAccount{}, false
	}
	return loaded, true
}

func (s *PATStore) RevokeToken(ctx context.Context, accountID, tokenID string, now int64) (api.TokenRecord, error) {
	if s.DB == nil {
		return api.TokenRecord{}, errors.New("pat store database unavailable")
	}
	var doc patDoc
	err := s.col().FindOneAndUpdate(
		ctx,
		bson.M{"tokenId": tokenID, "accountId": accountID},
		bson.M{"$set": bson.M{"revokedAt": now}},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.TokenRecord{}, api.ErrNotFound
	}
	if err != nil {
		return api.TokenRecord{}, err
	}
	return doc.toAPI(), nil
}

func (s *PATStore) BatchUpdateLastUsed(ctx context.Context, updates map[string]int64) error {
	if s.DB == nil || len(updates) == 0 {
		return nil
	}
	models := make([]mongo.WriteModel, 0, len(updates))
	for tokenID, ts := range updates {
		if tokenID == "" || ts <= 0 {
			continue
		}
		models = append(models, mongo.NewUpdateOneModel().
			SetFilter(bson.M{"tokenId": tokenID}).
			SetUpdate(bson.M{"$max": bson.M{"lastUsedAt": ts}}))
	}
	if len(models) == 0 {
		return nil
	}
	_, err := s.col().BulkWrite(ctx, models, options.BulkWrite().SetOrdered(false))
	return err
}

func (s *PATStore) ExportAccountData(ctx context.Context, accountID string) ([]api.TokenRecord, error) {
	return s.ListByAccount(ctx, accountID)
}

func (s *PATStore) CleanupAccountData(ctx context.Context, accountID string) ([]string, error) {
	if s.DB == nil {
		return nil, errors.New("pat store database unavailable")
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
	if _, err := s.col().DeleteMany(ctx, bson.M{"accountId": accountID}); err != nil {
		return nil, err
	}
	return hashes, nil
}
