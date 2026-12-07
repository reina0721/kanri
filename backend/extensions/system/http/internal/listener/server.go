package listener

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	stdlog "log"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	transporttls "github.com/reina0721/kanri/backend/extensions/system/http/internal/tls"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

type Config = transporttls.Settings

type Server struct {
	config             Config
	handler            func() (http.Handler, error)
	log                *slog.Logger
	launch             func(func(context.Context) error) error
	lifecycle          sync.Mutex
	running            *listener
	metrics            bool
	controlAuthorities *x509.CertPool
}

// ForMetrics identifies the optional loopback listener before its first Start.
func (s *Server) ForMetrics() { s.metrics = true }

// ForLogControl configures the private listener before its first Start.
func (s *Server) ForLogControl(ca *x509.CertPool) { s.controlAuthorities = ca }

type listener struct {
	server   *http.Server
	socket   net.Listener
	cancel   context.CancelCauseFunc
	requests *requests
	done     chan struct{}
	owner    string
}

// New defers building the handler until dependencies have started.
func New(cfg Config, handler func() (http.Handler, error), log *slog.Logger, launch func(func(context.Context) error) error) (*Server, error) {
	if handler == nil || log == nil || launch == nil {
		return nil, errors.New("HTTP listener requires a handler factory, logger and Serve task launcher")
	}
	if cfg.TLSMode != "direct" && cfg.TLSMode != "proxy" {
		return nil, fmt.Errorf("unknown HTTP TLS mode %q", cfg.TLSMode)
	}
	return &Server{config: cfg, handler: handler, log: log, launch: launch}, nil
}

func (s *Server) Start(ctx context.Context) error {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	if s.running != nil {
		return errors.New("HTTP listener is already running")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	handler, err := s.handler()
	if err != nil {
		return fmt.Errorf("build HTTP handler: %w", err)
	}
	if handler == nil {
		return errors.New("HTTP handler factory returned nil")
	}
	owner := "system.http.accept"
	if s.metrics {
		owner = "system.http.metrics"
	} else if s.controlAuthorities != nil {
		owner = "system.http.log-control"
	}
	var tlsConfig *tls.Config
	if s.config.TLSMode == "direct" {
		cert := s.config.Certificate
		if cert == nil {
			cert, err = transporttls.Localhost()
			if err != nil {
				return err
			}
			s.log.InfoContext(listenerOperation(ctx, owner), "using a temporary localhost TLS certificate")
		}
		if err := transporttls.Validate(cert); err != nil {
			return err
		}
		tlsConfig = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{*cert}}
		if s.controlAuthorities != nil {
			tlsConfig.ClientCAs = s.controlAuthorities
			tlsConfig.ClientAuth = tls.RequireAndVerifyClientCert
			tlsConfig.MinVersion = tls.VersionTLS13
		}
	}
	var lc net.ListenConfig
	socket, err := lc.Listen(ctx, "tcp", s.config.Address)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return errors.Join(err, socket.Close())
	}
	tracker := &requests{handler: handler, done: make(chan struct{})}
	srv := &http.Server{
		Addr: s.config.Address, Handler: tracker, TLSConfig: tlsConfig,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 25 * time.Second, IdleTimeout: 75 * time.Second,
		MaxHeaderBytes: 64 << 10,
	}
	running := &listener{server: srv, socket: socket, requests: tracker, done: make(chan struct{}), owner: owner}
	s.running = running
	initialized := make(chan struct{})
	if err := s.launch(func(runtime context.Context) error {
		base, cancel := context.WithCancelCause(runtime)
		srv.ErrorLog = stdlog.New(serverDiagnostic{ctx: listenerOperation(runtime, owner), log: s.log}, "", 0)
		srv.BaseContext = func(net.Listener) context.Context { return base }
		running.cancel = cancel
		close(initialized)
		var err error
		if tlsConfig != nil {
			err = srv.ServeTLS(socket, "", "")
		} else {
			err = srv.Serve(socket)
		}
		// ServeTLS can fail during protocol setup before Serve takes ownership.
		_ = socket.Close()
		close(running.done)
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve HTTP: %w", err)
		}
		return nil
	}); err != nil {
		s.running = nil
		return errors.Join(err, socket.Close())
	}
	<-initialized
	if s.metrics {
		s.log.InfoContext(listenerOperation(ctx, owner), "metrics listening", "address", socket.Addr().String())
	} else if s.controlAuthorities != nil {
		s.log.InfoContext(listenerOperation(ctx, owner), "log control listening", "address", socket.Addr().String())
	} else {
		s.log.InfoContext(listenerOperation(ctx, owner), "HTTP listening", "address", socket.Addr().String(), "tls", tlsConfig != nil)
	}
	return nil
}

func listenerOperation(ctx context.Context, owner string) context.Context {
	info, _ := operation.From(ctx)
	info.Owner, info.Name = owner, "listener"
	return operation.With(ctx, info)
}

// net/http diagnostics can contain remote addresses, request input and panic stacks.
type serverDiagnostic struct {
	ctx context.Context
	log *slog.Logger
}

func (d serverDiagnostic) Write(raw []byte) (int, error) {
	// Recovery and timeout preserve a committed status. net/http already ignored the
	// redundant header write; the access record captures the effective status.
	if !bytes.HasPrefix(raw, []byte("http: superfluous response.WriteHeader call from ")) {
		d.log.ErrorContext(d.ctx, "HTTP server error")
	}
	return len(raw), nil
}
