package http

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	stdhttp "net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/kernel/host"
	"github.com/reina0721/kanri/backend/kernel/operation"
	"github.com/reina0721/kanri/backend/tools/extcatalog/manifestfile"
)

func TestLoadStreamDefaultsAndValidation(t *testing.T) {
	ctx := t.Context()

	cfg, err := LoadStream(ctx, config.Values{})
	if err != nil {
		t.Fatalf("LoadStream default: %v", err)
	}
	if cfg.Address != "" || cfg.TLSMode != "proxy" || cfg.DrainGrace != 15*time.Second || cfg.Certificate != nil {
		t.Fatalf("unexpected default stream settings: %+v", cfg)
	}

	cfg, err = LoadStream(ctx, config.Values{
		"REALTIME_LISTEN_PORT":         "31000",
		"REALTIME_DRAIN_GRACE_SECONDS": "25",
	})
	if err != nil {
		t.Fatalf("LoadStream with port: %v", err)
	}
	if cfg.Address != "127.0.0.1:31000" || cfg.TLSMode != "proxy" || cfg.DrainGrace != 25*time.Second {
		t.Fatalf("unexpected configured stream settings: %+v", cfg)
	}

	cfg, err = LoadStream(ctx, config.Values{
		"REALTIME_LISTEN_HOST": "0.0.0.0",
		"REALTIME_LISTEN_PORT": "31001",
		"REALTIME_TLS_MODE":    "direct",
	})
	if err != nil {
		t.Fatalf("LoadStream direct mode: %v", err)
	}
	if cfg.Address != "0.0.0.0:31001" || cfg.TLSMode != "direct" {
		t.Fatalf("unexpected direct stream settings: %+v", cfg)
	}

	for _, tc := range []struct {
		key, val string
	}{
		{"REALTIME_LISTEN_PORT", "0"},
		{"REALTIME_LISTEN_PORT", "70000"},
		{"REALTIME_LISTEN_PORT", "abc"},
		{"REALTIME_TLS_MODE", "mutual"},
		{"REALTIME_DRAIN_GRACE_SECONDS", "0"},
		{"REALTIME_DRAIN_GRACE_SECONDS", "9999"},
		{"REALTIME_DRAIN_GRACE_SECONDS", "fast"},
		{"REALTIME_SSL_CERT", "not-a-cert"},
		{"REALTIME_SSL_KEY", "orphan-key"},
	} {
		vals := config.Values{"REALTIME_LISTEN_PORT": "31000"}
		vals[tc.key] = tc.val
		if tc.key == "REALTIME_SSL_CERT" {
			vals["REALTIME_SSL_KEY"] = "not-a-key"
		}
		_, err := LoadStream(ctx, vals)
		var fe *config.FieldError
		if !errors.As(err, &fe) {
			t.Errorf("%s=%q -> err=%v, want FieldError", tc.key, tc.val, err)
			continue
		}
		wantField := tc.key
		if tc.key == "REALTIME_SSL_KEY" {
			wantField = "REALTIME_SSL_CERT"
		}
		if fe.Field != wantField {
			t.Errorf("%s=%q -> FieldError(%s), want FieldError(%s)", tc.key, tc.val, fe.Field, wantField)
		}
	}

	// Missing key when cert is supplied must identify REALTIME_SSL_KEY.
	_, err = LoadStream(ctx, config.Values{"REALTIME_SSL_CERT": "cert-only"})
	var fe *config.FieldError
	if !errors.As(err, &fe) || fe.Field != "REALTIME_SSL_KEY" {
		t.Fatalf("cert without key -> err=%v, want FieldError(REALTIME_SSL_KEY)", err)
	}
}

