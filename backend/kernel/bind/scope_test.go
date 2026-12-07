package bind_test

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/reina0721/kanri/backend/kernel/bind"
)

type message string

func (m *message) String() string { return string(*m) }

func TestScopesAreTypedSealedAndIsolated(t *testing.T) {
	key := bind.NewKey[fmt.Stringer]("demo.value", 1)
	other := bind.NewKey[fmt.Stringer]("demo.other", 1)
	for _, text := range []message{"first", "second"} {
		s := bind.NewScope()
		w, _, err := s.For("source", []bind.Slot{key.Slot()}, nil)
		if err != nil {
			t.Fatal(err)
		}
		copyW := w
		var nothing *message
		if err := bind.Provide[fmt.Stringer](w, key, nothing); err == nil {
			t.Fatal("typed nil accepted")
		}
		if err := bind.Provide[fmt.Stringer](w, other, &text); err == nil {
			t.Fatal("undeclared key accepted")
		}
		if err := bind.Provide[fmt.Stringer](w, key, &text); err != nil {
			t.Fatal(err)
		}
		if err := bind.Provide[fmt.Stringer](w, key, &text); err == nil {
			t.Fatal("duplicate value accepted")
		}
		if err := s.Finish("source"); err != nil {
			t.Fatal(err)
		}
		if err := bind.Provide[fmt.Stringer](copyW, key, &text); err == nil {
			t.Fatal("copy outlived its owner")
		}
		_, r, err := s.For("sink", nil, []bind.Slot{key.Slot()})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := bind.Require(r, other); err == nil {
			t.Fatal("undeclared read")
		}
		got, err := bind.Require(r, key)
		if err != nil || got != &text {
			t.Fatalf("%v %v", got, err)
		}
		if err = s.Seal(); err != nil {
			t.Fatal(err)
		}
		if _, err = bind.Require(r, key); err == nil {
			t.Fatal("read after seal")
		}
	}
}

func TestInvalidBindingsHaveOwners(t *testing.T) {
	k := bind.NewKey[int]("p.count", 2)
	s := bind.NewScope()
	_, r, err := s.For("owner", []bind.Slot{k.Slot()}, []bind.Slot{k.Slot()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = bind.Require(r, k); err == nil || !strings.Contains(err.Error(), "owner") {
		t.Fatalf("early read %v", err)
	}
	different := bind.NewKey[string]("p.count", 2)
	for _, tt := range []struct {
		name  string
		slots []bind.Slot
	}{{"duplicate", []bind.Slot{k.Slot()}}, {"mismatch", []bind.Slot{different.Slot()}}, {"invalid", []bind.Slot{{}}}} {
		if _, _, err = s.For(tt.name, tt.slots, nil); err == nil {
			t.Error(tt.name)
		}
	}
	if err = s.Seal(); err == nil || !strings.Contains(err.Error(), "unprovided") || !strings.Contains(err.Error(), "unused requirement") {
		t.Fatalf("incomplete seal: %v", err)
	}
	if _, err = bind.Require(r, k); err == nil {
		t.Fatal("failed seal left scope open")
	}
	if _, err = bind.Require(bind.Reader{}, k); err == nil {
		t.Fatal("zero reader")
	}
	if err = bind.Provide(bind.Writer{}, k, 1); err == nil {
		t.Fatal("zero writer")
	}
}

func TestConcurrentProvisionHasOneWinner(t *testing.T) {
	s := bind.NewScope()
	k := bind.NewKey[int]("one", 1)
	w, _, _ := s.For("source", []bind.Slot{k.Slot()}, nil)
	var group sync.WaitGroup
	out := make(chan error, 8)
	for i := range 8 {
		group.Go(func() { out <- bind.Provide(w, k, i) })
	}
	group.Wait()
	close(out)
	n := 0
	for e := range out {
		if e == nil {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d winners", n)
	}
	if err := s.Seal(); err != nil {
		t.Fatal(err)
	}
}
