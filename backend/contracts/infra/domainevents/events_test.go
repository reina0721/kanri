package domainevents

import (
	"context"
	"testing"
)

type recordingDispatcher struct {
	events []Event
}

func (r *recordingDispatcher) Publish(_ context.Context, evt Event) error {
	r.events = append(r.events, evt)
	return nil
}

func TestPublishNilSafeAndClone(t *testing.T) {
	if err := Publish(context.Background(), nil, Event{Type: "space.updated"}); err != nil {
		t.Fatalf("nil dispatcher returned error: %v", err)
	}
	rec := &recordingDispatcher{}
	if err := Publish(context.Background(), rec, Event{}); err != nil {
		t.Fatalf("empty type returned error: %v", err)
	}
	if len(rec.events) != 0 {
		t.Fatalf("expected 0 events for empty type, got %d", len(rec.events))
	}

	orig := Event{
		ID:      "evt_1",
		Type:    "file.uploaded",
		SpaceID: "spc_1",
		NodeID:  "nod_1",
		Payload: map[string]any{"sizeBytes": int64(42)},
	}
	cloned := orig.Clone()
	cloned.Payload["sizeBytes"] = int64(99)
	if orig.Payload["sizeBytes"] != int64(42) {
		t.Fatalf("Clone did not isolate payload map")
	}

	if err := Publish(context.Background(), rec, orig); err != nil {
		t.Fatalf("Publish failed: %v", err)
	}
	if len(rec.events) != 1 || rec.events[0].ID != "evt_1" {
		t.Fatalf("unexpected recorded events: %+v", rec.events)
	}
}
