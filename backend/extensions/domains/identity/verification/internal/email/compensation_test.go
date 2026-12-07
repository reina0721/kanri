package email_test

import (
	"bytes"
	"context"
	"errors"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/tests/compat/testdata/mongoadapters"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/action"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/testdata/verificationtest"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type deliveryFunc func(context.Context, string, string, string) error

func (f deliveryFunc) Deliver(ctx context.Context, m api.Message) (api.DeliveryResult, error) {
	return api.DeliveryResult{}, f(ctx, m.Recipient, m.Subject, m.HTML)
}

func TestCancelledDeliveryRestoresOnlyItsOwnGeneration(t *testing.T) {
	for _, newer := range []bool{false, true} {
		name := "unchanged"
		if newer {
			name = "another generation wins"
		}
		t.Run(name, func(t *testing.T) {
			fixture, db := verificationtest.New(t, mongoadapters.ForDatabase)
			now := time.Date(2026, 6, 17, 12, 0, 0, 0, time.Local)
			fixture.Now = func() time.Time { return now }
			input := action.Input{Email: "rollback@example.test", Purpose: "registration"}
			col := db.Collection("general-email-verification-codes")
			old, err := col.InsertOne(t.Context(), bson.D{{Key: "emailLowerCase", Value: input.Email}, {Key: "email", Value: input.Email}, {Key: "exclusive", Value: input.Purpose}, {Key: "used", Value: false}, {Key: "verificationCode", Value: "001111"}, {Key: "verificationCreatedDate", Value: now.Add(-time.Minute).UnixMilli()}, {Key: "totalCreateTimesToday", Value: 1}, {Key: "legacyMarker", Value: "preserved"}})
			if err != nil {
				t.Fatal(err)
			}
			filter := bson.M{"_id": old.InsertedID}
			previous, err := col.FindOne(t.Context(), filter).Raw()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			delivered := 0
			fixture.Mail.Mailer = deliveryFunc(func(_ context.Context, to, _, html string) error {
				delivered++
				// An independent read must see the reserved generation before delivery begins.
				var reserved struct {
					Code string `bson:"verificationCode"`
				}
				match := bson.M{"_id": old.InsertedID, "verificationCreatedDate": now.UnixMilli(), "exclusive": input.Purpose, "totalCreateTimesToday": 2, "used": false}
				if err := col.FindOne(t.Context(), match).Decode(&reserved); err != nil {
					t.Fatal("current reservation was not committed before delivery", err)
				}
				if to != input.Email || len(reserved.Code) != 6 || !strings.Contains(html, ">"+reserved.Code+"<") {
					t.Fatal("delivered message does not match the committed reservation")
				}
				if newer {
					result, err := col.UpdateOne(t.Context(), filter, bson.M{"$set": bson.M{"verificationCode": "002222", "verificationCreatedDate": now.Add(time.Millisecond).UnixMilli()}})
					if err != nil || result.MatchedCount != 1 {
						t.Fatal("newer reservation", err)
					}
				}
				cancel()
				return errors.New("rejected synthetic delivery")
			})
			result := fixture.Mail.SendCode(ctx, input, false)
			if delivered != 1 || result.Applied() || result.Code != action.DeliveryFailed {
				t.Fatal("delivery or compensation changed", delivered, result)
			}
			current, err := col.FindOne(t.Context(), filter).Raw()
			if err != nil {
				t.Fatal(err)
			}
			if newer {
				if current.Lookup("verificationCode").StringValue() != "002222" {
					t.Fatal("overwrote a newer reservation")
				}
			} else if !bytes.Equal(previous, current) {
				t.Fatal("did not restore original BSON bytes after caller cancellation")
			}
		})
	}
}

func TestBoundEmailHasSeparateFiveSendBudget(t *testing.T) {
	s, _ := verificationtest.New(t, mongoadapters.ForDatabase)
	s.Account.UUID, s.Account.Token, s.Account.Email, s.Account.Method = "verify", "session", "bound@example.test", "email"
	input := action.Input{UUID: "verify", Token: "session", Purpose: "general"}
	now := time.Date(2026, 6, 18, 12, 0, 0, 0, time.Local)
	s.Now = func() time.Time { return now }
	for i := 0; i < 5; i++ {
		r := s.Mail.SendCode(t.Context(), input, true)
		if !r.Applied() || r.Code != action.Sent {
			t.Fatal("bound send", i, r)
		}
		now = now.Add(time.Minute)
	}
	r := s.Mail.SendCode(t.Context(), input, true)
	if r.Applied() || !r.MaxSends || r.MaxAttempts || r.Cooling || s.Capture.Count != 5 {
		t.Fatal("bound budget", r)
	}
}
