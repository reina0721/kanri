package store

import (
	"context"
	"strings"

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
	return toInvitationPage(rows, total), nil
}

func (s *Store) AdminListInvitations(ctx context.Context, filter api.AdminListFilter) (api.InvitationPage, error) {
	st, err := s.store()
	if err != nil {
		return api.InvitationPage{}, err
	}
	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	var conds []datastore.Filter
	switch strings.ToLower(strings.TrimSpace(filter.Status)) {
	case "", "all":
	case "available":
		conds = append(conds, datastore.Eq("disabled", false), datastore.Exists("usedDateTime", false))
	case "used":
		conds = append(conds, datastore.Exists("usedDateTime", true))
	case "disabled":
		conds = append(conds, datastore.Eq("disabled", true), datastore.Exists("usedDateTime", false))
	default:
		return api.InvitationPage{}, api.ErrInvalidInput
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		conds = append(conds, datastore.Or(
			datastore.ContainsFold("invitationCode", q),
			datastore.ContainsFold("note", q),
		))
	}
	f := datastore.And(conds...)
	col := st.Collection(invitations)
	total, err := col.Count(ctx, f)
	if err != nil {
		return api.InvitationPage{}, err
	}
	if total == 0 {
		return api.InvitationPage{Items: []api.InvitationListItem{}, Total: 0}, nil
	}
	rows, err := datastore.FindAll[Invitation](
		ctx,
		col,
		f,
		datastore.WithSort(datastore.Desc("generationDateTime"), datastore.Desc("invitationId")),
		datastore.WithSkip(int64((page-1)*pageSize)),
		datastore.WithLimit(int64(pageSize)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.InvitationPage{}, err
	}
	return toInvitationPage(rows, total), nil
}

func toInvitationPage(rows []Invitation, total int64) api.InvitationPage {
	items := make([]api.InvitationListItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, api.InvitationListItem{
			InvitationID: row.InvitationID,
			CreatorUID:   row.CreatorUID,
			CreatorUUID:  row.CreatorUUID,
			Code:         row.Code,
			Generated:    row.Generated,
			Disabled:     row.Disabled,
			Assignee:     row.Assignee,
			AssigneeUUID: row.AssigneeUUID,
			Used:         row.Used,
			Note:         row.Note,
		})
	}
	return api.InvitationPage{Items: items, Total: total}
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
