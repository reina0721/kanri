package api

import (
	"context"
	"errors"
	"regexp"
)

type Invitation struct {
	InvitationID string
	CreatorUUID  string
	CreatorUID   int64
	Code         string
	Generated    int64
	Disabled     bool
	Assignee     *int64
	AssigneeUUID string
	Used         *int64
	Created      int64
	Edited       int64
}

type InvitationListItem struct {
	InvitationID string
	CreatorUID   int64
	Code         string
	Generated    int64
	Disabled     bool
	Assignee     *int64
	AssigneeUUID string
	Used         *int64
}

type InvitationPage struct {
	Items []InvitationListItem
	Total int64
}

// Neutral 12-character grouped code format (no legacy KIRA- branding).
var format = regexp.MustCompile("^[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}$")

func ValidCode(code string) bool { return format.MatchString(code) }

var (
	ErrOriginDenied       = errors.New("invitation origin denied")
	ErrNewAccountCooldown = errors.New("account too new")
	ErrInvitationCooldown = errors.New("recent invitation")
	ErrNotFound           = errors.New("invitation or issuer absent")
	ErrCodeTaken          = errors.New("invitation code already issued")
)

type Repository interface {
	Invitation(context.Context, string) (Invitation, error)
	MyInvitations(ctx context.Context, uid int64, page, pageSize int) (InvitationPage, error)
	CreateInvitation(context.Context, int64, string, string, int64, func() bool) (Invitation, error)
	DisableInvitation(ctx context.Context, code string, now int64) error
}
