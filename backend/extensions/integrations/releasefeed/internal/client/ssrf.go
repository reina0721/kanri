package client

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/release"
)

var (
	cgnatPrefix     = netip.MustParsePrefix("100.64.0.0/10")
	benchmarkPrefix = netip.MustParsePrefix("198.18.0.0/15")
)

func isPermittedAddr(addr netip.Addr, allowed []netip.Prefix) bool {
	if !addr.IsValid() {
		return false
	}
	unmapped := addr.Unmap()
	for _, pfx := range allowed {
		if pfx.Contains(unmapped) || pfx.Contains(addr) {
			return true
		}
	}
	if unmapped.IsLoopback() ||
		unmapped.IsPrivate() ||
		unmapped.IsLinkLocalUnicast() ||
		unmapped.IsLinkLocalMulticast() ||
		unmapped.IsMulticast() ||
		unmapped.IsUnspecified() {
		return false
	}
	if unmapped.Is4() && (cgnatPrefix.Contains(unmapped) || benchmarkPrefix.Contains(unmapped)) {
		return false
	}
	return unmapped.IsGlobalUnicast()
}

func checkHostAddresses(ctx context.Context, host string, allowed []netip.Prefix) error {
	hostname := host
	if h, _, err := net.SplitHostPort(host); err == nil {
		hostname = h
	}
	if ip, err := netip.ParseAddr(hostname); err == nil {
		if !isPermittedAddr(ip, allowed) {
			return release.NewError(release.ErrBlockedAddress, "blocked non-public IP literal")
		}
		return nil
	}
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", hostname)
	if err != nil || len(addrs) == 0 {
		return release.NewError(release.ErrUpstreamUnavailable, "failed to resolve feed hostname")
	}
	for _, ip := range addrs {
		if !isPermittedAddr(ip, allowed) {
			return release.NewError(release.ErrBlockedAddress, "resolved feed hostname to blocked non-public IP")
		}
	}
	return nil
}

type ssrfRoundTripper struct {
	next              http.RoundTripper
	allowedCIDRs      []netip.Prefix
	allowInsecureHTTP bool
}

func wrapSSRFRoundTripper(base http.RoundTripper, allowed []netip.Prefix, allowInsecure bool) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	if ht, ok := base.(*http.Transport); ok {
		cloned := ht.Clone()
		dialer := &net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
			Control: func(_, address string, _ syscall.RawConn) error {
				ap, err := netip.ParseAddrPort(address)
				if err != nil || !isPermittedAddr(ap.Addr(), allowed) {
					return release.NewError(release.ErrBlockedAddress, "blocked dial to non-public address")
				}
				return nil
			},
		}
		cloned.DialContext = dialer.DialContext
		base = cloned
	}
	return ssrfRoundTripper{
		next:              base,
		allowedCIDRs:      allowed,
		allowInsecureHTTP: allowInsecure,
	}
}

func (rt ssrfRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if req == nil || req.URL == nil {
		return nil, release.NewError(release.ErrInvalidEndpoint, "nil outbound request")
	}
	if req.URL.Scheme != "https" && !(rt.allowInsecureHTTP && req.URL.Scheme == "http") {
		if req.Body != nil {
			// Request is rejected before transmission; closing the unread body releases caller buffers.
			_ = req.Body.Close()
		}
		return nil, release.NewError(release.ErrInvalidEndpoint, "disallowed redirect or request scheme")
	}
	if err := checkHostAddresses(req.Context(), req.URL.Host, rt.allowedCIDRs); err != nil {
		if req.Body != nil {
			// Request is rejected before dialing; closing the unread body releases caller buffers.
			_ = req.Body.Close()
		}
		return nil, err
	}
	return rt.next.RoundTrip(req)
}
