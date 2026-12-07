package listener

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	stdlog "log"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	transporttls "github.com/reina0721/kanri/backend/extensions/system/http/internal/tls"
)

const (
	streamOwner              = "system.http.stream"
	streamReadHeaderTimeout  = 10 * time.Second
	streamIdleTimeout        = 120 * time.Second
	streamMaxHeaderBytes     = 64 << 10
	streamForcedCleanupGrace = 2 * time.Second
)

// StreamConfig configures the dedicated long-lived streaming listener.
type StreamConfig = transporttls.StreamSettings

// DrainHooks collects passive realtime.drain@1 hook contributions.
type DrainHooks struct {
	mu    sync.Mutex
	hooks map[string]realtime.DrainHook
}

// NewDrainHooks constructs an empty drain hook receiver.
func NewDrainHooks() *DrainHooks { return &DrainHooks{} }

// DrainHookID returns the stable contribution identity for a drain hook.
func (*DrainHooks) DrainHookID(h realtime.DrainHook) string { return h.ID }

// AddDrainHook validates and registers a drain hook contribution.
func (d *DrainHooks) AddDrainHook(h realtime.DrainHook) error {
	if d == nil {
		return errors.New("nil realtime drain hooks receiver")
	}
	id := strings.TrimSpace(h.ID)
	if id == "" || h.Drain == nil {
		return errors.New("incomplete realtime drain hook contribution")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.hooks == nil {
		d.hooks = make(map[string]realtime.DrainHook)
	}
	if _, dup := d.hooks[id]; dup {
		return fmt.Errorf("duplicate realtime drain hook %q", id)
	}
	h.ID = id
	d.hooks[id] = h
	return nil
}

// Snapshot returns registered drain hooks in deterministic ID order.
func (d *DrainHooks) Snapshot() []realtime.DrainHook {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]realtime.DrainHook, 0, len(d.hooks))
	for _, id := range slices.Sorted(maps.Keys(d.hooks)) {
		out = append(out, d.hooks[id])
	}
	return out
}

// streamGate rejects new requests immediately once sealed and tracks active
// streaming handlers (including hijacked WebSocket connections) via WaitGroup.
type streamGate struct {
	handler http.Handler
	mu      sync.Mutex
	sealed  bool
	wg      sync.WaitGroup
}

func (g *streamGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	if g.sealed {
		g.mu.Unlock()
		http.Error(w, http.StatusText(http.StatusServiceUnavailable), http.StatusServiceUnavailable)
		return
	}
	g.wg.Add(1)
	g.mu.Unlock()
	defer g.wg.Done()
	g.handler.ServeHTTP(w, r)
}

func (g *streamGate) seal() {
	g.mu.Lock()
	g.sealed = true
	g.mu.Unlock()
}

type runningStream struct {
	server *http.Server
	socket net.Listener
	cancel context.CancelCauseFunc
	gate   *streamGate
	done   chan struct{}
}

// StreamServer runs an HTTP server tuned for long-lived WebSocket/SSE connections
// with reverse quiesce draining.
type StreamServer struct {
	config    StreamConfig
	handler   func() (http.Handler, error)
	hooks     []realtime.DrainHook
	log       *slog.Logger
	observer  telemetry.Observer
	launch    func(func(context.Context) error) error
	lifecycle sync.Mutex
	running   *runningStream
}

// NewStreamServer prepares a long-lived streaming HTTP listener.
func NewStreamServer(
	cfg StreamConfig,
	handler func() (http.Handler, error),
	hooks []realtime.DrainHook,
	log *slog.Logger,
	observer telemetry.Observer,
	launch func(func(context.Context) error) error,
) (*StreamServer, error) {
	if handler == nil || launch == nil {
		return nil, errors.New("stream HTTP listener requires a handler factory and Serve task launcher")
	}
	if cfg.TLSMode == "" {
		cfg.TLSMode = transporttls.DefaultRealtimeTLSMode
	}
	if cfg.TLSMode != "proxy" && cfg.TLSMode != "direct" {
		return nil, fmt.Errorf("unknown stream HTTP TLS mode %q", cfg.TLSMode)
	}
	if cfg.DrainGrace <= 0 {
		cfg.DrainGrace = transporttls.DefaultRealtimeDrainGraceSeconds * time.Second
	}
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &StreamServer{
		config:   cfg,
		handler:  handler,
		hooks:    slices.Clone(hooks),
		log:      log,
		observer: observer,
		launch:   launch,
	}, nil
}

// Addr returns the bound listener address while running, or empty when stopped.
func (s *StreamServer) Addr() string {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	if s.running == nil || s.running.socket == nil {
		return ""
	}
	return s.running.socket.Addr().String()
}

