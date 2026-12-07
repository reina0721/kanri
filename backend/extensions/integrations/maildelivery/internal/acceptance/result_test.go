package acceptance

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	smtpconfig "github.com/reina0721/kanri/backend/extensions/integrations/maildelivery/internal"
	"github.com/reina0721/kanri/backend/extensions/integrations/maildelivery/internal/delivery"
)

func TestSMTPResultUsesSingleAuthenticatedDataExchange(t *testing.T) {
	cert := httptest.NewTLSServer(http.NotFoundHandler())
	defer cert.Close()
	roots := x509.NewCertPool()
	roots.AddCert(cert.Certificate())
	for _, tc := range []struct {
		mode              quitMode
		outcome, observed string
		messages          int32
	}{
		{rejectAuth, "rejected", "error", 0}, {rejectRecipient, "rejected", "error", 0}, {rejectDataCommand, "rejected", "error", 0},
		{rejectFinal, "rejected", "error", 1}, {deferFinal, "rejected", "error", 1},
		{dropFinal, "unknown", "error", 1}, {malformedFinal, "unknown", "error", 1}, {expireFinal, "unknown", "timeout", 1},
		{replyQuit, "accepted", "ok", 1}, {dropQuit, "accepted", "ok", 1}, {expireQuit, "accepted", "ok", 1},
	} {
		t.Run(string(tc.mode), func(t *testing.T) {
			listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			var auth, messages atomic.Int32
			done := make(chan error, 1)
			go func() {
				done <- receiveTestMail(listener, cert.TLS, tc.mode, func(user, password string) bool {
					auth.Add(1)
					return tc.mode != rejectAuth && user == "fixture" && password == "test-secret"
				}, func() { messages.Add(1) })
			}()
			host, port, _ := net.SplitHostPort(listener.Addr().String())
			recorder := new(smtpRecorder)
			gate := new(mailGate)
			if tc.mode == expireQuit || tc.mode == expireFinal {
				gate.budget = 300 * time.Millisecond
			}
			m := delivery.NewGated(smtpconfig.Settings{Host: host, Port: port, Username: "fixture", Password: "test-secret", From: "sender@example.test"}, recorder, gate)
			m.TLS.RootCAs = roots
			got, err := m.Submit(t.Context(), "tester@example.test", "Kanri fixture", "<b>003964</b>")
			if got != tc.outcome || (err == nil) != (got == "accepted") {
				t.Fatalf("result %q, error present %v", got, err != nil)
			}
			if err = <-done; err != nil {
				t.Fatal(err)
			}
			recorder.check(t, 1, tc.observed)
			if gate.starts != 1 || len(gate.failed) != 1 || auth.Load() != 1 || messages.Load() != tc.messages {
				t.Fatal("unexpected SMTP exchange counts", gate.starts, auth.Load(), messages.Load())
			}
			if err := listener.SetDeadline(time.Now().Add(10 * time.Millisecond)); err != nil {
				t.Fatal(err)
			}
			extra, err := listener.Accept()
			if extra != nil {
				extra.Close()
				t.Fatal("an SMTP call opened a second connection")
			}
			var timeout net.Error
			if !errors.As(err, &timeout) || !timeout.Timeout() {
				t.Fatal("listener check failed")
			}
		})
	}
}

func TestGreetingOutcomeBeforeAnyMessage(t *testing.T) {
	for _, tc := range []struct{ name, reply, result string }{
		{"explicit reply", "554 test-note-sentinel\r\n", "rejected"},
		{"disconnected", "", "pre_send"},
		{"malformed reply", "greeting mentions 554 test-note-sentinel\r\n", "pre_send"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			accepted := make(chan error, 1)
			go func() {
				c, e := l.Accept()
				if e == nil {
					if tc.reply != "" {
						_, e = io.WriteString(c, tc.reply)
					}
					c.Close()
				}
				accepted <- e
			}()
			host, port, _ := net.SplitHostPort(l.Addr().String())
			m := delivery.New(smtpconfig.Settings{Host: host, Port: port, Username: "test", Password: "fixture", From: "sender@example.test"})
			outcome, err := m.Submit(t.Context(), "tester@example.test", "fixture", "<b>body</b>")
			if err == nil || outcome != tc.result {
				t.Fatal("unexpected greeting evidence", outcome, err == nil)
			}
			if err := <-accepted; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestResultBeforeNetworkAndOldErrorIdentity(t *testing.T) {
	gate := &mailGate{deny: errors.New("synthetic admission failure")}
	cfg := smtpconfig.Settings{Host: "127.0.0.1", Port: "1", Username: "unused", Password: "unused", From: "sender@example.test"}
	m := delivery.NewGated(cfg, nil, gate)
	for _, input := range [][3]string{{"bad\r\nBcc:x", "test", "body"}, {"to@example.test", "", "body"}, {"to@example.test", "test", ""}} {
		result, err := m.Submit(t.Context(), input[0], input[1], input[2])
		if result != "pre_send" || err == nil || gate.starts != 0 {
			t.Fatal(result, gate.starts)
		}
	}
	result, err := m.Submit(t.Context(), "to@example.test", "test", "body")
	if result != "pre_send" || err != gate.deny || gate.starts != 1 {
		t.Fatal(result, gate.starts)
	}
	if err = m.Send(t.Context(), "to@example.test", "test", "body"); err != gate.deny || gate.starts != 2 {
		t.Fatal("legacy error identity or attempt count changed")
	}
	expired, cancel := context.WithCancel(t.Context())
	cancel()
	m = delivery.New(cfg)
	if result, err = m.Submit(expired, "to@example.test", "test", "body"); result != "pre_send" || err == nil {
		t.Fatal(result)
	}
}
