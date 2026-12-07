package smtpconfig

import (
	"testing"
)

type section map[string]string

func (s section) Lookup(k string) (string, bool) { v, ok := s[k]; return v, ok }
func TestSettings(t *testing.T) {
	v, err := Load(t.Context(), section{"MAIL_DELIVERY_HOST": "test", "MAIL_DELIVERY_PORT": "25", "MAIL_DELIVERY_USER": "test-user", "MAIL_DELIVERY_PASSWORD": "test-password", "MAIL_FROM_ADDRESS": "from@example.test"})
	if err != nil || v.Host != "test" || v.Port != "25" || v.Username != "test-user" || v.Password != "test-password" || v.From != "from@example.test" {
		t.Fatal("Settings field selection changed", err)
	}
}

func TestSenderField(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input section
		from  string
	}{
		{"explicit sender", section{"MAIL_FROM_ADDRESS": "canonical@example.test"}, "canonical@example.test"},
		{"empty sender", section{"MAIL_FROM_ADDRESS": ""}, ""},
		{"no resolved address", section{}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings, err := Load(t.Context(), tc.input)
			if err != nil || settings.From != tc.from {
				t.Fatal("sender selection changed", err)
			}
		})
	}
}
