package pool

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
)

var (
	ErrBlockedAddress   = errors.New("outbound request target resolves to a blocked non-public address")
	ErrDisallowedScheme = errors.New("outbound request scheme must be https")
	ErrTooManyRedirects = errors.New("outbound request exceeded maximum redirects")

	cgnatPrefix      = netip.MustParsePrefix("100.64.0.0/10")
	benchmarkPrefix  = netip.MustParsePrefix("198.18.0.0/15")
	metadataV4Prefix = netip.MustParsePrefix("169.254.169.254/32")
	metadataV6Prefix = netip.MustParsePrefix("fd00:ec2::254/128")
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

func isMetadataAddr(addr netip.Addr) bool {
	u := addr.Unmap()
	return metadataV4Prefix.Contains(u) || metadataV6Prefix.Contains(u)
}

// IsAllowedAddr checks addr against public unicast rules plus optional explicit
// enterprise internal CIDR allowlists while unconditionally blocking cloud metadata endpoints.
func IsAllowedAddr(addr netip.Addr, allowedCIDRs []netip.Prefix) (allowed bool, matchedInternal bool) {
	if !addr.IsValid() {
		return false, false
	}
	u := addr.Unmap()
	if isMetadataAddr(u) {
		return false, false
	}
	if IsPublicAddr(u) {
		return true, false
	}
	for _, p := range allowedCIDRs {
		if p.Contains(u) {
			return true, true
		}
	}
	return false, false
}

// ParseCIDRs parses a slice of IP or CIDR strings into canonical netip.Prefix entries.
func ParseCIDRs(raw []string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(raw))
	for _, item := range raw {
		s := strings.TrimSpace(item)
		if s == "" {
			continue
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p.Masked())
			continue
		}
		if addr, err := netip.ParseAddr(s); err == nil {
			u := addr.Unmap()
			out = append(out, netip.PrefixFrom(u, u.BitLen()))
		}
	}
	return out
}

const (
	defaultFetchMaxBytes  = 32 << 20 // 32 MiB cap when caller omits maxBytes
	maxCachedPolicyPools  = 32
)

type cachedPolicyClient struct {
	client          *http.Client
	clientNoTimeout *http.Client
	transport       *http.Transport
}

type SafeClient struct {
	baseTransport *http.Transport
	observer      telemetry.Observer
	client        *http.Client

	policyMu    sync.Mutex
	policyPools map[string]cachedPolicyClient
}

func extractBaseTransport(base *http.Client) (*http.Transport, telemetry.Observer) {
	var rt http.RoundTripper = http.DefaultTransport
	if base != nil && base.Transport != nil {
		rt = base.Transport
	}
	var obs telemetry.Observer
	for {
		if ot, ok := rt.(*observedTransport); ok {
			if obs == nil {
				obs = ot.observer
			}
			rt = ot.next
			continue
		}
		break
	}
	if ht, ok := rt.(*http.Transport); ok {
		return ht, obs
	}
	if ht, ok := http.DefaultTransport.(*http.Transport); ok {
		return ht, obs
	}
	return &http.Transport{}, obs
}

func buildPolicyClient(baseHT *http.Transport, observer telemetry.Observer, allowedCIDRs []netip.Prefix, allowHTTPForAllowed bool) (*http.Client, *http.Transport) {
	cloned := baseHT.Clone()
	dialer := &net.Dialer{
		Timeout:   8 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil {
				return ErrBlockedAddress
			}
			ok, _ := IsAllowedAddr(ap.Addr(), allowedCIDRs)
			if !ok {
				return ErrBlockedAddress
			}
			return nil
		},
	}
	cloned.DialContext = dialer.DialContext

	var inner http.RoundTripper = cloned
	if observer != nil {
		inner = Observe(cloned, observer)
	}
	rt := safeRoundTripper{
		next:                inner,
		allowedCIDRs:        allowedCIDRs,
		allowHTTPForAllowed: allowHTTPForAllowed,
	}
	c := &http.Client{
		Transport: rt,
		Timeout:   10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return ErrTooManyRedirects
			}
			if req.URL == nil {
				return ErrDisallowedScheme
			}
			if req.URL.Scheme == "https" {
				return nil
			}
			if req.URL.Scheme == "http" && allowHTTPForAllowed && len(allowedCIDRs) > 0 {
				return nil
			}
			return ErrDisallowedScheme
		},
	}
	return c, cloned
}

// NewSafeClient builds an SSRF-hardened HTTP client that blocks non-public IPs at both
// DNS resolution time and socket dial Control time, forbids HTTPS downgrades, and caps redirects.
// It unwraps observedTransport before cloning *http.Transport so socket-level Control hooks
// remain active even when telemetry observation is enabled.
func NewSafeClient(base *http.Client) *SafeClient {
	baseHT, obs := extractBaseTransport(base)
	c, _ := buildPolicyClient(baseHT, obs, nil, false)
	return &SafeClient{
		baseTransport: baseHT,
		observer:      obs,
		client:        c,
		policyPools:   make(map[string]cachedPolicyClient),
	}
}

