package store

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
)

type summaryDoc struct {
	UUID    string   `json:"UUID"`
	UID     int64    `json:"uid"`
	Email   string   `json:"email"`
	Roles   []string `json:"roles"`
	Created int64    `json:"userCreateDateTime"`
}

func (d summaryDoc) toSummary() api.AccountSummary {
	return api.AccountSummary{
		AccountID: d.UUID,
		UID:       d.UID,
		Email:     d.Email,
		Roles:     d.Roles,
		CreatedAt: d.Created,
	}
}

func (s *Store) ByAccountID(ctx context.Context, accountID string) (api.Credentials, error) {
	if accountID == "" {
		return api.Credentials{}, absentAccount{datastore.ErrNotFound}
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return api.Credentials{}, err
	}
	var account document
	found, err := col.FindOne(ctx, datastore.Eq("UUID", accountID), &account)
	if err != nil {
		return api.Credentials{}, normalizeMissing(err)
	}
	if !found {
		return api.Credentials{}, absentAccount{datastore.ErrNotFound}
	}
	return api.Credentials(account), nil
}

type directoryView struct{ store *Store }

func (s *Store) Directory() api.Directory { return directoryView{store: s} }

func (d directoryView) ByAccountID(ctx context.Context, accountID string) (api.AccountSummary, bool, error) {
	if accountID == "" {
		return api.AccountSummary{}, false, nil
	}
	col, err := d.store.col(ColUserAuths)
	if err != nil {
		return api.AccountSummary{}, false, err
	}
	var row summaryDoc
	found, err := col.FindOne(ctx, datastore.Eq("UUID", accountID), &row)
	if err != nil || !found {
		return api.AccountSummary{}, false, err
	}
	return row.toSummary(), true, nil
}

func (d directoryView) ByUID(ctx context.Context, uid int64) (api.AccountSummary, bool, error) {
	if uid <= 0 {
		return api.AccountSummary{}, false, nil
	}
	col, err := d.store.col(ColUserAuths)
	if err != nil {
		return api.AccountSummary{}, false, err
	}
	var row summaryDoc
	found, err := col.FindOne(ctx, datastore.Eq("uid", uid), &row)
	if err != nil || !found {
		return api.AccountSummary{}, false, err
	}
	return row.toSummary(), true, nil
}

func (d directoryView) BatchByAccountIDs(ctx context.Context, accountIDs []string) (map[string]api.AccountSummary, error) {
	out := make(map[string]api.AccountSummary, len(accountIDs))
	if len(accountIDs) == 0 {
		return out, nil
	}
	col, err := d.store.col(ColUserAuths)
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[summaryDoc](ctx, col, datastore.In("UUID", accountIDs...))
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.UUID] = row.toSummary()
	}
	return out, nil
}

func (d directoryView) BatchByUIDs(ctx context.Context, uids []int64) (map[int64]api.AccountSummary, error) {
	out := make(map[int64]api.AccountSummary, len(uids))
	if len(uids) == 0 {
		return out, nil
	}
	col, err := d.store.col(ColUserAuths)
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[summaryDoc](ctx, col, datastore.In("uid", uids...))
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.UID] = row.toSummary()
	}
	return out, nil
}
