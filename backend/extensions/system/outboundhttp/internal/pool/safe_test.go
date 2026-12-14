package pool

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
)

type noopObserver struct{}

func (noopObserver) Start(ctx context.Context, _ string) (context.Context, func(error)) {
	return ctx, func(error) {}
}
func (noopObserver) Active(context.Context, string, int64)         {}
func (noopObserver) Record(context.Context, telemetry.Sample)                          {}
func (noopObserver) Extract(ctx context.Context, _, _ string) context.Context          { return ctx }
func (noopObserver) Inject(context.Context, string) string                             { return "" }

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

func TestSafeClientRetainsSocketDialControlWhenWrappedWithObserver(t *testing.T) {
	base := &http.Client{
		Transport: Observe(http.DefaultTransport.(*http.Transport).Clone(), noopObserver{}),
	}
	sc := NewSafeClient(base)
	rt, ok := sc.client.Transport.(safeRoundTripper)
	if !ok {
		t.Fatalf("expected safeRoundTripper, got %T", sc.client.Transport)
	}
	ot, ok := rt.next.(*observedTransport)
	if !ok {
		t.Fatalf("expected observedTransport wrapping hardened transport, got %T", rt.next)
	}
	ht, ok := ot.next.(*http.Transport)
	if !ok {
		t.Fatalf("expected cloned *http.Transport inside observedTransport, got %T", ot.next)
	}
	if ht.DialContext == nil {
		t.Fatal("expected hardened DialContext with socket Control to remain installed after Observer unwrap")
	}
	// Verify socket-level DialContext directly rejects loopback even bypassing RoundTrip DNS checks (anti-DNS-rebinding).
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	conn, err := ht.DialContext(context.Background(), "tcp", srv.Listener.Addr().String())
	if conn != nil {
		// Dial unexpectedly succeeded; close socket before failing test.
		_ = conn.Close()
	}
	if !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("expected socket-level DialContext to return ErrBlockedAddress, got %v", err)
	}
}

func TestSafeClientPolicyAllowsConfiguredInternalCIDRAndAlwaysBlocksMetadata(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	sc := NewSafeClient(nil)

	// Without allowlist, loopback HTTP is blocked.
	reqBlocked, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, nil)
	if _, err := sc.DoWithPolicy(reqBlocked, nil, false); err == nil {
		t.Fatal("expected loopback request blocked without CIDR policy")
	}

	// With explicit 127.0.0.0/8 + allowHTTPForAllowed, internal webhook test server succeeds.
	reqAllowed, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, nil)
	resp, err := sc.DoWithPolicy(reqAllowed, []string{"127.0.0.0/8"}, true)
	if err != nil {
		t.Fatalf("expected explicitly allowlisted CIDR to succeed, got %v", err)
	}
	// Response body is empty 204; closing releases connection cleanly.
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", resp.StatusCode)
	}

	// Cloud metadata IP remains unconditionally blocked even if 169.254.0.0/16 is listed.
	prefixes := ParseCIDRs([]string{"169.254.0.0/16", "10.0.0.0/8"})
	if ok, _ := IsAllowedAddr(netip.MustParseAddr("169.254.169.254"), prefixes); ok {
		t.Fatal("cloud metadata IPv4 must never be allowed even when link-local CIDR is listed")
	}
	if ok, internal := IsAllowedAddr(netip.MustParseAddr("10.20.30.40"), prefixes); !ok || !internal {
		t.Fatalf("expected 10.20.30.40 allowed as internal, got ok=%v internal=%v", ok, internal)
	}
}

func TestSafeClientDoWithPolicyHonorsRequestContextDeadline(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()

	sc := NewSafeClient(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	if _, err := sc.DoWithPolicy(req, []string{"127.0.0.0/8"}, true); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected request context deadline exceeded, got %v", err)
	}
}
