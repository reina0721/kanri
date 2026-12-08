package query

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/api"
)

type ListState uint8

const (
	ListFailed ListState = iota
	Listed
)

type List struct {
	State ListState
	Page  api.InvitationPage
	Cause error
}

func (s *Accounts) MyInvitations(ctx context.Context, uid int64, page, pageSize int) List {
	result, err := s.Store.MyInvitations(ctx, uid, page, pageSize)
	if err != nil {
		return List{State: ListFailed, Cause: err}
	}
	return List{State: Listed, Page: result}
}

func (s *Accounts) AdminListInvitations(ctx context.Context, filter api.AdminListFilter) (api.InvitationPage, error) {
	return s.Store.AdminListInvitations(ctx, filter)
}

func (s *Accounts) AdminInspect(ctx context.Context, code string) (api.Invitation, error) {
	if !api.ValidCode(code) {
		return api.Invitation{}, api.ErrInvalidInput
	}
	return s.Store.Invitation(ctx, code)
}

type AssigneeState uint8

const (
	InvalidInvitation AssigneeState = iota
	Unassigned
	UserNotFound
	UserLookupFailed
	UserFound
)

type Assignee struct {
	State     AssigneeState
	UID       int64
	AccountID string
	UsedAt    *int64
	Cause     error
}

func (s *Accounts) InvitationUser(ctx context.Context, code string) Assignee {
	if !api.ValidCode(code) {
		return Assignee{State: InvalidInvitation}
	}
	invite, err := s.Store.Invitation(ctx, code)
	if errors.Is(err, api.ErrNotFound) {
		return Assignee{State: UserNotFound, Cause: err}
	}
	if err != nil {
		return Assignee{State: UserLookupFailed, Cause: err}
	}
	if !invite.Disabled && invite.Assignee == nil {
		return Assignee{State: Unassigned}
	}
	if invite.Assignee == nil || *invite.Assignee <= 0 || invite.AssigneeUUID == "" {
		return Assignee{State: UserNotFound}
	}
	return Assignee{State: UserFound, UID: *invite.Assignee, AccountID: invite.AssigneeUUID, UsedAt: invite.Used}
}
