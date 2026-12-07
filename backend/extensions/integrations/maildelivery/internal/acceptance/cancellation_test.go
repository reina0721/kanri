package acceptance

import (
	"context"
	"net"
	"testing"
	"time"

	smtpconfig "github.com/reina0721/kanri/backend/extensions/integrations/maildelivery/internal"
	"github.com/reina0721/kanri/backend/extensions/integrations/maildelivery/internal/delivery"
)

func TestVerificationCancellationDuringGreeting(t *testing.T) {
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	listener.SetDeadline(time.Now().Add(3 * time.Second))
	host, port, _ := net.SplitHostPort(listener.Addr().String())
	recorder := &smtpRecorder{}
	gate := &mailGate{}
	mailer := delivery.NewGated(smtpconfig.Settings{Host: host, Port: port, Username: "test", Password: "test", From: "a@example.test"}, recorder, gate)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- mailer.Send(ctx, "b@example.test", "Verification", "code")
	}()
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected SMTP cancellation")
		}
		recorder.check(t, 1, "canceled")
		if len(gate.failed) != 1 || gate.failed[0] {
			t.Fatal("caller cancellation counted as a dependency failure")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("SMTP session did not stop after cancellation")
	}
}

func TestExpiredVerificationIsCountedAsTimeout(t *testing.T) {
	recorder := &smtpRecorder{}
	mailer := delivery.NewObserved(smtpconfig.Settings{Host: "127.0.0.1", Port: "1", Username: "test", Password: "test", From: "a@example.test"}, recorder)
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	if err := mailer.Send(ctx, "b@example.test", "Verification", "content"); err == nil {
		t.Fatal("expired SMTP delivery reported success")
	}
	recorder.check(t, 1, "timeout")
}

func TestChannelBudgetBeforeDATAIsAnUpstreamFailure(t *testing.T) {
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	listener.SetDeadline(time.Now().Add(3 * time.Second))
	host, port, _ := net.SplitHostPort(listener.Addr().String())
	recorder := &smtpRecorder{}
	gate := &mailGate{budget: 300 * time.Millisecond}
	mailer := delivery.NewGated(smtpconfig.Settings{Host: host, Port: port, Username: "test", Password: "test", From: "a@example.test"}, recorder, gate)
	done := make(chan error, 1)
	go func() { done <- mailer.Send(t.Context(), "b@example.test", "Verification", "code") }()
	peer, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	select {
	case err := <-done:
		if err == nil || !gate.expired || len(gate.failed) != 1 || !gate.failed[0] {
			t.Fatal("an unconfirmed delivery did not charge the expired channel")
		}
		recorder.check(t, 1, "timeout")
	case <-time.After(3 * time.Second):
		t.Fatal("SMTP delivery exceeded its channel deadline")
	}
}
