package devices

import (
	"errors"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/testdata/memds"
)

func TestClaimRequiresUniquePendingDeviceAndOnlyChargesChosenTicket(t *testing.T) {
	ctx := t.Context()
	st := memds.NewStore("totp")
	router := memds.NewRouter(st)
	s := Devices{Router: router, Handle: router.For(store.OwnerID)}
	now := time.UnixMilli(1000000000000)
	for _, id := range []string{"uri-one", "uri-one", "uri-two"} {
		if err := s.SavePendingTOTP(ctx, "owner", "fixture-secret", id, now.UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.ClaimTOTP(ctx, "owner", "uri-one", now, 5, time.Hour); !errors.Is(err, datastore.ErrNotFound) {
		t.Fatal("ambiguous proof matched", err)
	}
	if _, err := s.ClaimTOTP(ctx, "owner", "uri-two", now, 5, time.Hour); err != nil {
		t.Fatal(err)
	}
	untouched, err := st.Collection(store.ColTOTP).Count(ctx, datastore.And(datastore.Eq("otpAuth", "uri-one"), datastore.Eq("attempts", 0)))
	if err != nil || untouched != 2 {
		t.Fatal("ambiguous records were charged", untouched, err)
	}
	charged, err := st.Collection(store.ColTOTP).Count(ctx, datastore.And(datastore.Eq("otpAuth", "uri-two"), datastore.Eq("attempts", 1)))
	if err != nil || charged != 1 {
		t.Fatal("unique device charge missing", charged, err)
	}
}
