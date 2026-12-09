package email_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/action"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/testdata/verificationtest"
)

type deliveryFunc func(context.Context, string, string, string) error

func (deliveryFunc) Ready(context.Context) (bool, error) { return true, nil }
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
			fixture, st := verificationtest.New(t)
			now := time.Date(2026, 6, 17, 12, 0, 0, 0, time.Local)
			fixture.Now = func() time.Time { return now }
			input := action.Input{Email: "rollback@example.test", Purpose: "registration"}
			col := st.Collection(store.ColGeneralEmail)
			docID := store.NewHexID()
			if err := col.Insert(t.Context(), map[string]any{
				"_id":                     docID,
				"emailLowerCase":          input.Email,
				"email":                   input.Email,
				"exclusive":               input.Purpose,
				"used":                    false,
				"verificationCode":        "001111",
				"verificationCreatedDate": now.Add(-time.Minute).UnixMilli(),
				"totalCreateTimesToday":   1,
				"legacyMarker":            "preserved",
			}); err != nil {
				t.Fatal(err)
			}
			filter := datastore.Eq("_id", docID)
			var previous map[string]any
			if found, err := col.FindOne(t.Context(), filter, &previous); err != nil || !found {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			delivered := 0
			fixture.Mail.Mailer = deliveryFunc(func(_ context.Context, to, _, html string) error {
				delivered++
				var reserved struct {
					Code string `json:"verificationCode"`
				}
				match := datastore.And(
					datastore.Eq("_id", docID),
					datastore.Eq("verificationCreatedDate", now.UnixMilli()),
					datastore.Eq("exclusive", input.Purpose),
					datastore.Eq("totalCreateTimesToday", 2),
					datastore.Eq("used", false),
				)
				if found, err := col.FindOne(t.Context(), match, &reserved); err != nil || !found {
					t.Fatal("current reservation was not committed before delivery", err)
				}
				if to != input.Email || len(reserved.Code) != 6 || !strings.Contains(html, ">"+reserved.Code+"<") {
					t.Fatal("delivered message does not match the committed reservation")
				}
				if newer {
					matched, err := col.UpdateOne(t.Context(), filter, datastore.NewUpdate().Set("verificationCode", "002222").Set("verificationCreatedDate", now.Add(time.Millisecond).UnixMilli()))
					if err != nil || matched != 1 {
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
			var current map[string]any
			if found, err := col.FindOne(t.Context(), filter, &current); err != nil || !found {
				t.Fatal(err)
			}
			if newer {
				if current["verificationCode"] != "002222" {
					t.Fatal("overwrote a newer reservation")
				}
			} else if !reflect.DeepEqual(previous, current) {
				t.Fatalf("did not restore original document after caller cancellation: got %+v want %+v", current, previous)
			}
		})
	}
}

func TestBoundEmailHasSeparateFiveSendBudget(t *testing.T) {
	s, _ := verificationtest.New(t)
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
