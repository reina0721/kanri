package challenge

import (
	"errors"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/testdata/memds"
)

func TestProofResponseNeverReadsUsedExpiredOrUnrelatedFields(t *testing.T) {
	const private = "not-a-proof-field-private-sentinel"
	ctx := t.Context()
	st := memds.NewStore("exposure")
	router := memds.NewRouter(st)
	s := Challenges{Handle: router.For(store.OwnerID)}
	now := time.Now().UTC().Truncate(time.Millisecond)
	for _, bound := range []bool{false, true} {
		col, key := s.challenges(st, bound)
		for _, k := range []string{"used", "expired", "active"} {
			stamp := now.Add(-time.Minute)
			if k == "expired" {
				stamp = now.Add(-2 * time.Minute)
			}
			code := "000123"
			if k != "active" {
				code = private
			}
			if err := col.Insert(ctx, map[string]any{
				key:                       k,
				"exclusive":               "fixture",
				"email":                   private,
				"used":                    k == "used",
				"verificationCode":        code,
				"createdBy":               private,
				"verificationCreatedDate": stamp.UnixMilli(),
				"deliveryGeneration":      store.NewHexID(),
				"oldExtraField":           private,
				"totalCreateTimesToday":   1,
				"totalVerifierTimesToday": 0,
			}); err != nil {
				t.Fatal(err)
			}
			proof, err := s.ClaimEmail(ctx, bound, k, "fixture", now, 5, time.Minute)
			if k == "active" {
				if err != nil || proof.Code != code || proof.Created != stamp.UnixMilli() || proof.Attempts != 1 || proof.Sends != 1 {
					t.Fatal("active exact-TTL boundary or proof DTO changed", err)
				}
			} else if !errors.Is(err, datastore.ErrNotFound) {
				t.Fatal("received inactive challenge", err)
			}
		}
	}
}
