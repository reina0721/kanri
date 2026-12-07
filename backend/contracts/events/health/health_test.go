package health_test

import (
	"context"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/events/health"
	"github.com/reina0721/kanri/backend/kernel/bus"
)

func TestHealthNotificationDoesNotInheritPublisherCancellation(t *testing.T) {
	topic, err := bus.NewTopic[health.HealthChanged](health.Name, health.Major, nil)
	if err != nil {
		t.Fatal(err)
	}
	gate := make(chan struct{})
	result := make(chan error, 1)
	want := health.HealthChanged{Owner: "input", Status: "degraded", ReasonCode: "unavailable"}
	if err := topic.Subscribe(bus.Options{Owner: "observer", ID: "health", Capacity: 1, Workers: 1}, func(ctx context.Context, v health.HealthChanged) error {
		<-gate
		if v != want {
			t.Errorf("payload %v", v)
		}
		result <- ctx.Err()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := topic.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	req, cancel := context.WithCancel(t.Context())
	defer cancel()
	if _, err := topic.Publish(req, want); err != nil {
		t.Fatal(err)
	}
	cancel()
	close(gate)
	if err := <-result; err != nil {
		t.Fatalf("subscriber lost its lifetime: %v", err)
	}
	if err := topic.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
}