func TestStreamDisabledWhenPortEmpty(t *testing.T) {
	cfg, err := LoadStream(t.Context(), config.Values{})
	if err != nil {
		t.Fatal(err)
	}
	sink := new(capturedUnit)
	if err := BindStream(StreamInputs{
		Units:      sink,
		Settings:   cfg,
		Routes:     NewStreamRoutes(),
		DrainHooks: NewDrainHooks(),
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
	}); err != nil {
		t.Fatalf("BindStream disabled: %v", err)
	}
	if sink.unit.ID != "system.http.stream" || sink.unit.Start != nil || sink.unit.Quiesce != nil {
		t.Fatalf("disabled stream unit should not register listener lifecycle: %+v", sink.unit)
	}
	app, err := host.New(host.Plan{Units: []host.Unit{sink.unit}}, host.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := app.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestStreamManifestResolvesAlongsideAccept(t *testing.T) {
	var httpManifest spi.Manifest
	if err := manifestfile.Read("extension.json", &httpManifest); err != nil {
		t.Fatalf("read extension.json: %v", err)
	}
	logManifest := spi.Manifest{
		Format: spi.NamedFormat,
		ID:     "system.logging",
		SPI:    spi.Span{Major: 1},
		Units: []spi.Declaration{{
			ID:       "system.logging.logger",
			Register: "BindLogger",
			Provides: []spi.Capability{{Name: "telemetry.logger", Version: spi.Version{Major: 1}, From: "logger"}},
		}},
	}
	contribManifest := spi.Manifest{
		Format: spi.NamedFormat,
		ID:     "platform.realtime",
		SPI:    spi.Span{Major: 1},
		Units: []spi.Declaration{{
			ID:       "platform.realtime.gateway",
			Register: "BindGateway",
			Contributes: []spi.Contribution{
				{Slot: "transport.stream.routes", Major: 1, IDs: []string{"realtime.ws"}, To: "in.Routes"},
				{Slot: "realtime.drain", Major: 1, IDs: []string{"realtime.gateway"}, To: "in.Drain"},
			},
		}},
	}
	profile := spi.Profile{
		Format: spi.Format,
		ID:     "stream-check",
		Selected: []string{
			"system.logging.logger",
			"system.http.accept",
			"system.http.stream",
			"platform.realtime.gateway",
		},
	}
	if _, err := assemble.Resolve(profile, []spi.Manifest{logManifest, httpManifest, contribManifest}); err != nil {
		t.Fatalf("assemble.Resolve with system.http.stream: %v", err)
	}
}

func TestStreamRouteStaysAliveAndReverseQuiesceDrainsBeforeWait(t *testing.T) {
	drainSignal := make(chan struct{})
	handlerReady := make(chan struct{})
	handlerExited := make(chan struct{})
	hook1Entered := make(chan struct{})
	hook2Entered := make(chan struct{})
	releaseHooks := make(chan struct{})

	var eventMu sync.Mutex
	var events []string
	recordEvent := func(ev string) {
		eventMu.Lock()
		events = append(events, ev)
		eventMu.Unlock()
	}

	routes := NewStreamRoutes()
	if err := routes.AddOwnedStreamRoute("platform.realtime", transport.StreamRoute{
		ID:             "stream.events",
		Method:         "GET",
		Path:           "/stream/events",
		OperationOwner: "platform.realtime",
		OperationName:  "events stream",
		Handle: stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
			op, _ := operation.From(r.Context())
			flusher, ok := w.(stdhttp.Flusher)
			if !ok {
				stdhttp.Error(w, "missing flusher", stdhttp.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(stdhttp.StatusOK)
			fmt.Fprintf(w, "ready:%s/%s\n", op.Owner, op.Name)
			flusher.Flush()
			close(handlerReady)

			select {
			case <-drainSignal:
				fmt.Fprint(w, "event:reconnect\n")
				flusher.Flush()
				recordEvent("handler-exited-after-drain")
			case <-r.Context().Done():
				recordEvent("handler-canceled")
			}
			close(handlerExited)
		}),
	}); err != nil {
		t.Fatal(err)
	}

	var gotGrace atomic.Int64
	hooks := NewDrainHooks()
	if err := hooks.AddDrainHook(realtime.DrainHook{
		ID: "hook-a",
		Drain: func(_ context.Context, grace time.Duration) error {
			gotGrace.Store(int64(grace))
			recordEvent("hook-a-invoked")
			close(hook1Entered)
			<-releaseHooks
			close(drainSignal)
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := hooks.AddDrainHook(realtime.DrainHook{
		ID: "hook-b",
		Drain: func(_ context.Context, _ time.Duration) error {
			recordEvent("hook-b-invoked")
			close(hook2Entered)
			<-releaseHooks
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	var logs bytes.Buffer
	sink := new(capturedUnit)
	const wantGrace = 3 * time.Second
	if err := BindStream(StreamInputs{
		Units:      sink,
		Settings:   StreamSettings{Address: "127.0.0.1:0", TLSMode: "proxy", DrainGrace: wantGrace},
		Routes:     routes,
		DrainHooks: hooks,
		Logger:     slog.New(slog.NewJSONHandler(&logs, nil)),
	}); err != nil {
		t.Fatal(err)
	}

	var prereqReleased atomic.Bool
	prereq := host.Unit{
		ID: "system.fake-broker",
		Init: func(_ context.Context, res host.ResourceScope, _ host.TaskScope) error {
			return res.Defer("broker", func(context.Context) error {
				prereqReleased.Store(true)
				return nil
			})
		},
	}

	app, err := host.New(host.Plan{
		Units: []host.Unit{prereq, sink.unit},
		Edges: []host.Edge{{From: prereq.ID, To: sink.unit.ID, Reason: "requires broker"}},
	}, host.Options{ShutdownTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}

	var logRec struct{ Address string }
	if err := json.Unmarshal(logs.Bytes(), &logRec); err != nil || logRec.Address == "" {
		t.Fatalf("parse listening address from logs %q: %v", logs.String(), err)
	}

	client := &stdhttp.Client{Transport: &stdhttp.Transport{}}
	defer client.CloseIdleConnections()

	resp, err := client.Get("http://" + logRec.Address + "/stream/events")
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	defer resp.Body.Close()

	reader := bufio.NewReader(resp.Body)
	firstLine, err := reader.ReadString('\n')
	if err != nil || strings.TrimSpace(firstLine) != "ready:platform.realtime/events stream" {
		t.Fatalf("first stream line = %q, err = %v", firstLine, err)
	}
	<-handlerReady

	// Begin shutdown in background; Reverse Quiesce must immediately reject new
	// requests with 503 AND invoke both drain hooks concurrently BEFORE waiting.
	stopErrCh := make(chan error, 1)
	go func() {
		stopErrCh <- app.Stop(context.Background())
	}()

	// Both hooks must enter concurrently while releaseHooks is still blocked.
	for name, ch := range map[string]chan struct{}{"hook-a": hook1Entered, "hook-b": hook2Entered} {
		select {
		case <-ch:
		case <-time.After(3 * time.Second):
			t.Fatalf("%s was not invoked concurrently during Quiesce", name)
		}
	}
	if time.Duration(gotGrace.Load()) != wantGrace {
		t.Fatalf("drain hook received grace=%v, want %v", time.Duration(gotGrace.Load()), wantGrace)
	}

	// New request during Quiesce must be rejected immediately with 503.
	rejectClient := &stdhttp.Client{Timeout: 2 * time.Second}
	defer rejectClient.CloseIdleConnections()
	rejectResp, err := rejectClient.Get("http://" + logRec.Address + "/stream/events")
	if err != nil {
		t.Fatalf("request during drain failed: %v", err)
	}
	rejectResp.Body.Close()
	if rejectResp.StatusCode != stdhttp.StatusServiceUnavailable {
		t.Fatalf("status during drain = %d, want 503", rejectResp.StatusCode)
	}

	// Handler must still be alive waiting for drain signal.
	select {
	case <-handlerExited:
		t.Fatal("handler exited before drain hook signaled it")
	default:
	}

	// Release drain hooks -> hook-a signals handler -> handler sends reconnect & exits.
	close(releaseHooks)

	secondLine, err := reader.ReadString('\n')
	if err != nil || strings.TrimSpace(secondLine) != "event:reconnect" {
		t.Fatalf("second stream line = %q, err = %v", secondLine, err)
	}

	select {
	case stopErr := <-stopErrCh:
		if stopErr != nil {
			t.Fatalf("app.Stop returned error: %v", stopErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("app.Stop timed out")
	}

	if !prereqReleased.Load() {
		t.Fatal("prerequisite resource was not released after clean stream quiesce")
	}

	// Verify drain hooks ran strictly before handler exit.
	eventMu.Lock()
	snapshot := append([]string(nil), events...)
	eventMu.Unlock()
	if len(snapshot) != 3 || snapshot[2] != "handler-exited-after-drain" {
		t.Fatalf("unexpected reverse quiesce event sequence: %v", snapshot)
	}

	// Listener socket must be closed after shutdown.
	conn, err := net.DialTimeout("tcp", logRec.Address, 200*time.Millisecond)
	if err == nil {
		conn.Close()
		t.Fatal("stream listener still accepts after shutdown")
	}
}

func TestStreamReverseQuiesceForceCancelsStubbornHandlerAndReturnsNil(t *testing.T) {
	handlerStarted := make(chan struct{})
	handlerCanceled := make(chan struct{})
	drainCalled := make(chan struct{})

	routes := NewStreamRoutes()
	if err := routes.AddStreamRoute(transport.StreamRoute{
		ID:             "stream.stubborn",
		Method:         "GET",
		Path:           "/stream/stubborn",
		OperationOwner: "platform.realtime",
		OperationName:  "stubborn stream",
		Handle: stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
			flusher := w.(stdhttp.Flusher)
			w.WriteHeader(stdhttp.StatusOK)
			fmt.Fprint(w, "open\n")
			flusher.Flush()
			close(handlerStarted)
			<-r.Context().Done()
			close(handlerCanceled)
		}),
	}); err != nil {
		t.Fatal(err)
	}

	hooks := NewDrainHooks()
	if err := hooks.AddDrainHook(realtime.DrainHook{
		ID: "notify-only",
		Drain: func(context.Context, time.Duration) error {
			close(drainCalled)
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	var logs bytes.Buffer
	sink := new(capturedUnit)
	if err := BindStream(StreamInputs{
		Units:      sink,
		Settings:   StreamSettings{Address: "127.0.0.1:0", TLSMode: "proxy", DrainGrace: 80 * time.Millisecond},
		Routes:     routes,
		DrainHooks: hooks,
		Logger:     slog.New(slog.NewJSONHandler(&logs, nil)),
	}); err != nil {
		t.Fatal(err)
	}

	var prereqReleased atomic.Bool
	prereq := host.Unit{
		ID: "system.fake-db",
		Init: func(_ context.Context, res host.ResourceScope, _ host.TaskScope) error {
			return res.Defer("db", func(context.Context) error {
				prereqReleased.Store(true)
				return nil
			})
		},
	}

	app, err := host.New(host.Plan{
		Units: []host.Unit{prereq, sink.unit},
		Edges: []host.Edge{{From: prereq.ID, To: sink.unit.ID, Reason: "requires db"}},
	}, host.Options{ShutdownTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}

	var logRec struct{ Address string }
	if err := json.Unmarshal(logs.Bytes(), &logRec); err != nil {
		t.Fatal(err)
	}

	client := &stdhttp.Client{Transport: &stdhttp.Transport{}}
	defer client.CloseIdleConnections()
	resp, err := client.Get("http://" + logRec.Address + "/stream/stubborn")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	<-handlerStarted

	if err := app.Stop(context.Background()); err != nil {
		t.Fatalf("app.Stop must return nil even after forced stream cancel: %v", err)
	}

	select {
	case <-drainCalled:
	default:
		t.Fatal("drain hook was not called before force cancel")
	}
	select {
	case <-handlerCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("stubborn stream handler base context was not canceled")
	}
	if !prereqReleased.Load() {
		t.Fatal("prerequisite resource was marked retained instead of released")
	}
	for _, res := range app.Resources() {
		if res.Status == "retained" {
			t.Fatalf("resource %+v was retained after stream quiesce", res)
		}
	}
}

func TestStreamRoutesRejectConflictsAndEquivalentPatterns(t *testing.T) {
	routes := NewStreamRoutes()
	if err := routes.AddOwnedStreamRoute("owner.a", transport.StreamRoute{
		ID:             "stream.room",
		Method:         "GET",
		Path:           "/ws/rooms/{id}",
		OperationOwner: "owner.a",
		OperationName:  "room ws",
		Handle:         stdhttp.NotFoundHandler(),
	}); err != nil {
		t.Fatal(err)
	}
	if routes.StreamRouteID(transport.StreamRoute{ID: "stream.room"}) != "stream.room" {
		t.Fatal("unexpected StreamRouteID")
	}
	if err := routes.AddOwnedStreamRoute("owner.b", transport.StreamRoute{
		ID:             "stream.room",
		Method:         "GET",
		Path:           "/ws/other",
		OperationOwner: "owner.b",
		OperationName:  "other ws",
		Handle:         stdhttp.NotFoundHandler(),
	}); err == nil {
		t.Fatal("expected duplicate stream route ID conflict")
	}
	if err := routes.AddOwnedStreamRoute("owner.b", transport.StreamRoute{
		ID:             "stream.room.alias",
		Method:         "GET",
		Path:           "/ws/rooms/{room}",
		OperationOwner: "owner.b",
		OperationName:  "room alias ws",
		Handle:         stdhttp.NotFoundHandler(),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := routes.Build(); err == nil || !strings.Contains(err.Error(), "owner.a") || !strings.Contains(err.Error(), "owner.b") {
		t.Fatalf("expected equivalent chi pattern conflict naming both owners, got %v", err)
	}
}
