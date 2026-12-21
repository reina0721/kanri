package ingress

import (
	"context"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
)

func (p *Policy) Context(r *http.Request) context.Context {
	s := admission.Source{Origin: admission.AbsentOrigin, Peer: p.peer(r)}
	origin := r.Header.Values("Origin")
	switch {
	case len(origin) != 0:
		s.Origin = admission.CrossOrigin
		if len(origin) == 1 && p.cfg.origins[originKey(origin[0])] {
			s.Origin = admission.TrustedOrigin
		}
	default:
		site := r.Header.Values("Sec-Fetch-Site")
		if len(site) > 1 {
			s.Origin = admission.CrossOrigin
		} else if len(site) == 1 {
			// Same-site includes sibling origins outside the deployment allowlist.
			// An explicit foreign or malformed browser signal cannot attest to SSR.
			switch strings.ToLower(strings.TrimSpace(site[0])) {
			case "same-origin", "none":
			default:
				s.Origin = admission.CrossOrigin
			}
		}
	}
	ctx := p.scope.Capture(r.Context(), s)
	var clientIP string
	if s.Peer.IsValid() {
		clientIP = s.Peer.String()
	}
	return audit.WithRequestMeta(ctx, audit.RequestMeta{
		ClientIP:  clientIP,
		UserAgent: r.UserAgent(),
	})
}

func (p *Policy) trusted(a netip.Addr) bool {
	for _, prefix := range p.cfg.proxies {
		if prefix.Contains(a) {
			return true
		}
	}
	return false
}

// AllowPlainHTTPCookie permits non-Secure visitor cookies on plain-HTTP requests when
// AUTH_SESSION_COOKIE_SECURE=false is explicitly enabled under proxy TLS mode.
// HTTPS requests (direct TLS or forwarded proto=https) always require Secure cookies.
func (p *Policy) AllowPlainHTTPCookie(r *http.Request) bool {
	if !p.cfg.allowInsecureHTTP || r == nil || r.TLS != nil {
		return false
	}
	for _, raw := range r.Header.Values("X-Forwarded-Proto") {
		for part := range strings.SplitSeq(raw, ",") {
			if strings.EqualFold(strings.TrimSpace(part), "https") {
				return false
			}
		}
	}
	for _, raw := range r.Header.Values("Forwarded") {
		for entry := range strings.SplitSeq(raw, ",") {
			for param := range strings.SplitSeq(entry, ";") {
				k, v, ok := strings.Cut(strings.TrimSpace(param), "=")
				if ok && strings.EqualFold(strings.TrimSpace(k), "proto") &&
					strings.EqualFold(strings.Trim(strings.TrimSpace(v), `"`), "https") {
					return false
				}
			}
		}
	}
	return true
}

// LocalPlainHTTP permits anonymous HTTP cookies only for a local peer and local destination.
func (p *Policy) LocalPlainHTTP(r *http.Request) bool {
	if r == nil || r.TLS != nil {
		return false
	}
	direct, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	proto := r.Header.Values("X-Forwarded-Proto")
	proxied := p.trusted(direct.Addr().Unmap())
	if proxied {
		if len(proto) != 1 || !strings.EqualFold(strings.TrimSpace(proto[0]), "http") {
			return false
		}
	} else if len(proto) > 0 || r.Header.Get("Forwarded") != "" || r.Header.Get("X-Forwarded-For") != "" {
		return false
	}
	client := p.peer(r)
	if proxied && p.trusted(client) {
		return false
	}
	if !client.IsPrivate() && !client.IsLoopback() && !client.IsLinkLocalUnicast() {
		return false
	}
	origin := "http://" + r.Host
	key := originKey(origin)
	if key == "" {
		return false
	}
	if p.cfg.origins[key] {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast())
}

func (p *Policy) peer(r *http.Request) netip.Addr {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || ap.Addr().Zone() != "" {
		return netip.Addr{}
	}
	peer := ap.Addr().Unmap()
	if !p.trusted(peer) {
		return peer
	}
	// Bound both parse work and retained memory. Invalid forwarding falls
	// back to the real peer, including when an untrusted hop precedes it.
	values := r.Header.Values("X-Forwarded-For")
	var hops [16]netip.Addr
	var n, size int
	for _, line := range values {
		size += len(line)
		if size > 2048 {
			return peer
		}
		for raw := range strings.SplitSeq(line, ",") {
			if n == len(hops) {
				return peer
			}
			a, err := netip.ParseAddr(strings.TrimSpace(raw))
			if err != nil || a.Zone() != "" {
				return peer
			}
			hops[n] = a.Unmap()
			n++
		}
	}
	nearest := peer
	for n > 0 && p.trusted(nearest) {
		n--
		nearest = hops[n]
	}
	return nearest
}

func (p *Policy) source(ctx context.Context) admission.Source {
	if s, ok := p.scope.From(ctx); ok {
		return s
	}
	// An absent Origin is a fact established by this instance's ingress.
	// A missing or foreign classifier cannot attest to an SSR request.
	return admission.Source{Origin: admission.CrossOrigin}
}

// ClientIP returns the resolved client IP honoring ADMISSION_TRUSTED_PROXIES.
func (p *Policy) ClientIP(r *http.Request) (netip.Addr, bool) {
	if r == nil {
		return netip.Addr{}, false
	}
	if s, ok := p.scope.From(r.Context()); ok && s.Peer.IsValid() {
		return s.Peer, true
	}
	addr := p.peer(r)
	return addr, addr.IsValid()
}

// IsTrustedProxyRequest reports whether the direct peer of r belongs to ADMISSION_TRUSTED_PROXIES.
func (p *Policy) IsTrustedProxyRequest(r *http.Request) bool {
	if p == nil || r == nil {
		return false
	}
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || ap.Addr().Zone() != "" {
		return false
	}
	return p.trusted(ap.Addr().Unmap())
}

// SanitizeIP masks an IP address to a privacy-preserving prefix for session listings.
func (p *Policy) SanitizeIP(addr netip.Addr) string {
	return geoip.SanitizeAddr(addr)
}
