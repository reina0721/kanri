package acceptance

import (
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	smtpconfig "github.com/reina0721/kanri/backend/extensions/integrations/maildelivery/internal"
	"github.com/reina0721/kanri/backend/extensions/integrations/maildelivery/internal/delivery"
	"github.com/reina0721/kanri/backend/tests/support/credentialtest"
)

func TestRotatedSMTPPasswordAuthorizesDataOnlyAfterSTARTTLS(t *testing.T) {
	window := credentialtest.New()
	cert := httptest.NewTLSServer(http.NotFoundHandler())
	defer cert.Close()
	roots := x509.NewCertPool()
	roots.AddCert(cert.Certificate())
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var tested, submitted atomic.Int32
	done := make(chan error, 1)
	go func() {
		for range 6 {
			err := receiveTestMail(listener, cert.TLS, replyQuit, func(user, password string) bool {
				tested.Add(1)
				return user == "delivery" && window.Accept(password)
			}, func() { submitted.Add(1) })
			if err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	host, port, _ := net.SplitHostPort(listener.Addr().String())
	bind := func(password string) func() error {
		m := delivery.New(smtpconfig.Settings{Host: host, Port: port, Username: "delivery", Password: password, From: "sender@example.test"})
		m.TLS.RootCAs = roots
		return func() error {
			return m.Send(t.Context(), "tester@example.test", "Kanri fixture", "<b>003964</b>")
		}
	}
	window.Exercise(t, bind(window.Old), bind(window.New))
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("SMTP fixture did not complete")
	}
	if tested.Load() != 6 || submitted.Load() != 4 {
		t.Fatalf("AUTH %d DATA %d", tested.Load(), submitted.Load())
	}
}
