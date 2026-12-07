package pool

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

var (
	ErrBlockedAddress  = errors.New("outbound request target resolves to a blocked non-public address")
	ErrDisallowedScheme = errors.New("outbound request scheme must be https")
	ErrTooManyRedirects = errors.New("outbound request exceeded maximum redirects")

	cgnatPrefix     = netip.MustParsePrefix("100.64.0.0/10")
	benchmarkPrefix = netip.MustParsePrefix("198.18.0.0/15")
)

// IsPublicAddr reports whether addr is a globally routable public unicast IP.
func IsPublicAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	u := addr.Unmap()
	if u.IsLoopback() || u.IsPrivate() || u.IsLinkLocalUnicast() || u.IsLinkLocalMulticast() || u.IsMulticast() || u.IsUnspecified() {
		return false
	}
	if u.Is4() && (cgnatPrefix.Contains(u) || benchmarkPrefix.Contains(u)) {
		return false
	}
	return u.IsGlobalUnicast()
}

type SafeClient struct {
	client *http.Client
}

// NewSafeClient builds an SSRF-hardened HTTP client that blocks non-public IPs at both
// DNS resolution time and socket dial Control time, forbids HTTPS downgrades, and caps redirects.
func NewSafeClient(base *http.Client) *SafeClient {
	var transport http.RoundTripper = http.DefaultTransport
	if base != nil && base.Transport != nil {
		transport = base.Transport
	}
	if ht, ok := transport.(*http.Transport); ok {
		cloned := ht.Clone()
		dialer := &net.Dialer{
			Timeout:   8 * time.Second,
			KeepAlive: 30 * time.Second,
			Control: func(_, address string, _ syscall.RawConn) error {
				ap, err := netip.ParseAddrPort(address)
				if err != nil || !IsPublicAddr(ap.Addr()) {
					return ErrBlockedAddress
				}
				return nil
			},
		}
		cloned.DialContext = dialer.DialContext
		transport = cloned
	}
	rt := safeRoundTripper{next: transport}
	c := &http.Client{
		Transport: rt,
		Timeout:   10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return ErrTooManyRedirects
			}
			if req.URL == nil || req.URL.Scheme != "https" {
				return ErrDisallowedScheme
			}
			return nil
		},
	}
	return &SafeClient{client: c}
}

func (s *SafeClient) Do(req *http.Request) (*http.Response, error) {
	return s.client.Do(req)
}

// Fetch performs an SSRF-hardened HTTPS GET request and reads at most maxBytes of response body.
func (s *SafeClient) Fetch(ctx context.Context, rawURL string, headers map[string]string, maxBytes int64) (statusCode int, finalURL string, body []byte, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, "", nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return 0, "", nil, err
	}
	defer func() {
		// Response body has been bounded-read or discarded; close error does not alter fetched payload.
		_ = resp.Body.Close()
	}()
	final := rawURL
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL.String()
	}
	var reader io.Reader = resp.Body
	if maxBytes > 0 {
		reader = io.LimitReader(resp.Body, maxBytes)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return resp.StatusCode, final, nil, err
	}
	return resp.StatusCode, final, data, nil
}

type safeRoundTripper struct {
	next http.RoundTripper
}

func (rt safeRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if req == nil || req.URL == nil || req.URL.Scheme != "https" {
		if req != nil && req.Body != nil {
			// Request is rejected prior to dispatch; closing releases caller buffers.
			_ = req.Body.Close()
		}
		return nil, ErrDisallowedScheme
	}
	if err := checkPublicHost(req.Context(), req.URL.Host); err != nil {
		if req.Body != nil {
			// Request is rejected prior to dialing; closing releases caller buffers.
			_ = req.Body.Close()
		}
		return nil, err
	}
	return rt.next.RoundTrip(req)
}

func checkPublicHost(ctx context.Context, host string) error {
	hostname := host
	if h, _, err := net.SplitHostPort(host); err == nil {
		hostname = h
	}
	if ip, err := netip.ParseAddr(hostname); err == nil {
		if !IsPublicAddr(ip) {
			return ErrBlockedAddress
		}
		return nil
	}
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", hostname)
	if err != nil || len(addrs) == 0 {
		return err
	}
	for _, ip := range addrs {
		if !IsPublicAddr(ip) {
			return ErrBlockedAddress
		}
	}
	return nil
}
