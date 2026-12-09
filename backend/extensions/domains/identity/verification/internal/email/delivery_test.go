package email_test

import (
	"context"
	"encoding/base32"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/action"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/testdata/verificationtest"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

func TestUnknownMailPurposeRejectsBeforeReservationOrDelivery(t *testing.T) {
	s, db := verificationtest.New(t)
	in := action.Input{
		Email: "unknown-template@example.test", Purpose: "not-a-valid-purpose",
	}
	s.Account.UUID, s.Account.Token, s.Account.Email, s.Account.Method = "unknown-owner", "session", "bound@example.test", "email"
	in.UUID, in.Token = s.Account.UUID, s.Account.Token
	for _, bound := range []bool{false, true} {
		ctx := transport.BeginRequest(t.Context(), operation.Info{})
		reply := s.Mail.SendCode(ctx, in, bound)
		if result := transport.FailureKind(reply.Disposition); result != transport.BusinessFailure {
			t.Fatalf("unknown purpose disposition %d", result)
		}
		collection := store.ColGeneralEmail
		if bound {
			collection = store.ColFactorEmail
		}
		if reply.Applied() || reply.Code != action.InvalidSend || reply.Cooling || reply.MaxSends || reply.MaxAttempts || s.Capture.Count != 0 {
			t.Fatalf("bound=%t unexpected reply or delivery: %+v, sends=%d", bound, reply, s.Capture.Count)
		}
		n, err := db.Collection(collection).Count(t.Context(), datastore.All())
		if err != nil || n != 0 {
			t.Fatalf("invalid purpose left a reservation: count=%d, err=%v", n, err)
		}
	}
}

func TestFactorEmailClaimsAndDelivery(t *testing.T) {
	s, db := verificationtest.New(t)
	ctx := t.Context()
	now := time.Now()
	s.Now = func() time.Time { return now }
	in := action.Input{Email: "First@Example.test", Purpose: "registration"}
	sink := s.Capture
	var wg sync.WaitGroup
	results := make(chan action.Delivery, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); results <- s.Mail.SendCode(ctx, in, false) }()
	}
	wg.Wait()
	close(results)
	success, cooling := 0, 0
	for r := range results {
		if r.Applied() {
			success++
		}
		if r.Cooling {
			cooling++
		}
	}
	if sink.Count != 1 || sink.To != in.Email || success != 1 || cooling != 1 {
		t.Fatalf("parallel reservations: sends=%d success=%d cooling=%d", sink.Count, success, cooling)
	}
	if s.VerifyEmail(ctx, in.Email, sink.Code, "login") == nil {
		t.Fatal("code verified for a different operation")
	}
	if err := s.VerifyEmail(ctx, strings.ToLower(in.Email), sink.Code, in.Purpose); err != nil {
		t.Fatal(err)
	}
	if s.VerifyEmail(ctx, in.Email, sink.Code, in.Purpose) == nil {
		t.Fatal("consumed code verified twice")
	}
	now = now.Add(time.Millisecond)
	if r := s.Mail.SendCode(ctx, in, false); !r.Applied() {
		t.Fatalf("send after completed verification: %+v", r)
	}
	old := sink.Code
	now = now.Add(time.Minute)
	sink.Fail = true
	if r := s.Mail.SendCode(ctx, in, false); r.Applied() {
		t.Fatal("transport failure accepted")
	}
	if err := s.VerifyEmail(ctx, in.Email, old, in.Purpose); err != nil {
		t.Fatal("failed delivery invalidated previous challenge", err)
	}

	now = time.Now()
	s.Account.UUID, s.Account.Email, s.Account.Method = "old", "old@example.test", "email"
	y, m, d := now.Date()
	now = time.Date(y, m, d, 0, 1, 0, 0, now.Location())
	if err := db.Collection(store.ColGeneralEmail).Insert(ctx, map[string]any{
		"email":                   "old@example.test",
		"emailLowerCase":          "old@example.test",
		"exclusive":               "login",
		"used":                    false,
		"verificationCode":        "001234",
		"verificationCreatedDate": now.Add(-2 * time.Minute).UnixMilli(),
		"totalVerifierTimesToday": 99,
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if s.VerifyEmail(ctx, "old@example.test", "xxxxxx", "login") == nil {
			t.Fatal("wrong code accepted")
		}
	}
	if s.VerifyEmail(ctx, "old@example.test", "001234", "login") == nil {
		t.Fatal("daily limit ignored")
	}
	var quota struct {
		Attempts int `json:"totalVerifierTimesToday"`
	}
	if found, err := db.Collection(store.ColGeneralEmail).FindOne(ctx, datastore.Eq("emailLowerCase", "old@example.test"), &quota); err != nil || !found || quota.Attempts != 5 {
		t.Fatalf("attempt rollover: found=%v err=%v count=%d", found, err, quota.Attempts)
	}
}

