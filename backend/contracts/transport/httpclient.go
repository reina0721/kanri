package transport

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

var errOrigin = errors.New("invalid HTTP origin")
var errRedirectLimit = errors.New("stopped after 10 redirects")

// SameOriginClient borrows a pool and cookie policy, and pins all sends to the
// endpoint's scheme, hostname and effective port. The source remains owned by its caller.
func SameOriginClient(source *http.Client, endpoint string) (*http.Client, error) {
	u, err := url.Parse(endpoint)
	if err != nil || source == nil || strings.ContainsAny(endpoint, " \\\r\n\t") {
		return nil, errOrigin
	}
	origin, ok := httpOrigin(u)
	if !ok {
		return nil, errOrigin
	}
	next := source.Transport
	if next == nil {
		next = http.DefaultTransport
	}
	policy := originTransport{origin: origin, next: next}
	redirect := source.CheckRedirect
	return &http.Client{Transport: policy, Timeout: source.Timeout, Jar: source.Jar, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if !policy.permits(req) {
			return errOrigin
		}
		if redirect != nil {
			if err := redirect(req, via); err != nil {
				return err
			}
			// A caller's CheckRedirect may rewrite the destination.
			if !policy.permits(req) {
				return errOrigin
			}
		} else if len(via) >= 10 {
			return errRedirectLimit
		}
		return nil
	}}, nil
}

type originTransport struct {
	origin string
	next   http.RoundTripper
}

func (t originTransport) permits(req *http.Request) bool {
	if req == nil || req.URL == nil {
		return false
	}
	origin, ok := httpOrigin(req.URL)
	if !ok || origin != t.origin {
		return false
	}
	if req.Host != "" && req.Host != req.URL.Host {
		authority, ok := httpOrigin(&url.URL{Scheme: req.URL.Scheme, Host: req.Host})
		if !ok || authority != origin {
			return false
		}
	}
	return true
}

func (t originTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !t.permits(req) {
		if req != nil && req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, errOrigin
	}
	return t.next.RoundTrip(req)
}

func httpOrigin(u *url.URL) (string, bool) {
	if u == nil || u.Opaque != "" || u.User != nil || u.Scheme != "https" && u.Scheme != "http" {
		return "", false
	}
	if strings.ContainsAny(u.RawQuery, " \\\r\n\t#") {
		return "", false
	}
	if _, err := url.QueryUnescape(u.RawQuery); err != nil {
		return "", false
	}
	if u.Host == "" || strings.ContainsAny(u.Host, "/\\?#@* \r\n\t") || strings.HasSuffix(u.Host, ":") {
		return "", false
	}
	name := u.Hostname()
	if name == "" {
		return "", false
	}
	if strings.HasPrefix(u.Host, "[") {
		ip, err := netip.ParseAddr(name)
		if err != nil || !ip.Is6() {
			return "", false
		}
		name = ip.String()
	} else {
		if strings.ContainsAny(name, "%[]:") {
			return "", false
		}
		// DNS names fold ASCII letters. Unicode case mappings can merge distinct
		// IDNA hosts (for example, dotted I and plain i).
		name = strings.Map(func(c rune) rune {
			if c >= 'A' && c <= 'Z' {
				return c + ('a' - 'A')
			}
			return c
		}, name)
	}
	port := u.Port()
	if port == "" {
		if u.Host != u.Hostname() && u.Host != "["+u.Hostname()+"]" {
			return "", false
		}
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return "", false
	}
	return u.Scheme + "://" + net.JoinHostPort(name, strconv.FormatUint(n, 10)), true
}

// ErrHTTPCertificate identifies a TLS verification failure without retaining
// certificate subjects, hostnames, remote addresses or request URLs.
var ErrHTTPCertificate = errors.New("HTTP certificate verification failed")

// HTTPFailure retains cancellation and certificate verification as identifiable
// failures. The adapter supplies its fixed protocol error for other transport failures.
func HTTPFailure(err, fallback error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	}
	var verification *tls.CertificateVerificationError
	var untrusted x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var hostname x509.HostnameError
	var roots x509.SystemRootsError
	if errors.As(err, &verification) || errors.As(err, &untrusted) || errors.As(err, &invalid) || errors.As(err, &hostname) || errors.As(err, &roots) {
		return ErrHTTPCertificate
	}
	return fallback
}
