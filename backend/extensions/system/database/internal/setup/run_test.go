package setup

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
)

func TestSetupValidationAndOrdering(t *testing.T) {
	ensure := func(context.Context, dbconn.Connection) error { return nil }
	for _, tc := range []struct {
		entries []Entry
		message string
	}{
		{[]Entry{{ID: "account"}}, "Ensure"}, {[]Entry{{Ensure: ensure}}, "ID"},
		{[]Entry{{"account", 1, 0, ensure}, {"account", 2, 0, ensure}}, "duplicate"},
		{[]Entry{{"video", 1, 0, ensure}, {"account", 1, 0, ensure}}, `"account" and "video"`},
	} {
		var collection Collection
		var err error
		for _, item := range tc.entries {
			if err = collection.AddSetup(item); err != nil {
				break
			}
		}
		if err == nil || !strings.Contains(err.Error(), tc.message) {
			t.Fatalf("expected %q, got %v", tc.message, err)
		}
	}
	provided := []Entry{{"video", 2, 0, ensure}, {"account", 1, 0, ensure}}
	var c Collection
	for _, entry := range provided {
		if err := c.AddSetup(entry); err != nil {
			t.Fatal(err)
		}
	}
	provided[0].ID = "changed"
	ordered := c.Freeze()
	if !slices.Equal([]string{ordered[0].ID, ordered[1].ID}, []string{"account", "video"}) {
		t.Fatal("setups not frozen in order")
	}
	if c.AddSetup(Entry{"new", 9, 0, ensure}) == nil {
		t.Fatal("registered after freeze")
	}
	ordered[0].ID = "mutated"
	if c.Freeze()[0].ID != "account" {
		t.Fatal("shared mutable setup list")
	}
}

func TestCompatibleSetupSuborder(t *testing.T) {
	var c Collection
	ensure := func(context.Context, dbconn.Connection) error { return nil }
	for _, e := range []Entry{{"invitations", 20, 2, ensure}, {"verification", 30, 0, ensure}, {"profiles", 20, 1, ensure}, {"accounts", 20, 0, ensure}} {
		if err := c.AddSetup(e); err != nil {
			t.Fatal(err)
		}
	}
	for i, id := range []string{"accounts", "profiles", "invitations", "verification"} {
		if got := c.Freeze()[i].ID; got != id {
			t.Fatalf("setup %d = %s, want %s", i, got, id)
		}
	}
}