func TestFactorLimits(t *testing.T) {
	s, db := verificationtest.New(t)
	ctx := t.Context()
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.Local)
	s.Now = func() time.Time { return now }
	in := action.Input{Email: "limits@example.test", Purpose: "login"}
	mail := s.Capture
	for i := 0; i < 3; i++ {
		if r := s.Mail.SendCode(ctx, in, false); !r.Applied() {
			t.Fatalf("send %d: %+v", i, r)
		}
		now = now.Add(time.Minute)
	}
	if r := s.Mail.SendCode(ctx, in, false); !r.MaxSends || r.Cooling || r.MaxAttempts {
		t.Fatalf("wrong quota flags: %+v", r)
	}
	now = now.Add(30 * time.Minute)
	if err := s.VerifyEmail(ctx, in.Email, mail.Code, in.Purpose); err == nil {
		t.Fatal("expired code accepted")
	}
	now = now.AddDate(0, 0, 1)
	if r := s.Mail.SendCode(ctx, in, false); !r.Applied() {
		t.Fatal("send quota did not reset overnight")
	}
	key := []byte("12345678901234567890")
	if err := db.Collection(store.ColTOTP).Insert(ctx, map[string]any{
		"UUID":            "locked",
		"enabled":         true,
		"otpAuth":         "otpauth://example",
		"secret":          base32.StdEncoding.EncodeToString(key),
		"attempts":        0,
		"lastAttemptTime": now.UnixMilli(),
	}); err != nil {
		t.Fatal(err)
	}
	s.Account.UUID, s.Account.Token, s.Account.Method = "locked", "live", "totp"
	for i := 0; i < 5; i++ {
		if s.VerifyLoginTOTP(ctx, "locked", "live", "INVALID") == nil {
			t.Fatal("invalid proof accepted")
		}
	}
	code, err := totp.GenerateCode(base32.StdEncoding.EncodeToString(key), now)
	if err != nil {
		t.Fatal(err)
	}
	if s.VerifyLoginTOTP(ctx, "locked", "live", code) == nil {
		t.Fatal("locked TOTP accepted")
	}
	now = now.Add(s.Limits.TOTPLock)
	code, err = totp.GenerateCode(base32.StdEncoding.EncodeToString(key), now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.VerifyLoginTOTP(ctx, "locked", "live", code); err != nil {
		t.Fatal("TOTP cooldown did not expire", err)
	}
	if err := db.Collection(store.ColTOTP).Insert(ctx, map[string]any{
		"UUID":            "locked",
		"enabled":         true,
		"otpAuth":         "otpauth://second",
		"secret":          "JBSWY3DPEHPK3PXP",
		"attempts":        5,
		"lastAttemptTime": now.UnixMilli(),
	}); err != nil {
		t.Fatal(err)
	}
	if s.VerifyLoginTOTP(ctx, "locked", "live", code) == nil {
		t.Fatal("ambiguous enabled TOTP devices accepted")
	}
}

