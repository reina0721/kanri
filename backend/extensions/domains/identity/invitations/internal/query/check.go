package query

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/api"
)

type Accounts struct {
	Store api.Repository
}

type Availability uint8

const (
	InvalidCode Availability = iota
	CheckFailed
	Unavailable
	Available
)

func (s *Accounts) CheckInvitation(ctx context.Context, code string) (Availability, error) {
	if !api.ValidCode(code) {
		return InvalidCode, nil
	}
	invite, err := s.Store.Invitation(ctx, code)
	if err != nil && !errors.Is(err, api.ErrNotFound) {
		return CheckFailed, err
	}
	if err != nil || invite.Disabled || invite.Assignee != nil {
		return Unavailable, nil
	}
	return Available, nil
}
