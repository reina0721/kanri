package pool

import (
	"context"
	"net/http"
	"net/netip"
	"testing"
)

func TestIsPublicAddrAndSafeClientRejectsNonPublic(t *testing.T) {
	for _, blocked := range []string{"127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "100.64.0.1", "169.254.169.254", "::1", "fc00::1"} {
		if IsPublicAddr(netip.MustParseAddr(blocked)) {
			t.Fatalf("expected %s to be blocked", blocked)
		}
	}
	if !IsPublicAddr(netip.MustParseAddr("93.184.216.34")) {
		t.Fatal("expected public IPv4 to be permitted")
	}
	sc := NewSafeClient(nil)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://example.com/", nil)
	if _, err := sc.Do(req); err == nil {
		t.Fatal("expected http scheme rejection")
	}
	req2, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://127.0.0.1/", nil)
	if _, err := sc.Do(req2); err == nil {
		t.Fatal("expected loopback IP rejection")
	}
}
