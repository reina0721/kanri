package bus

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
)

func TestBusRoutesFiltersAndIsolatesFaults(t *testing.T) {
	ls := NewListeners()
	var seenAll []string
	var seenFiles []string

	if err := ls.AddListener(domainevents.Listener{
		ID: "panicking",
		Handle: func(_ context.Context, _ domainevents.Event) error {
			panic("boom")
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := ls.AddListener(domainevents.Listener{
		ID: "failing",
		Handle: func(_ context.Context, _ domainevents.Event) error {
			return errors.New("temporary failure")
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := ls.AddListener(domainevents.Listener{
		ID:         "files-only",
		EventTypes: []string{"file.uploaded"},
		Handle: func(_ context.Context, evt domainevents.Event) error {
			seenFiles = append(seenFiles, evt.Type+":"+evt.NodeID)
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := ls.AddListener(domainevents.Listener{
		ID: "wildcard",
		Handle: func(_ context.Context, evt domainevents.Event) error {
			seenAll = append(seenAll, evt.Type+":"+evt.ID)
			if evt.OccurredAt == 0 {
				t.Error("expected OccurredAt populated")
			}
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := ls.AddListener(domainevents.Listener{
		ID:     "wildcard",
		Handle: func(_ context.Context, _ domainevents.Event) error { return nil },
	}); err == nil {
		t.Fatal("expected duplicate listener id error")
	}

	b := New(Options{Listeners: ls})
	if err := b.Publish(context.Background(), domainevents.Event{Type: "file.uploaded", NodeID: "n1"}); err != nil {
		t.Fatalf("Publish failed: %v", err)
	}
	if err := b.Publish(context.Background(), domainevents.Event{Type: "acl.changed", SpaceID: "s1"}); err != nil {
		t.Fatalf("Publish failed: %v", err)
	}

	if len(seenFiles) != 1 || seenFiles[0] != "file.uploaded:n1" {
		t.Fatalf("unexpected files-only events: %v", seenFiles)
	}
	if len(seenAll) != 2 {
		t.Fatalf("expected 2 wildcard events despite panic/error siblings, got %v", seenAll)
	}
}
