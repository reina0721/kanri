package issue

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/internal/store"
	"github.com/reina0721/kanri/backend/tests/compat/testdata/mongoadapters"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestIssueRejectsMalformedIdentityBeforeQuota(t *testing.T) {
	s := Accounts{}
	for _, uid := range []int64{0, -1, 1 << 53} {
		r := s.CreateInvitation(t.Context(), uid)
		if r.State != InvalidIssuer {
			t.Fatal(r)
		}
	}
}

type invitationWall struct{ at time.Time }

func (w invitationWall) Now() time.Time { return w.at }

type invitationIssuer struct {
	created int64
	locks   int
}

func (s *invitationIssuer) LockIssuer(context.Context, int64, string) (string, int64, func() error, error) {
	s.locks++
	return "owner", s.created, func() error { return nil }, nil
}

func TestInvitationGenerationUsesNeutralFormatAndWeeklyBoundary(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 0)
	native := mongoadapters.ForDatabase(db)
	w := invitationWall{time.Unix(1780000000, 0)}
	issuer := &invitationIssuer{created: w.at.Add(-7 * 24 * time.Hour).UnixMilli()}
	s := Accounts{Store: &store.Store{Database: native.Connection(), Tx: native, Issuer: issuer}, Clock: w}
	fail := true
	draws := 0
	s.Random = entropy.GenerateFunc(func(alphabet string, n int) (string, error) {
		if alphabet != "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ" || n != 4 {
			t.Fatal("changed invitation format")
		}
		draws++
		if fail && draws == 2 {
			return "", errors.New("unavailable")
		}
		return []string{"A00A", "B00B", "C00C"}[(draws-1)%3], nil
	})
	if s.CreateInvitation(ctx, 3).State != RandomUnavailable || issuer.locks != 0 {
		t.Fatal("entropy failure touched issuer")
	}
	fail = false
	draws = 0
	if s.CreateInvitation(ctx, 3).State != Issued || issuer.locks != 1 {
		t.Fatal("exact-week invitation rejected")
	}
	row := db.Collection("user-invitation-codes")
	n, err := row.CountDocuments(ctx, bson.M{"generationDateTime": w.at.UnixMilli(), "createDateTime": w.at.UnixMilli(), "invitationCode": "A00A-B00B-C00C"})
	if n != 1 || err != nil {
		t.Fatal("unexpected stored invitation")
	}
	s.Clock = invitationWall{w.at.Add(-time.Millisecond)}
	r := s.CreateInvitation(ctx, 3)
	if r.State != NewAccountCooling {
		t.Fatal("rewind skipped cooldown")
	}
}
