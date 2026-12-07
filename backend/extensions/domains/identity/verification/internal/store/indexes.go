package store

import (
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

const (
	OwnerID               = "domains.verification"
	AccountsOwnerID       = "domains.accounts"
	ColGeneralEmail       = "general-email-verification-codes"
	ColFactorEmail        = "general-2fa-email-verification-codes"
	ColTOTP               = "user-totp-authenticators"
	ColMagicLink          = "magic-login-tokens"
	ColDeliveryStatements = "verification-delivery-statements"
)

// DeliveryStatementSchema declares the schema for verification-delivery-statements.
func DeliveryStatementSchema() datastore.SchemaSpec {
	return datastore.SchemaSpec{
		Collection: ColDeliveryStatements,
		Indexes: []datastore.IndexSpec{
			{
				Name: "delivery_review_idx",
				Keys: []datastore.IndexKey{
					{Field: "open"},
					{Field: "reservedAt"},
					{Field: "_id"},
				},
			},
		},
	}
}

// Schemas declares all collections and indexes owned by domains.verification.
func Schemas() []datastore.SchemaSpec {
	return []datastore.SchemaSpec{
		{
			Collection: ColGeneralEmail,
			Indexes: []datastore.IndexSpec{
				{Name: "email_unique", Keys: []datastore.IndexKey{{Field: "email"}}, Unique: true},
				{Name: "emailLowerCase_unique", Keys: []datastore.IndexKey{{Field: "emailLowerCase"}}, Unique: true},
			},
		},
		{
			Collection: ColFactorEmail,
			Indexes: []datastore.IndexSpec{
				{Name: "uuid_unique", Keys: []datastore.IndexKey{{Field: "uuid"}}, Unique: true},
			},
		},
		{
			Collection: ColTOTP,
			Indexes: []datastore.IndexSpec{
				{Name: "otpAuth_unique", Keys: []datastore.IndexKey{{Field: "otpAuth"}}, Unique: true},
				{Name: "UUID_secret_unique", Keys: []datastore.IndexKey{{Field: "UUID"}, {Field: "secret"}}, Unique: true},
			},
		},
		{
			Collection: ColMagicLink,
			Indexes: []datastore.IndexSpec{
				{Name: "tokenHash_unique", Keys: []datastore.IndexKey{{Field: "tokenHash"}}, Unique: true},
				{Name: "magic_link_expires_ttl", Keys: []datastore.IndexKey{{Field: "expiresAt"}}, TTL: true, ExpireAfter: 0},
				{Name: "magic_link_email_created", Keys: []datastore.IndexKey{{Field: "emailLowerCase"}, {Field: "createdAt", Desc: true}}},
			},
		},
		DeliveryStatementSchema(),
	}
}
