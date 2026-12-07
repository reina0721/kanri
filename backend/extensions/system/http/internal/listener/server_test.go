package listener

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func newServer(t *testing.T, cfg Config, factory func() (http.Handler, error), runCtx context.Context) (*Server, chan error) {
	t.Helper()
	failures := make(chan error, 1)
	s, err := New(cfg, factory, slog.New(slog.NewTextHandler(io.Discard, nil)), func(serve func(context.Context) error) error {
		go func() {
			if err := serve(runCtx); err != nil {
				failures <- err
			}
		}()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, failures
}

func TestDirectTLSAndStartupContextLifetime(t *testing.T) {
	type runtimeKey struct{}
	run := context.WithValue(t.Context(), runtimeKey{}, "runtime")
	start, cancel := context.WithCancel(t.Context())
	defer cancel()
	s, _ := newServer(t, Config{Address: "127.0.0.1:0", TLSMode: "direct"}, func() (http.Handler, error) {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, r.Context().Value(runtimeKey{}))
		}), nil
	}, run)
	if err := s.Start(start); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := s.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	cancel()
	leaf, err := x509.ParseCertificate(s.running.server.TLSConfig.Certificates[0].Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second}
	resp, err := client.Get("https://" + s.running.socket.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || string(body) != "runtime" {
		t.Fatalf("response %q, %v", body, err)
	}
}

func TestFailedStartAndListenerFailure(t *testing.T) {
	sentinel := errors.New("invalid routes")
	s, _ := newServer(t, Config{Address: "127.0.0.1:0", TLSMode: "proxy"}, func() (http.Handler, error) { return nil, sentinel }, t.Context())
	if err := s.Start(t.Context()); !errors.Is(err, sentinel) || s.running != nil {
		t.Fatalf("failed router start: %v", err)
	}
	s.handler = func() (http.Handler, error) { return http.NotFoundHandler(), nil }
	s.config.TLSMode, s.config.Certificate = "direct", &tls.Certificate{}
	if err := s.Start(t.Context()); err == nil || s.running != nil {
		t.Fatalf("failed TLS start: %v", err)
	}
	s.config.TLSMode = "proxy"
	held, err := net.Listen("tcp", s.config.Address)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	s.config.Address = held.Addr().String()
	if err := s.Start(t.Context()); err == nil || s.running != nil {
		t.Fatalf("failed bind: %v", err)
	}
	s, failures := newServer(t, Config{Address: "127.0.0.1:0", TLSMode: "proxy"}, s.handler, t.Context())
	if err = s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = s.running.socket.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-failures:
		if !errors.Is(err, net.ErrClosed) {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("unexpected Serve error was not reported")
	}
	if err = s.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestGracefulStopPreservesRequestContext(t *testing.T) {
	started := make(chan struct{})
	shuttingDown := make(chan struct{})
	s, _ := newServer(t, Config{Address: "127.0.0.1:0", TLSMode: "proxy"}, func() (http.Handler, error) {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(started)
			<-shuttingDown
			if err := r.Context().Err(); err != nil {
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
				return
			}
			fmt.Fprint(w, "finished")
		}), nil
	}, t.Context())
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.running.server.RegisterOnShutdown(func() { close(shuttingDown) })
	client := &http.Client{Transport: &http.Transport{}, Timeout: 3 * time.Second}
	defer client.CloseIdleConnections()
	result := make(chan string, 1)
	address := s.running.socket.Addr().String()
	go func() {
		resp, err := client.Get("http://" + address)
		if err != nil {
			result <- err.Error()
			return
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			result <- err.Error()
			return
		}
		result <- string(body)
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("request did not start")
	}
	if err := s.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := <-result; got != "finished" {
		t.Fatalf("drained response %q", got)
	}
}

func TestForcedCloseWaitsForInFlightRepair(t *testing.T) {
	started, repairing, finish := make(chan struct{}), make(chan struct{}), make(chan struct{})
	s, _ := newServer(t, Config{Address: "127.0.0.1:0", TLSMode: "proxy"}, func() (http.Handler, error) {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(started)
			<-r.Context().Done()
			close(repairing)
			<-finish
		}), nil
	}, t.Context())
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		select {
		case <-finish:
		default:
			close(finish)
		}
	}()
	r := s.running
	client := &http.Client{Transport: &http.Transport{}}
	defer client.CloseIdleConnections()
	go func() {
		resp, err := client.Get("http://" + r.socket.Addr().String())
		if err == nil {
			resp.Body.Close()
		}
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("request did not start")
	}
	stopped := make(chan error, 1)
	go func() { stopped <- r.stop(t.Context(), 0, s.log) }()
	select {
	case <-repairing:
	case <-time.After(3 * time.Second):
		t.Fatal("request was not canceled on force-close")
	}
	select {
	case err := <-stopped:
		t.Fatalf("stopped during repair: %v", err)
	default:
	}
	close(finish)
	select {
	case err := <-stopped:
		if !errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "still running") {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("listener did not finish after repair")
	}
}

type diagnosticCapture chan []byte

func (c diagnosticCapture) Write(raw []byte) (int, error) {
	c <- bytes.Clone(raw)
	return len(raw), nil
}

func TestNetHTTPReportsOnlyTheStaticServerDiagnostic(t *testing.T) {
	s, _ := newServer(t, Config{Address: "127.0.0.1:0", TLSMode: "proxy"}, func() (http.Handler, error) {
		return http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("private-diagnostic-fixture") }), nil
	}, t.Context())
	lines := make(diagnosticCapture, 4)
	s.log = slog.New(slog.NewJSONHandler(lines, &slog.HandlerOptions{Level: slog.LevelError}))
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := s.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	client := &http.Client{Timeout: 3 * time.Second}
	defer client.CloseIdleConnections()
	resp, err := client.Get("http://" + s.running.socket.Addr().String() + "/private-path")
	if err == nil {
		resp.Body.Close()
		t.Fatal("net/http panic handling unexpectedly returned a response")
	}
	select {
	case line := <-lines:
		var event struct{ Msg string }
		if err := json.Unmarshal(line, &event); err != nil || event.Msg != "HTTP server error" || bytes.Contains(line, []byte("private")) || bytes.Contains(line, []byte("goroutine")) || bytes.Contains(line, []byte("127.0.0.1")) {
			t.Fatalf("net/http input escaped the diagnostic boundary: %q", line)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("net/http did not use the instance diagnostic handler")
	}
}
