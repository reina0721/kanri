package lifecycle_test

import (
	"context"
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/events/lifecycle"
	"github.com/reina0721/kanri/backend/kernel/bus"
)

func TestObserverReceivesStateTransitionsInOrder(t *testing.T) {
	topic, err := bus.NewTopic[lifecycle.StateChanged](lifecycle.Name, lifecycle.Major, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []lifecycle.StateChanged
	err = topic.Subscribe(bus.Options{Owner: "audit", ID: "state", Capacity: 2, Workers: 1, Ordered: true}, func(_ context.Context, v lifecycle.StateChanged) error { got = append(got, v); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := topic.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := []lifecycle.StateChanged{{Owner: "task", From: "Starting", To: "Ready"}, {Owner: "task", From: "Ready", To: "Draining"}}
	for _, v := range want {
		if _, err := topic.Publish(t.Context(), v); err != nil {
			t.Fatal(err)
		}
	}
	if err := topic.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("observed transitions %v", got)
	}
}