// Start binds the streaming listener and begins serving long-lived connections.
func (s *StreamServer) Start(ctx context.Context) error {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	if s.running != nil {
		return errors.New("stream HTTP listener is already running")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	handler, err := s.handler()
	if err != nil {
		return fmt.Errorf("build stream HTTP handler: %w", err)
	}
	if handler == nil {
		return errors.New("stream HTTP handler factory returned nil")
	}
	var tlsConfig *tls.Config
	if s.config.TLSMode == "direct" {
		cert := s.config.Certificate
		if cert == nil {
			cert, err = transporttls.Localhost()
			if err != nil {
				return err
			}
			s.log.InfoContext(listenerOperation(ctx, streamOwner), "using a temporary localhost TLS certificate for stream listener")
		}
		if err := transporttls.Validate(cert); err != nil {
			return err
		}
		tlsConfig = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{*cert}}
	}
	var lc net.ListenConfig
	socket, err := lc.Listen(ctx, "tcp", s.config.Address)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return errors.Join(err, socket.Close())
	}
	gate := &streamGate{handler: handler}
	srv := &http.Server{
		Addr:              s.config.Address,
		Handler:           gate,
		TLSConfig:         tlsConfig,
		ReadHeaderTimeout: streamReadHeaderTimeout,
		ReadTimeout:       0,
		WriteTimeout:      0,
		IdleTimeout:       streamIdleTimeout,
		MaxHeaderBytes:    streamMaxHeaderBytes,
	}
	running := &runningStream{
		server: srv,
		socket: socket,
		gate:   gate,
		done:   make(chan struct{}),
	}
	s.running = running
	initialized := make(chan struct{})
	if err := s.launch(func(runtime context.Context) error {
		base, cancel := context.WithCancelCause(runtime)
		srv.ErrorLog = stdlog.New(serverDiagnostic{ctx: listenerOperation(runtime, streamOwner), log: s.log}, "", 0)
		srv.BaseContext = func(net.Listener) context.Context { return base }
		running.cancel = cancel
		close(initialized)
		var serveErr error
		if tlsConfig != nil {
			serveErr = srv.ServeTLS(socket, "", "")
		} else {
			serveErr = srv.Serve(socket)
		}
		// ServeTLS can fail during protocol setup before Serve takes ownership of socket.
		_ = socket.Close()
		close(running.done)
		if !errors.Is(serveErr, http.ErrServerClosed) {
			return fmt.Errorf("serve stream HTTP: %w", serveErr)
		}
		return nil
	}); err != nil {
		s.running = nil
		return errors.Join(err, socket.Close())
	}
	<-initialized
	s.log.InfoContext(listenerOperation(ctx, streamOwner), "stream HTTP listening", "address", socket.Addr().String(), "tls", tlsConfig != nil)
	return nil
}

// Stop executes Reverse Quiesce:
//  1. Seal admission so new requests/upgrades receive HTTP 503 immediately.
//  2. Run all registered realtime.drain@1 hooks concurrently with the grace duration.
//  3. Shut down the listener and wait for active streaming handlers within the grace
//     window (forcibly canceling base context and closing sockets if grace expires),
//     always returning nil so the host releases downstream prerequisites cleanly.
func (s *StreamServer) Stop(ctx context.Context) error {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	if s.running == nil {
		return nil
	}
	r := s.running
	s.running = nil
	s.stopRunning(ctx, r)
	return nil
}

func (s *StreamServer) stopRunning(ctx context.Context, r *runningStream) {
	start := time.Now()
	grace := s.config.DrainGrace

	// Step 1: Reject new requests and WebSocket upgrades with 503 immediately.
	r.gate.seal()

	graceCtx, graceCancel := context.WithTimeout(ctx, grace)
	defer graceCancel()

	// Step 2: Invoke all registered realtime.drain@1 hooks concurrently before waiting.
	if len(s.hooks) > 0 {
		hooksDone := make(chan struct{})
		go func() {
			var wg sync.WaitGroup
			for _, hook := range s.hooks {
				wg.Add(1)
				go func(h realtime.DrainHook) {
					defer wg.Done()
					if err := runDrainHook(graceCtx, h, grace); err != nil {
						s.log.WarnContext(listenerOperation(ctx, streamOwner), "realtime drain hook failed", "hook", h.ID, "error", err)
					}
				}(hook)
			}
			wg.Wait()
			close(hooksDone)
		}()
		select {
		case <-hooksDone:
		case <-graceCtx.Done():
			s.log.WarnContext(listenerOperation(ctx, streamOwner), "realtime drain hooks exceeded grace window")
		}
	}

	// Step 3: Shut down listener and await active stream handler WaitGroup within grace.
	handlersDone := make(chan struct{})
	go func() {
		r.gate.wg.Wait()
		close(handlersDone)
	}()

	shutdownErr := r.server.Shutdown(graceCtx)
	timedOut := shutdownErr != nil
	if !timedOut {
		select {
		case <-handlersDone:
		case <-graceCtx.Done():
			timedOut = true
		}
	}

	if timedOut {
		if s.observer != nil {
			s.observer.Record(ctx, telemetry.Sample{
				Signal:    "http.stream.drain",
				Operation: "shutdown",
				Outcome:   "timeout",
				Duration:  time.Since(start),
			})
		}
		// Grace expired: forcibly cancel active stream request contexts and close sockets.
		r.cancel(context.DeadlineExceeded)
		// Best-effort force close after grace expiration; Quiesce must return nil to avoid retained dependencies.
		_ = r.server.Close()
		cleanupCtx, cleanupCancel := context.WithTimeout(ctx, streamForcedCleanupGrace)
		select {
		case <-handlersDone:
		case <-cleanupCtx.Done():
			s.log.WarnContext(listenerOperation(ctx, streamOwner), "stream HTTP handlers still active after forced cancel")
		}
		select {
		case <-r.done:
		case <-cleanupCtx.Done():
			// Ensure socket is closed even if shutdown raced initial Serve start.
			_ = r.socket.Close()
		}
		cleanupCancel()
		return
	}

	r.cancel(nil)
	select {
	case <-r.done:
	case <-ctx.Done():
		// Ensure socket is closed if caller canceled before Serve goroutine returned.
		_ = r.socket.Close()
	}
}

func runDrainHook(ctx context.Context, h realtime.DrainHook, grace time.Duration) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("drain hook panic (%T)", recovered)
		}
	}()
	return h.Drain(ctx, grace)
}
