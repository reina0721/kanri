package http

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	localtls "github.com/reina0721/kanri/backend/extensions/system/http/internal/tls"
	"github.com/reina0721/kanri/backend/kernel/host"
)

type controlSection map[string]string

func (s controlSection) Lookup(k string) (string, bool) { v, ok := s[k]; return v, ok }

type controlFunc func(context.Context, audit.Reference, string, time.Duration) error

func (f controlFunc) Available() bool { return f != nil }

func (f controlFunc) Change(c context.Context, a audit.Reference, v string, d time.Duration) error {
	return f(c, a, v, d)
}

func TestPrivateControlUsesVerifiedTLSIdentity(t *testing.T) {
	server, err := localtls.Localhost()
	if err != nil {
		t.Fatal(err)
	}
	serverKey, err := x509.MarshalPKCS8PrivateKey(server.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	clientTemplate := &x509.Certificate{NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour), BasicConstraintsValid: true, IsCA: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, clientTemplate, clientTemplate, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	clientCert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	roots := x509.NewCertPool()
	publicPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate[0]})
	roots.AppendCertsFromPEM(publicPEM)
	// The actual kernel-assigned port is published through the listener's structured log.
	s := controlSection{"LOG_CONTROL_LISTEN": "127.0.0.1:0", "LOG_CONTROL_SERVER_CERT": string(publicPEM), "LOG_CONTROL_SERVER_KEY": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: serverKey})), "LOG_CONTROL_CLIENT_CA": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))}
	cfg, err := LoadLogControl(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	address := make(chan string, 1)
	log := slog.New(&addressHandler{address: address})
	var calls atomic.Int64
	change := controlFunc(func(ctx context.Context, actor audit.Reference, level string, ttl time.Duration) error {
		if actor != audit.Ref("operator", string(der)) || level != "debug" || ttl != 2*time.Second {
			t.Error("unproven identity or wrong lease")
		}
		calls.Add(1)
		return nil
	})
	var out capturedUnit
	commands := NewCommands()
	if err := commands.AddCommand(change); err != nil {
		t.Fatal(err)
	}
	if err := commands.AddCommand(change); err == nil {
		t.Fatal("duplicate private command accepted")
	}
	if err := BindLogListener(ListenerInputs{Units: &out, Settings: cfg, Logger: log, Commands: commands}); err != nil {
		t.Fatal(err)
	}
	app, err := host.New(host.Plan{Units: []host.Unit{out.unit}}, host.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err = app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	addr := <-address
	if _, _, err = net.SplitHostPort(addr); err != nil {
		t.Fatal(err)
	}
	try := func(certs []tls.Certificate, method, path string) (int, error) {
		tr := &http.Transport{TLSClientConfig: &tls.Config{Certificates: certs, RootCAs: roots}}
		defer tr.CloseIdleConnections()
		req, err := http.NewRequestWithContext(t.Context(), method, "https://"+addr+path, nil)
		if err != nil {
			return 0, err
		}
		req.Header.Set("X-Operator", "unproven-fixture")
		res, err := (&http.Client{Transport: tr, Timeout: 2 * time.Second}).Do(req)
		if err != nil {
			return 0, err
		}
		defer res.Body.Close()
		_, _ = io.Copy(io.Discard, res.Body)
		return res.StatusCode, nil
	}
	if _, err = try(nil, "PUT", "/level/debug?seconds=2"); err == nil {
		t.Fatal("accepted an anonymous TLS peer")
	}
	for _, test := range []struct {
		method, path string
		status       int
	}{{"GET", "/metrics", 404}, {"GET", "/level/debug", 405}, {"PUT", "/level/debug?seconds=3601", 400}, {"PUT", "/level/debug?seconds=2", 204}} {
		status, err := try([]tls.Certificate{clientCert}, test.method, test.path)
		if err != nil || status != test.status {
			t.Fatalf("private request: %d %v", status, err)
		}
	}
	if calls.Load() != 1 {
		t.Fatal("unexpected operator calls")
	}
	s["LOG_CONTROL_LISTEN"] = "0.0.0.0:3456"
	if _, err = LoadLogControl(t.Context(), s); err == nil {
		t.Fatal("public listener accepted")
	}
}

func TestPrivateListenerRequiresCommandOnlyWhenEnabled(t *testing.T) {
	var out capturedUnit
	input := ListenerInputs{Units: &out, Logger: slog.Default(), Commands: NewCommands()}
	if err := BindLogListener(input); err != nil || out.unit.ID != "system.http.log-control" {
		t.Fatal(out.unit.ID, err)
	}
	out = capturedUnit{}
	input.Settings.address = "127.0.0.1:0"
	if err := BindLogListener(input); err == nil || out.unit.ID != "" {
		t.Fatal("configured listener accepted a missing command", err)
	}
	if err := input.Commands.AddCommand(controlFunc(nil)); err != nil {
		t.Fatal(err)
	}
	if err := BindLogListener(input); err == nil || out.unit.ID != "" {
		t.Fatal("configured listener accepted unavailable audit", err)
	}
}

type addressHandler struct{ address chan string }

func (*addressHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *addressHandler) WithAttrs([]slog.Attr) slog.Handler     { return h }
func (h *addressHandler) WithGroup(string) slog.Handler          { return h }
func (h *addressHandler) Handle(_ context.Context, r slog.Record) error {
	r.Attrs(func(a slog.Attr) bool {
		if r.Message == "log control listening" && a.Key == "address" {
			h.address <- a.Value.String()
		}
		return true
	})
	return nil
}
