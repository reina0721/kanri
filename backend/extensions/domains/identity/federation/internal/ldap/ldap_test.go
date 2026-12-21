package ldap

import (
	"crypto/tls"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/federation/api"
)

func TestStartTLSConfigSetsServerNameAndTLS12(t *testing.T) {
	cfg := startTLSConfig("ldap.corp.example")
	if cfg.ServerName != "ldap.corp.example" {
		t.Fatalf("expected ServerName=ldap.corp.example, got %q", cfg.ServerName)
	}
	if cfg.MinVersion != tls.VersionTLS12 {
		t.Fatalf("expected MinVersion=TLS1.2, got %v", cfg.MinVersion)
	}
}

func TestValidateLDAPTargetSSRFAndCIDRPolicy(t *testing.T) {
	// Loopback and cloud metadata IPs MUST be blocked when AllowedCIDRs is empty.
	for _, blockedURL := range []string{
		"ldap://127.0.0.1:389",
		"ldaps://169.254.169.254:636",
		"ldap://[::1]:389",
		"ldap://0.0.0.0:389",
	} {
		if _, _, _, _, err := validateLDAPTarget(blockedURL, nil); !errors.Is(err, api.ErrInvalidInput) {
			t.Fatalf("expected %s to be blocked with ErrInvalidInput, got %v", blockedURL, err)
		}
	}

	// Private corporate LAN IP allowed by default when not loopback/link-local.
	host, port, scheme, ip, err := validateLDAPTarget("ldap://10.20.30.40:389", nil)
	if err != nil || host != "10.20.30.40" || port != "389" || scheme != "ldap" || ip.String() != "10.20.30.40" {
		t.Fatalf("expected corporate LAN IP allowed, got host=%s port=%s scheme=%s ip=%v err=%v", host, port, scheme, ip, err)
	}

	// Explicit AllowedCIDRs restricts targets strictly to matching CIDRs.
	if _, _, _, _, err := validateLDAPTarget("ldap://10.20.30.40:389", []string{"192.168.1.0/24"}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("expected IP outside AllowedCIDRs to be blocked, got %v", err)
	}
	if _, _, _, _, err := validateLDAPTarget("ldap://127.0.0.1:389", []string{"127.0.0.1/32"}); err != nil {
		t.Fatalf("expected explicitly allowlisted loopback IP to pass, got %v", err)
	}
}
