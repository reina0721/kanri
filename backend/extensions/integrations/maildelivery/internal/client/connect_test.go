package client

import (
	"crypto/tls"
	"testing"

	smtpconfig "github.com/reina0721/kanri/backend/extensions/integrations/maildelivery/internal"
)

func TestConstructorDoesNotDial(t *testing.T) {
	c, err := New(t.Context(), smtpconfig.Settings{Host: "127.0.0.1", Username: "fixture", Password: "fixture"}, 25, &tls.Config{MinVersion: tls.VersionTLS12})
	if err != nil || c == nil {
		t.Fatal(err)
	}
}
