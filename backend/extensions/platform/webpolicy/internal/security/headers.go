package security

import (
	"context"
	"net/http"
	"strings"
)

const (
	DefaultContentTypeOptions = "nosniff"
	DefaultFrameOptions       = "DENY"
	DefaultReferrerPolicy     = "strict-origin-when-cross-origin"
	DefaultHSTS               = "max-age=31536000; includeSubDomains"
)

// HeaderValues holds HTTP security header overrides. Declared as an unnamed
// struct alias so cross-leaf contributors can return it without importing webpolicy.
type HeaderValues = struct {
	ContentTypeOptions string
	FrameOptions       string
	ReferrerPolicy     string
	HSTS               string
	PermissionsPolicy  string
}

// Provider dynamically resolves per-request security header overrides.
type Provider = func(ctx context.Context) HeaderValues

// Config holds static baseline security header settings loaded from configuration.
type Config struct {
	HSTSHeader        string
	FrameOptions      string
	ReferrerPolicy    string
	PermissionsPolicy string
	IsTrustedProxy    func(*http.Request) bool
}

// Middleware returns an HTTP layer that attaches security headers to every response,
// merging static configuration defaults with an optional runtime override provider.
func Middleware(cfg Config, provider Provider) func(http.Handler) http.Handler {
	base := HeaderValues{
		ContentTypeOptions: DefaultContentTypeOptions,
		FrameOptions:       fallbackString(cfg.FrameOptions, DefaultFrameOptions),
		ReferrerPolicy:     fallbackString(cfg.ReferrerPolicy, DefaultReferrerPolicy),
		HSTS:               strings.TrimSpace(cfg.HSTSHeader),
		PermissionsPolicy:  strings.TrimSpace(cfg.PermissionsPolicy),
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			effective := base
			if provider != nil {
				ov := provider(r.Context())
				if v := cleanHeaderValue(ov.ContentTypeOptions); v != "" {
					effective.ContentTypeOptions = v
				}
				if v := cleanHeaderValue(ov.FrameOptions); v != "" {
					effective.FrameOptions = v
				}
				if v := cleanHeaderValue(ov.ReferrerPolicy); v != "" {
					effective.ReferrerPolicy = v
				}
				if v := cleanHeaderValue(ov.HSTS); v != "" {
					effective.HSTS = v
				}
				if v := cleanHeaderValue(ov.PermissionsPolicy); v != "" {
					effective.PermissionsPolicy = v
				}
			}

			h := w.Header()
			setHeaderIfEnabled(h, "X-Content-Type-Options", effective.ContentTypeOptions)
			setHeaderIfEnabled(h, "X-Frame-Options", effective.FrameOptions)
			setHeaderIfEnabled(h, "Referrer-Policy", effective.ReferrerPolicy)
			setHeaderIfEnabled(h, "Permissions-Policy", effective.PermissionsPolicy)

			hsts := effective.HSTS
			if hsts == "" && isHTTPSRequest(r, cfg.IsTrustedProxy) {
				hsts = DefaultHSTS
			}
			setHeaderIfEnabled(h, "Strict-Transport-Security", hsts)

			next.ServeHTTP(w, r)
		})
	}
}

func fallbackString(val, def string) string {
	val = strings.TrimSpace(val)
	if val == "" {
		return def
	}
	return val
}

func cleanHeaderValue(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" || strings.ContainsAny(v, "\r\n") {
		return ""
	}
	return v
}

func setHeaderIfEnabled(h http.Header, name, value string) {
	if value == "" || strings.EqualFold(value, "off") || strings.EqualFold(value, "none") {
		return
	}
	h.Set(name, value)
}

func isHTTPSRequest(r *http.Request, isTrustedProxy func(*http.Request) bool) bool {
	if r == nil {
		return false
	}
	if r.TLS != nil {
		return true
	}
	if isTrustedProxy != nil && !isTrustedProxy(r) {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}
