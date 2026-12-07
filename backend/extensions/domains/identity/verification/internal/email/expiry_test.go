package email_test

import (
	"testing"
	"time"

	settings "github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/testdata/verificationtest"
	"github.com/reina0721/kanri/backend/tests/compat/testdata/mongoadapters"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type quotaSection map[string]string

func (s quotaSection) Lookup(key string) (string, bool) {
	value, ok := s[key]
	return value, ok
}

func TestIndependentEmailExpiryBoundaries(t *testing.T) {
	s, db := verificationtest.New(t, mongoadapters.ForDatabase)
	cfg, err := settings.Load(t.Context(), quotaSection{
		"GENERAL_EMAIL_VERIFICATION_CODE_TIMEOUT_MILLISECONDS":     "75",
		"GENERAL_2FA_EMAIL_VERIFICATION_CODE_TIMEOUT_MILLISECONDS": "125",
	})
	if err != nil {
		t.Fatal(err)
	}
	s.Limits = cfg
	issued := time.Unix(1700000000, 0)
	now := issued
	s.Now = func() time.Time { return now }
	for _, tc := range []struct {
		bound                  bool
		collection, key, owner string
		window                 time.Duration
	}{
		{false, "general-email-verification-codes", "emailLowerCase", "reader@example.test", 75 * time.Millisecond},
		{true, "general-2fa-email-verification-codes", "uuid", "reader", 125 * time.Millisecond},
	} {
		_, err := db.Collection(tc.collection).InsertOne(t.Context(), bson.M{
			tc.key: tc.owner, "exclusive": "login", "verificationCode": "001234", "verificationCreatedDate": issued.UnixMilli(), "used": false,
		})
		if err != nil {
			t.Fatal(err)
		}
		now = issued.Add(tc.window)
		if _, err := s.CheckEmail(t.Context(), tc.bound, tc.owner, "001234", "login"); err != nil {
			t.Fatalf("%s code rejected at inclusive expiry boundary: %v", tc.collection, err)
		}
		now = now.Add(time.Millisecond)
		if _, err := s.CheckEmail(t.Context(), tc.bound, tc.owner, "001234", "login"); err == nil {
			t.Fatalf("%s code accepted one millisecond after expiry", tc.collection)
		}
	}
}