func TestProofStoreDistinguishesMissingRowsFromDecodeFailure(t *testing.T) {
	f, db := verificationtest.New(t)
	ctx := t.Context()
	now := time.Now()
	f.Now = func() time.Time { return now }
	const address = "decode@example.test"
	f.Account.UUID, f.Account.Email, f.Account.Method = "existing", address, "email"
	missing := f.VerifyEmail(ctx, address, "123456", "login")
	if !errors.Is(missing, datastore.ErrNotFound) || transport.Failure(missing) != transport.BusinessFailure {
		t.Fatal("missing challenge did not retain its expected refusal")
	}
	if err := db.Collection(store.ColGeneralEmail).Insert(ctx, map[string]any{
		"emailLowerCase":          address,
		"exclusive":               "login",
		"used":                    false,
		"verificationCreatedDate": now.UnixMilli(),
		"verificationCode":        map[string]any{"synthetic-private": 1},
	}); err != nil {
		t.Fatal(err)
	}
	invalid := f.VerifyEmail(ctx, address, "123456", "login")
	var decode *json.UnmarshalTypeError
	if invalid == nil || invalid.Error() != missing.Error() || !errors.As(invalid, &decode) || transport.Failure(invalid) != transport.DependencyFailure {
		t.Fatalf("malformed storage lost its technical cause or changed the public error: err=%v failure=%d", invalid, transport.Failure(invalid))
	}
}

type privateMailFailure struct{}

func (privateMailFailure) Error() string { panic("private delivery detail formatted") }

func TestDeliveryFailureReportsDispositionAfterCompensation(t *testing.T) {
	f, db := verificationtest.New(t)
	for _, tc := range []struct {
		name string
		err  error
		want transport.Result
	}{
		{"error", privateMailFailure{}, transport.DependencyFailure},
		{"timeout", context.DeadlineExceeded, transport.TimedOut},
		{"canceled", context.Canceled, transport.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := transport.BeginRequest(t.Context(), operation.Info{})
			sends := 0
			f.Mail.Mailer = deliveryFunc(func(context.Context, string, string, string) error { sends++; return tc.err })
			reply := f.Mail.SendCode(ctx, action.Input{Email: "failure@example.test", Purpose: "login"}, false)
			result := transport.FailureKind(reply.Disposition)
			if sends != 1 || reply.Applied() || reply.Code != action.DeliveryFailed || result != tc.want {
				t.Fatalf("delivery or outcome changed: sends=%d decision=%d outcome=%d", sends, reply.Code, result)
			}
			n, err := db.Collection(store.ColGeneralEmail).Count(t.Context(), datastore.All())
			if err != nil || n != 0 {
				t.Fatalf("reservation remained after failed delivery: %d %v", n, err)
			}
		})
	}
}

type observedMailAdmission struct {
	origin, allow bool
	subjects      []admission.Subject
	releases      int
}

func (p *observedMailAdmission) AllowOrigin(context.Context, admission.Class) bool { return p.origin }
func (p *observedMailAdmission) Begin(_ context.Context, class admission.Class, s admission.Subject) (func(), bool) {
	if class != admission.Mail {
		panic("unexpected mail class")
	}
	p.subjects = append(p.subjects, s)
	return func() { p.releases++ }, p.allow
}
func TestDeniedMailBudgetPreservesReservationAndSessionOrder(t *testing.T) {
	f, db := verificationtest.New(t)
	p := &observedMailAdmission{origin: true}
	f.Mail.Admission = p
	in := action.Input{Email: "known@example.test", Purpose: "general"}
	f.Account.UUID, f.Account.Token, f.Account.Email, f.Account.Method = "verified", "live", in.Email, "email"
	for _, c := range []struct {
		bound        bool
		actor, token string
		subjects     int
		verified     bool
	}{
		{false, "claimed", "", 1, false},
		{true, "claimed", "forged", 1, false},
		{true, "verified", "live", 2, true},
		{false, "verified", "live", 3, true},
	} {
		in.UUID, in.Token = c.actor, c.token
		r := f.Mail.SendCode(t.Context(), in, c.bound)
		if r.Applied() || r.Cooling || r.MaxSends || r.MaxAttempts || len(p.subjects) != c.subjects || p.releases != 0 {
			t.Fatal("limiter invented a quota result or accepted an unknown session")
		}
		want := admission.Subject{}
		if c.verified {
			want = admission.VerifiedUUID("verified")
		}
		if p.subjects[len(p.subjects)-1] != want {
			t.Fatal("unverified budget identity")
		}
	}
	p.origin = false
	f.Mail.SendCode(t.Context(), in, true)
	if len(p.subjects) != 3 || f.Capture.Count != 0 {
		t.Fatal("origin rejection touched budget or delivery")
	}
	for _, coll := range []string{store.ColGeneralEmail, store.ColFactorEmail} {
		n, err := db.Collection(coll).Count(t.Context(), datastore.All())
		if err != nil || n != 0 {
			t.Fatal("denied mail reserved a challenge")
		}
	}
	p.origin, p.allow = true, true
	if !f.Mail.SendCode(t.Context(), in, true).Applied() || p.releases != 1 || f.Capture.Count != 1 {
		t.Fatal("admitted call did not release after sending")
	}
}

