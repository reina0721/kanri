package store

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/api"
)

func (s *Store) Invitation(ctx context.Context, code string) (api.Invitation, error) {
	st, err := s.store()
	if err != nil {
		return api.Invitation{}, err
	}
	var invitation Invitation
	found, err := st.Collection(invitations).FindOne(ctx, datastore.Eq("invitationCode", code), &invitation, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.Invitation{}, err
	}
	if !found {
		return api.Invitation{}, api.ErrNotFound
	}
	return api.Invitation(invitation), nil
}

func (s *Store) MyInvitations(ctx context.Context, uid int64, page, pageSize int) (api.InvitationPage, error) {
	st, err := s.store()
	if err != nil {
		return api.InvitationPage{}, err
	}
	col := st.Collection(invitations)
	filter := datastore.Eq("creatorUid", uid)
	total, err := col.Count(ctx, filter)
	if err != nil {
		return api.InvitationPage{}, err
	}
	if total == 0 {
		return api.InvitationPage{Items: []api.InvitationListItem{}, Total: 0}, nil
	}
	skip := int64(page-1) * int64(pageSize)
	rows, err := datastore.FindAll[Invitation](
		ctx,
		col,
		filter,
		datastore.WithSort(datastore.Desc("generationDateTime"), datastore.Desc("invitationId")),
		datastore.WithSkip(skip),
		datastore.WithLimit(int64(pageSize)),
	)
	if err != nil {
		return api.InvitationPage{}, err
	}
	items := make([]api.InvitationListItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, api.InvitationListItem{
			InvitationID: row.InvitationID,
			CreatorUID:   row.CreatorUID,
			Code:         row.Code,
			Generated:    row.Generated,
			Disabled:     row.Disabled,
			Assignee:     row.Assignee,
			AssigneeUUID: row.AssigneeUUID,
			Used:         row.Used,
		})
	}
	return api.InvitationPage{Items: items, Total: total}, nil
}

func (s *Store) DisableInvitation(ctx context.Context, code string, now int64) error {
	st, err := s.store()
	if err != nil {
		return err
	}
	matched, err := st.Collection(invitations).UpdateOne(
		ctx,
		datastore.Eq("invitationCode", code),
		datastore.NewUpdate().Set("disabled", true).Set("editDateTime", now),
	)
	if err != nil {
		return err
	}
	if matched == 0 {
		return api.ErrNotFound
	}
	return nil
}
