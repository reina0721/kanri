package delivery

import (
	"context"
	"errors"
	smtpconfig "github.com/reina0721/kanri/backend/extensions/integrations/maildelivery/internal"
	"testing"
)

func TestTransportReadiness(t *testing.T) {
	env := smtpconfig.Settings{Host: "smtp.example.test", Port: "587", Username: "sender", Password: "secret", From: "ops@example.test"}
	unavailable := errors.New("settings unavailable")
	for _, tc := range []struct {
		name    string
		env     smtpconfig.Settings
		overlay smtpconfig.DynamicOverlay
		found   bool
		readErr error
		ready   bool
	}{
		{name: "absent"},
		{name: "environment", env: env, ready: true},
		{name: "disabled supersedes environment", env: env, found: true},
		{name: "read error", env: env, readErr: unavailable},
		{name: "relay", found: true, overlay: smtpconfig.DynamicOverlay{Enabled: true, Host: "relay", Port: 25, FromAddress: "info@example.test"}, ready: true},
		{name: "missing credentials", found: true, overlay: smtpconfig.DynamicOverlay{Enabled: true, Host: "relay", Port: 25, Username: "sender", FromAddress: "info@example.test"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := New(tc.env)
			m.SetDynamicResolver(func(context.Context) (smtpconfig.DynamicOverlay, bool, error) {
				return tc.overlay, tc.found, tc.readErr
			})
			ready, err := m.Ready(t.Context())
			if ready != tc.ready || !errors.Is(err, tc.readErr) {
				t.Fatalf("ready=%v error=%v", ready, err)
			}
			if !ready {
				stage, err := m.Submit(t.Context(), "to@example.test", "subject", "text")
				if stage != "pre_send" || err == nil {
					t.Fatalf("stage=%q error=%v", stage, err)
				}
			}
		})
	}
}
