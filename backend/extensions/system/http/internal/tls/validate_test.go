package tls

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
)

type section map[string]string

func (s section) Lookup(k string) (string, bool) { v, ok := s[k]; return v, ok }

func TestLocalhostCertificateAndMismatchedKey(t *testing.T) {
	p, err := Localhost()
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(p); err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(p.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"localhost", "127.0.0.1", "::1"} {
		if err := c.VerifyHostname(name); err != nil {
			t.Error(err)
		}
	}
	if time.Now().Before(c.NotBefore) || time.Until(c.NotAfter) < 23*time.Hour || time.Until(c.NotAfter) > 24*time.Hour {
		t.Fatal("unexpected development certificate validity")
	}
	q, err := Localhost()
	if err != nil {
		t.Fatal(err)
	}
	if Validate(&tls.Certificate{Certificate: p.Certificate, PrivateKey: q.PrivateKey}) == nil {
		t.Fatal("accepted a different private key")
	}
}

func TestSettingsPreserveEmptyDefaultsAndDirectCertificate(t *testing.T) {
	for _, in := range []section{{}, {"SERVER_ENV": "", "SERVER_PORT": "", "SERVER_TLS_MODE": ""}} {
		cfg, err := Load(t.Context(), in)
		if err != nil || cfg.Address != ":30000" || cfg.TLSMode != "direct" || cfg.Certificate != nil {
			t.Fatal(cfg, err)
		}
	}
	for _, tc := range []struct {
		s   section
		key string
	}{{section{"SERVER_PORT": "65536"}, "SERVER_PORT"}, {section{"SERVER_TLS_MODE": "wrong"}, "SERVER_TLS_MODE"}, {section{"SERVER_ENV": "stg"}, "SSL_CERT"}, {section{"SERVER_TLS_MODE": "proxy", "SSL_KEY": "invalid"}, "SSL_CERT"}} {
		_, err := Load(t.Context(), tc.s)
		var field *config.FieldError
		if !errors.As(err, &field) || field.Field != tc.key {
			t.Fatal(tc.key, err)
		}
	}
}