func TestMailClockRolloverUsesInstanceTimezone(t *testing.T) {
	f, db := verificationtest.New(t)
	now := time.Date(2026, 2, 1, 23, 58, 0, 0, time.FixedZone("fixture", 5*60*60+30*60))
	f.Now = func() time.Time { return now }
	f.Limits.Email.Creates = 1
	f.Mail.Random = entropy.GenerateFunc(func(alphabet string, n int) (string, error) {
		if alphabet != "0123456789" || n != 6 {
			t.Fatal("changed email OTP format")
		}
		return "000123", nil
	})
	in := action.Input{Email: "zone@example.test", Purpose: "registration"}
	send := func() action.Delivery { return f.Mail.SendCode(t.Context(), in, false) }
	if !send().Applied() || f.Capture.Code != "000123" {
		t.Fatal("initial fixed-width code rejected")
	}
	now = now.Add(-time.Minute)
	if !send().MaxSends || f.Capture.Count != 1 {
		t.Fatal("backward clock bypassed daily limit")
	}
	now = now.Add(3 * time.Minute)
	if !send().Applied() || f.Capture.Count != 2 {
		t.Fatal("local midnight did not reset daily limit")
	}
	n, err := db.Collection(store.ColGeneralEmail).Count(t.Context(), datastore.And(
		datastore.Eq("email", in.Email),
		datastore.Eq("verificationCreatedDate", now.UnixMilli()),
		datastore.Eq("verificationCode", "000123"),
		datastore.Eq("totalCreateTimesToday", 1),
	))
	if err != nil || n != 1 {
		t.Fatal("wrong reserved local-day generation")
	}
}

func TestEmailProofsRequireTheirOriginalFactorEnrollment(t *testing.T) {
	const address = "same@example.test"
	for _, tc := range []struct {
		purpose   string
		bound     bool
		revision  int64
		accountID string
		valid     bool
	}{
		{"step-up", true, 3, "employee", false},
		{"update-email", true, 3, "employee", false},
		{"update-password", true, 3, "employee", false},
		{"step-up", true, 4, "employee", true},
		{"login", false, 4, "employee", true},
		{"login", false, 3, "employee", false},
		{"login", false, 4, "other-account", false},
		{"login", false, 0, "", false},
		{"forgot-password", false, 0, "", true},
		{"registration", false, 0, "", true},
		{"update-email", false, 0, "", true},
	} {
		t.Run(tc.purpose, func(t *testing.T) {
			f, db := verificationtest.New(t)
			f.Account.UUID, f.Account.Token, f.Account.Email, f.Account.Method, f.Account.Revision = "employee", "session", address, "email", 4
			col := store.ColGeneralEmail
			doc := map[string]any{"_id": store.NewHexID(), "exclusive": tc.purpose, "used": false, "verificationCode": "001234", "verificationCreatedDate": f.Now().UnixMilli()}
			if tc.accountID != "" {
				doc["factorAccountId"] = tc.accountID
				doc["factorRevision"] = tc.revision
			}
			if tc.bound {
				col = store.ColFactorEmail
				doc["uuid"] = "employee"
			} else {
				doc["emailLowerCase"] = address
			}
			if err := db.Collection(col).Insert(t.Context(), doc); err != nil {
				t.Fatal(err)
			}
			var err error
			if tc.bound {
				err = f.VerifyAccount(t.Context(), "employee", "session", "001234", tc.purpose)
			} else {
				err = f.VerifyEmail(t.Context(), address, "001234", tc.purpose)
			}
			if (err == nil) != tc.valid {
				t.Fatalf("revision %d, valid %t: %v", tc.revision, tc.valid, err)
			}
		})
	}
}
