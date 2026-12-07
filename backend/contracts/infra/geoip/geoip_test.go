package geoip

import (
	"net/netip"
	"testing"
)

func TestSanitizeAddr(t *testing.T) {
	if got := SanitizeAddr(netip.MustParseAddr("203.0.113.42")); got != "203.0.113.0/24" {
		t.Fatalf("got %q", got)
	}
	if got := SanitizeAddr(netip.MustParseAddr("2001:db8:85a3::8a2e:370:7334")); got != "2001:db8:85a3::/48" {
		t.Fatalf("got %q", got)
	}
	if got := SanitizeAddr(netip.Addr{}); got != "" {
		t.Fatalf("expected empty for invalid addr, got %q", got)
	}
}