func (s *SafeClient) Do(req *http.Request) (*http.Response, error) {
	return s.client.Do(req)
}

func policyCacheKey(prefixes []netip.Prefix, allowHTTP bool) string {
	parts := make([]string, len(prefixes))
	for i, p := range prefixes {
		parts[i] = p.String()
	}
	slices.Sort(parts)
	if allowHTTP {
		return "http:" + strings.Join(parts, ",")
	}
	return "https:" + strings.Join(parts, ",")
}

func (s *SafeClient) policyClientFor(prefixes []netip.Prefix, allowHTTP bool) cachedPolicyClient {
	key := policyCacheKey(prefixes, allowHTTP)
	s.policyMu.Lock()
	defer s.policyMu.Unlock()
	if s.policyPools == nil {
		s.policyPools = make(map[string]cachedPolicyClient)
	}
	if entry, ok := s.policyPools[key]; ok {
		return entry
	}
	if len(s.policyPools) >= maxCachedPolicyPools {
		for k, v := range s.policyPools {
			if v.transport != nil {
				v.transport.CloseIdleConnections()
			}
			delete(s.policyPools, k)
		}
	}
	c, ht := buildPolicyClient(s.baseTransport, s.observer, prefixes, allowHTTP)
	cNoTimeout := *c
	cNoTimeout.Timeout = 0
	entry := cachedPolicyClient{
		client:          c,
		clientNoTimeout: &cNoTimeout,
		transport:       ht,
	}
	s.policyPools[key] = entry
	return entry
}

// DoWithPolicy executes req under the default public-only SSRF policy extended with
// explicit enterprise internal CIDR allowlists (cloud metadata remains unconditionally blocked).
func (s *SafeClient) DoWithPolicy(req *http.Request, allowedCIDRs []string, allowHTTPForAllowed bool) (*http.Response, error) {
	prefixes := ParseCIDRs(allowedCIDRs)
	if len(prefixes) == 0 && !allowHTTPForAllowed {
		return s.client.Do(req)
	}
	entry := s.policyClientFor(prefixes, allowHTTPForAllowed)
	if req != nil {
		if _, hasDeadline := req.Context().Deadline(); hasDeadline {
			// Honor caller's explicit context deadline (e.g. Gotenberg/OCR 60s timeout)
			// instead of truncating at the 10s fallback cap.
			return entry.clientNoTimeout.Do(req)
		}
	}
	return entry.client.Do(req)
}

// Fetch performs an SSRF-hardened HTTPS GET request and reads at most maxBytes of response body.
func (s *SafeClient) Fetch(ctx context.Context, rawURL string, headers map[string]string, maxBytes int64) (statusCode int, finalURL string, body []byte, err error) {
	if maxBytes <= 0 {
		maxBytes = defaultFetchMaxBytes
	}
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
	next                http.RoundTripper
	allowedCIDRs        []netip.Prefix
	allowHTTPForAllowed bool
}

func (rt safeRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if req == nil || req.URL == nil {
		return nil, ErrDisallowedScheme
	}
	scheme := strings.ToLower(req.URL.Scheme)
	if scheme != "https" && !(scheme == "http" && rt.allowHTTPForAllowed && len(rt.allowedCIDRs) > 0) {
		if req.Body != nil {
			// Request is rejected prior to dispatch; closing releases caller buffers.
			_ = req.Body.Close()
		}
		return nil, ErrDisallowedScheme
	}
	allInternal, err := checkAllowedHost(req.Context(), req.URL.Host, rt.allowedCIDRs)
	if err != nil {
		if req.Body != nil {
			// Request is rejected prior to dialing; closing releases caller buffers.
			_ = req.Body.Close()
		}
		return nil, err
	}
	if scheme == "http" && !allInternal {
		if req.Body != nil {
			// Plain HTTP is restricted exclusively to explicitly allowlisted internal CIDRs.
			_ = req.Body.Close()
		}
		return nil, ErrDisallowedScheme
	}
	return rt.next.RoundTrip(req)
}

func checkAllowedHost(ctx context.Context, host string, allowedCIDRs []netip.Prefix) (allInternal bool, err error) {
	hostname := host
	if h, _, splitErr := net.SplitHostPort(host); splitErr == nil {
		hostname = h
	}
	if ip, parseErr := netip.ParseAddr(hostname); parseErr == nil {
		ok, internal := IsAllowedAddr(ip, allowedCIDRs)
		if !ok {
			return false, ErrBlockedAddress
		}
		return internal, nil
	}
	addrs, lookupErr := net.DefaultResolver.LookupNetIP(ctx, "ip", hostname)
	if lookupErr != nil || len(addrs) == 0 {
		if lookupErr != nil {
			return false, lookupErr
		}
		return false, ErrBlockedAddress
	}
	allInternal = true
	for _, ip := range addrs {
		ok, internal := IsAllowedAddr(ip, allowedCIDRs)
		if !ok {
			return false, ErrBlockedAddress
		}
		if !internal {
			allInternal = false
		}
	}
	return allInternal, nil
}
