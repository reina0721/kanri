package store

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

const (
	OwnerID                 = "domains.accounts"
	ColUserAuths            = "user-auths"
	ColFactorResetReceipts  = "factor-reset-receipts"
	ColUserSessions         = "user_sessions"
	ColSequenceValues       = "sequence-values"
	ColRegistrationPolicies = "registration-policies"
	ColEntranceQuizBank     = "entrance-quiz-bank"
	ColEntranceQuizPasses   = "entrance-quiz-passes"
)

func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: ColUserAuths,
			Indexes: []datastore.IndexSpec{
				{Name: "UUID_1", Keys: []datastore.IndexKey{{Field: "UUID"}}, Unique: true},
				{Name: "uid_1", Keys: []datastore.IndexKey{{Field: "uid", KeyType: datastore.ValueNumber}}, Unique: true},
				{Name: "email_1", Keys: []datastore.IndexKey{{Field: "email"}}, Unique: true},
				{Name: "emailLowerCase_1", Keys: []datastore.IndexKey{{Field: "emailLowerCase"}}, Unique: true},
				{
					Name: "account_restriction_state",
					Keys: []datastore.IndexKey{
						{Field: "restrictionState"},
						{Field: "restrictedAt", Desc: true, KeyType: datastore.ValueNumber},
						{Field: "uid", KeyType: datastore.ValueNumber},
					},
				},
				{
					Name: "account_lifecycle_scheduled_deletion",
					Keys: []datastore.IndexKey{
						{Field: "lifecycleState"},
						{Field: "scheduledDeletionAt", KeyType: datastore.ValueNumber},
					},
				},
			},
		},
		{
			Collection: ColUserSessions,
			Indexes: []datastore.IndexSpec{
				{Name: "sessionId_1", Keys: []datastore.IndexKey{{Field: "sessionId"}}, Unique: true},
				{Name: "tokenHash_1", Keys: []datastore.IndexKey{{Field: "tokenHash"}}, Unique: true},
				{
					Name: "account_active_sessions",
					Keys: []datastore.IndexKey{
						{Field: "accountId"},
						{Field: "revokedAt"},
					},
				},
				{
					Name:        "session_expires_ttl",
					Keys:        []datastore.IndexKey{{Field: "expiresAtDate"}},
					TTL:         true,
					ExpireAfter: 0,
				},
			},
		},
		{
			Collection: ColFactorResetReceipts,
			Indexes:    []datastore.IndexSpec{{Name: "account_reset_request", Keys: []datastore.IndexKey{{Field: "accountId"}, {Field: "requestKey"}}, Unique: true}},
		},
		{
			Collection: ColSequenceValues,
		},
		{
			Collection: ColRegistrationPolicies,
		},
		{
			Collection: ColEntranceQuizBank,
			Indexes: []datastore.IndexSpec{
				{Name: "questionId_1", Keys: []datastore.IndexKey{{Field: "questionId"}}, Unique: true},
				{
					Name: "entrance_quiz_active_order",
					Keys: []datastore.IndexKey{
						{Field: "active"},
						{Field: "order"},
					},
				},
			},
		},
		{
			Collection: ColEntranceQuizPasses,
			Indexes: []datastore.IndexSpec{
				{Name: "tokenHash_1", Keys: []datastore.IndexKey{{Field: "tokenHash"}}, Unique: true},
				{
					Name:        "entrance_quiz_pass_expires_ttl",
					Keys:        []datastore.IndexKey{{Field: "expiresAtDate"}},
					TTL:         true,
					ExpireAfter: 0,
				},
			},
		},
	}
}

func Ensure(ctx context.Context, ds datastore.Store) error {
	return datastore.EnsureSchemas(ctx, ds, Schemas())
}
