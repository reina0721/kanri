package store

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
)

type Invitation struct {
	InvitationID string `bson:"invitationId,omitempty"`
	CreatorUUID  string `bson:"creatorUUID"`
	CreatorUID   int64  `bson:"creatorUid"`
	Code         string `bson:"invitationCode"`
	Generated    int64  `bson:"generationDateTime"`
	Disabled     bool   `bson:"disabled"`
	Assignee     *int64 `bson:"assignee,omitempty"`
	AssigneeUUID string `bson:"assigneeUUID,omitempty"`
	Used         *int64 `bson:"usedDateTime,omitempty"`
	Created      int64  `bson:"createDateTime"`
	Edited       int64  `bson:"editDateTime"`
}

const invitations = "user-invitation-codes"

type Database = dbconn.Connection
type Issuer interface {
	LockIssuer(context.Context, int64, string) (string, int64, func() error, error)
}
type Store struct {
	Database Database
	Tx       transaction.Transactor
	Issuer   Issuer
}
