package accounts_test

import (
	"context"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
)

type stubIDPolicy struct {
	fn func(int64) int64
}

func (s stubIDPolicy) NextEligible(candidate int64) int64 {
	return s.fn(candidate)
}

func TestBindStoreWiresOptionalIDPolicyAndVanityUID(t *testing.T) {
	outNil, err := accounts.BindStore(accounts.StoreInputs{})
	if err != nil {
		t.Fatalf("BindStore(nil IDPolicy): %v", err)
	}
	if outNil.VanityUID == nil {
		t.Fatal("expected VanityUID output to be populated")
	}
	if _, err := outNil.VanityUID.SwapUID(context.Background(), "", 100); !api.IsInvalidUID(err) {
		t.Fatalf("expected invalid UID error for empty accountID, got %v", err)
	}
	if _, err := outNil.VanityUID.SwapUID(context.Background(), "acc-1", 0); !api.IsInvalidUID(err) {
		t.Fatalf("expected invalid UID error for non-positive UID, got %v", err)
	}

	outWired, err := accounts.BindStore(accounts.StoreInputs{
		IDPolicy: stubIDPolicy{fn: func(c int64) int64 {
			if c == 8888 {
				return 8889
			}
			return c
		}},
	})
	if err != nil {
		t.Fatalf("BindStore(with IDPolicy): %v", err)
	}
	if outWired.VanityUID == nil || outWired.Credentials == nil {
		t.Fatalf("unexpected outputs: %+v", outWired)
	}
}
