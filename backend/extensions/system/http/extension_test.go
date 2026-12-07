package http

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	stdhttp "net/http"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/kernel/host"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

type capturedUnit struct{ unit host.Unit }

func (s *capturedUnit) Add(u host.Unit) error { s.unit = u; return nil }

func TestHTTPRegistersSupervisedListener(t *testing.T) {
	routes := NewRoutes()
	layers := NewLayers()
	err := routes.AddRoute(transport.Route{ID: "test.route", Method: "GET", Path: "/extension", OperationOwner: "old-owner", OperationName: "stable operation", Handle: stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		op, _ := operation.From(r.Context())
		fmt.Fprint(w, op.Owner, "/", op.Name)
	})})
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	sink := new(capturedUnit)
	if err := Bind(Inputs{Units: sink, Settings: Settings{Address: "127.0.0.1:0", TLSMode: "proxy"}, Routes: routes, Layers: layers, Logger: slog.New(slog.NewJSONHandler(&logs, nil))}); err != nil {
		t.Fatal(err)
	}
	app, err := host.New(host.Plan{Units: []host.Unit{sink.unit}}, host.Options{})
	if err != nil {
		t.Fatal(err)
	}
	start, cancel := context.WithCancel(t.Context())
	if err := app.Start(start); err != nil {
		cancel()
		t.Fatal(err)
	}
	cancel()
	t.Cleanup(func() {
		if err := app.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	var record struct{ Address string }
	if err := json.Unmarshal(logs.Bytes(), &record); err != nil {
		t.Fatal(err)
	}
	client := &stdhttp.Client{Timeout: 2 * time.Second}
	defer client.CloseIdleConnections()
	response, err := client.Get("http://" + record.Address + "/extension")
	if err != nil {
		t.Fatal(err)
	}
	received, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || string(received) != "old-owner/stable operation" || !app.Ready() {
		t.Fatal(response.Status, string(received), err)
	}
	if err := app.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialTimeout("tcp", record.Address, time.Second)
	if err == nil {
		conn.Close()
		t.Fatal("listener still accepts after shutdown")
	}
}
