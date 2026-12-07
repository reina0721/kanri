package pubsub_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/extensions/integrations/pubsub"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type unitRecorder struct {
	units []host.Unit
}

func (r *unitRecorder) Add(u host.Unit) error {
	r.units = append(r.units, u)
	return nil
}

func TestBindMemoryLifecycleFanoutAndQuiesce(t *testing.T) {
	cfg, err := pubsub.Load(t.Context(), configport.Values{
		"PUBSUB_CHANNEL_PREFIX": "doki",
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var rec unitRecorder
	broker, err := pubsub.Bind(pubsub.Inputs{
		Units:    &rec,
		Settings: cfg,
	})
	if err != nil {
		t.Fatalf("Bind: %v", err)
	}
	if len(rec.units) != 1 || rec.units[0].ID != "integrations.pubsub.broker" {
		t.Fatalf("unexpected units: %+v", rec.units)
	}

	app, err := host.New(host.Plan{Units: rec.units}, host.Options{ShutdownTimeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("host.New: %v", err)
	}
	if err := app.Start(t.Context()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}

	gotCh := make(chan string, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	unsubA, err := broker.Subscribe(t.Context(), "room:1", func(_ context.Context, payload []byte) {
		gotCh <- "a:" + string(payload)
		wg.Done()
	})
	if err != nil {
		t.Fatalf("Subscribe A: %v", err)
	}
	unsubB, err := broker.Subscribe(t.Context(), "room:1", func(_ context.Context, payload []byte) {
		gotCh <- "b:" + string(payload)
		wg.Done()
	})
	if err != nil {
		t.Fatalf("Subscribe B: %v", err)
	}

	if err := broker.Publish(t.Context(), "room:1", []byte("hello")); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	wg.Wait()
	unsubA()
	unsubB()

	if err := app.Stop(context.Background()); err != nil {
		t.Fatalf("app.Stop: %v", err)
	}
	if err := broker.Publish(t.Context(), "room:1", []byte("after-stop")); err == nil {
		t.Fatalf("expected error publishing after host Stop")
	}
}

func TestLoadRejectsInvalidConfiguration(t *testing.T) {
	cases := []struct {
		name   string
		values configport.Values
		field  string
	}{
		{
			name:   "unsupported driver",
			values: configport.Values{"PUBSUB_DRIVER": "unknown"},
			field:  "PUBSUB_DRIVER",
		},
		{
			name:   "negative db",
			values: configport.Values{"PUBSUB_DB": "-1"},
			field:  "PUBSUB_DB",
		},
		{
			name:   "non-numeric db",
			values: configport.Values{"PUBSUB_DB": "abc"},
			field:  "PUBSUB_DB",
		},
		{
			name:   "addr with whitespace",
			values: configport.Values{"PUBSUB_ADDR": "127.0.0.1:6379 extra"},
			field:  "PUBSUB_ADDR",
		},
		{
			name:   "prefix with newline",
			values: configport.Values{"PUBSUB_CHANNEL_PREFIX": "bad\nprefix"},
			field:  "PUBSUB_CHANNEL_PREFIX",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := pubsub.Load(t.Context(), tc.values)
			var fe *configport.FieldError
			if !errors.As(err, &fe) || fe.Field != tc.field {
				t.Fatalf("Load err = %v, want FieldError(%q)", err, tc.field)
			}
		})
	}
}
