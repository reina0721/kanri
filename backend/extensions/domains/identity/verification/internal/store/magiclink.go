package store

import (
	"context"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
)

type magicLinkDoc struct {
	TokenHash      string     `json:"tokenHash"`
	AccountID      string     `json:"accountId,omitempty"`
	EmailLowerCase string     `json:"emailLowerCase"`
	CreatedAt      time.Time  `json:"createdAt"`
	ExpiresAt      time.Time  `json:"expiresAt"`
	UsedAt         *time.Time `json:"usedAt,omitempty"`
}

type MagicLinkStore struct {
	handle datastore.Handle
}

func NewMagicLinkStore(handle datastore.Handle) *MagicLinkStore {
	return &MagicLinkStore{handle: handle}
}

func (s *MagicLinkStore) col() (datastore.Collection, error) {
	if s == nil || s.handle == nil {
		return nil, datastore.ErrUnavailable
	}
	st, err := s.handle.Store()
	if err != nil {
		return nil, err
	}
	return st.Collection(ColMagicLink), nil
}

func (s *MagicLinkStore) InsertMagicLink(ctx context.Context, record api.MagicLinkTokenRecord) error {
	col, err := s.col()
	if err != nil {
		return err
	}
	doc := magicLinkDoc{
		TokenHash:      record.TokenHash,
		AccountID:      record.AccountID,
		EmailLowerCase: record.EmailLowerCase,
		CreatedAt:      record.CreatedAt.UTC(),
		ExpiresAt:      record.ExpiresAt.UTC(),
	}
	return col.Insert(ctx, doc)
}

func (s *MagicLinkStore) DeleteUnusedMagicLink(ctx context.Context, tokenHash string) error {
	col, err := s.col()
	if err != nil {
		return err
	}
	_, err = col.DeleteOne(ctx, datastore.And(datastore.Eq("tokenHash", tokenHash), datastore.Eq("usedAt", nil)))
	return err
}

func (s *MagicLinkStore) ConsumeMagicLink(ctx context.Context, tokenHash string, now time.Time) (api.MagicLinkResult, bool, error) {
	col, err := s.col()
	if err != nil {
		return api.MagicLinkResult{}, false, err
	}
	nowUTC := now.UTC()
	var doc magicLinkDoc
	found, err := col.FindOneAndUpdate(
		ctx,
		datastore.And(
			datastore.Eq("tokenHash", tokenHash),
			datastore.Eq("usedAt", nil),
			datastore.Gt("expiresAt", nowUTC),
		),
		datastore.NewUpdate().Set("usedAt", nowUTC),
		&doc,
		datastore.WithReturnAfter(false),
	)
	if err != nil || !found {
		return api.MagicLinkResult{}, false, err
	}
	return api.MagicLinkResult{
		AccountID:      doc.AccountID,
		EmailLowerCase: doc.EmailLowerCase,
	}, true, nil
}
