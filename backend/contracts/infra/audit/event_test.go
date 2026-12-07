package audit

import (
	"context"
	"errors"
	"fmt"
	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	"strings"
	"testing"
	"time"
)

type broken struct{}

func (broken) Record(context.Context, Event) error { panic("private-provider") }

type unknown struct{ panicOnMatch bool }

func (unknown) Error() string { panic("unexpected formatting") }
func (e unknown) Is(target error) bool {
	if e.panicOnMatch {
		panic("broken matcher")
	}
	return target == transaction.ErrCommitUnconfirmed
}

func TestReceiptAndPrivateReferences(t *testing.T) {
	if err := Confirm(t.Context(), nil, Event{}); err != ErrDisabled {
		t.Fatal(err)
	}
	if err := Emit(t.Context(), broken{}, Event{}); err != ErrUnconfirmed {
		t.Fatal(err)
	}
	if err := Emit(t.Context(), nil, Event{}); err != nil {
		t.Fatal(err)
	}
	r := Ref("group", "private-target")
	f := Fact{ID: strings.Repeat("a", 32), CorrelationID: strings.Repeat("b", 32), Action: "group.approve", Actor: UID(0).String(), Object: r.String(), Outcome: string(Unchanged), OccurredAt: time.Now()}
	if !f.Valid() || strings.Contains(r.String(), "private-target") || UUID("0") == UID(0) || r != Ref("group", "private-target") {
		t.Fatal("identity scoping or valid fact")
	}
	for _, change := range []func(*Fact){func(f *Fact) { f.Action = "request?secret" }, func(f *Fact) { f.Outcome = "custom" }, func(f *Fact) { f.Actor = "raw-actor" }, func(f *Fact) { f.Object = "uid:not-a-digest" }, func(f *Fact) { f.ID = strings.Repeat("0", 32) }} {
		invalid := f
		change(&invalid)
		if invalid.Valid() {
			t.Fatal("invalid fact")
		}
	}
	if WriteFailure(unknown{}) != Unconfirmed || WriteFailure(errors.Join(errors.New("wrapped"), unknown{})) != Unconfirmed || WriteFailure(unknown{true}) != Failed || WriteFailure(fmt.Errorf("plain")) != Failed {
		t.Fatal("commit certainty")
	}
}
