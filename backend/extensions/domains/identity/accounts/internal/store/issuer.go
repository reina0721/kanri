package store

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

func (s *Store) LockIssuer(ctx context.Context, uid int64, token string) (string, int64, func() error, error) {
	st, err := s.store()
	if err != nil {
		return "", 0, nil, err
	}
	col := st.Collection(ColUserAuths)
	filters := []datastore.Filter{datastore.Eq("uid", uid)}
	if token != "" {
		filters = append(filters, datastore.Eq("token", token))
	}
	filter := datastore.And(filters...)
	if st.InTx(ctx) {
		if err := col.LockForUpdate(ctx, filter); err != nil && !errors.Is(err, datastore.ErrNotFound) {
			return "", 0, nil, err
		}
	}
	var issuer struct {
		UUID    string `json:"UUID"`
		Created int64  `json:"userCreateDateTime"`
	}
	found, err := col.FindOne(ctx, filter, &issuer)
	if err != nil {
		return "", 0, nil, err
	}
	if !found {
		return "", 0, nil, absentAccount{datastore.ErrNotFound}
	}
	return issuer.UUID, issuer.Created, func() error { return nil }, nil
}
