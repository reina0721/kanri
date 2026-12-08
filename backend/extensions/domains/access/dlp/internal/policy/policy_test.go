package policy

import "testing"

func TestMatchesAllowlist(t *testing.T) {
	if !MatchesAllowlist("203.0.113.5", nil) {
		t.Fatal("empty allowlist should permit all IPs")
	}
	cidrs := ParseCIDRList("10.0.0.0/8, 192.168.10.25\nfd00:1234::/32")
	if !MatchesAllowlist("10.24.0.9", cidrs) {
		t.Fatal("expected IPv4 inside CIDR to be allowed")
	}
	if !MatchesAllowlist("::ffff:10.24.0.9", cidrs) {
		t.Fatal("expected IPv4-mapped IPv6 inside CIDR to be allowed")
	}
	if !MatchesAllowlist("192.168.10.25", cidrs) {
		t.Fatal("expected exact single IP entry to match")
	}
	if !MatchesAllowlist("fd00:1234::55", cidrs) {
		t.Fatal("expected IPv6 inside CIDR to be allowed")
	}
	if MatchesAllowlist("198.51.100.7", cidrs) {
		t.Fatal("expected external IP to be denied")
	}
	if MatchesAllowlist("not-an-ip", cidrs) {
		t.Fatal("expected unparseable IP to fail closed when allowlist is active")
	}
}
