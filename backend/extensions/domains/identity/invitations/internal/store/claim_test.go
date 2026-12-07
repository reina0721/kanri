package store

import (
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/internal/testdata/memds"
)

func TestClaimRefusesDisallowedRowsAndReleaseCompensates(t *testing.T) {
	ctx := t.Context()
	st := memds.NewStore("inv")
	router := memds.NewRouter(st)
	s := &Store{Router: router, Handle: router.For(OwnerID)}

	five := int64(5)
	for _, rec := range []Invitation{
		{Code: "AAAA-0000-0001", Disabled: true},
		{Code: "AAAA-0000-0002", Disabled: false, Assignee: &five},
		{Code: "AAAA-0000-0003", Disabled: false},
	} {
		if err := st.Collection(invitations).Insert(ctx, rec); err != nil {
			t.Fatal(err)
		}
	}

	for _, code := range []string{"AAAA-0000-0001", "AAAA-0000-0002", "AAAA-0000-9999"} {
		ok, err := s.Claim(ctx, code, 3, "actor", 1)
		if err != nil || ok {
			t.Fatalf("expected false claim for %s, got ok=%v err=%v", code, ok, err)
		}
	}

	// Valid available invitation succeeds standalone (split-store Saga) and Release reverts it.
	ok, err := s.Claim(ctx, "AAAA-0000-0003", 3, "actor", 100)
	if err != nil || !ok {
		t.Fatalf("expected claim to succeed, got ok=%v err=%v", ok, err)
	}
	if avail, err := s.Available(ctx, "AAAA-0000-0003"); err != nil || avail {
		t.Fatalf("claimed code should be unavailable: avail=%v err=%v", avail, err)
	}
	if err := s.Release(ctx, "AAAA-0000-0003", "actor"); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	if avail, err := s.Available(ctx, "AAAA-0000-0003"); err != nil || !avail {
		t.Fatalf("released code should be available again: avail=%v err=%v", avail, err)
	}
}
