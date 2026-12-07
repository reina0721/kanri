package store

import (
	"context"
	"sync"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

const (
	OwnerID         = "domains.invitations"
	accountsOwnerID = "domains.accounts"
	invitations     = "user-invitation-codes"
)

type Invitation struct {
	InvitationID string `json:"invitationId,omitempty"`
	CreatorUUID  string `json:"creatorUUID"`
	CreatorUID   int64  `json:"creatorUid"`
	Code         string `json:"invitationCode"`
	Generated    int64  `json:"generationDateTime"`
	Disabled     bool   `json:"disabled"`
	Assignee     *int64 `json:"assignee,omitempty"`
	AssigneeUUID string `json:"assigneeUUID,omitempty"`
	Used         *int64 `json:"usedDateTime,omitempty"`
	Created      int64  `json:"createDateTime"`
	Edited       int64  `json:"editDateTime"`
}

type Issuer interface {
	LockIssuer(context.Context, int64, string) (string, int64, func() error, error)
}

type Store struct {
	Router datastore.Router
	Handle datastore.Handle
	Issuer Issuer

	splitIssueMu sync.Mutex
}

func (s *Store) store() (datastore.Store, error) {
	if s == nil || s.Handle == nil {
		return nil, datastore.ErrUnavailable
	}
	return s.Handle.Store()
}
