package tracing_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/openzipkin/zipkin-go/model"
	"github.com/reina0721/kanri/backend/extensions/system/observability"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type capture struct{ unit host.Unit }

func (c *capture) Add(u host.Unit) error { c.unit = u; return nil }

func TestHostDrainsTheLastConsumerSpanBeforeReleasingTheCollector(t *testing.T) {
	var received atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var spans []model.SpanModel
		if json.NewDecoder(r.Body).Decode(&spans) != nil || len(spans) != 1 || spans[0].Name != "mail.delivery" {
			t.Error("collector did not receive the final consumer span")
		}
		received.Add(int64(len(spans)))
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()
	var binding capture
	bound, err := observability.Register(observability.Inputs{Units: &binding, Settings: observability.Settings{Endpoint: server.URL + "/api/v2/spans", SampleRatio: 1}})
	observer := bound.Observer
	if err != nil {
		t.Fatal(err)
	}
	consumer := host.Unit{ID: "test.consumer", Quiesce: func(ctx context.Context) error {
		_, end := observer.Start(ctx, "mail.delivery")
		end(nil)
		return nil
	}}
	app, err := host.New(host.Plan{
		Units: []host.Unit{binding.unit, consumer},
		Edges: []host.Edge{{From: binding.unit.ID, To: consumer.ID, Reason: "telemetry.observe"}},
	}, host.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := app.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(app.ActiveTasks()) != 0 || received.Load() != 1 {
		t.Fatal("stopped host retained an exporter task or lost the final consumer span")
	}
}
