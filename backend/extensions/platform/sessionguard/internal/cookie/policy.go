package cookie

import (
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
)

// CookiePolicy governs session cookie issuance, clearing, and extraction.
// Its zero value enforces Secure-only cookies.
type CookiePolicy struct {
	domain            string
	allowInsecureHTTP bool
	clock             clock.Source
}

func NewCookiePolicy(environment, rootDomain string) CookiePolicy {
	return WithClock(environment, rootDomain, nil)
}

func WithClock(environment, rootDomain string, source clock.Source) CookiePolicy {
	if environment == "dev" {
		rootDomain = ""
	}
	return CookiePolicy{domain: rootDomain, clock: source}
}

// WithSettings builds a CookiePolicy from validated configuration settings.
func WithSettings(settings Settings, source clock.Source) CookiePolicy {
	return CookiePolicy{
		domain:            settings.Domain,
		allowInsecureHTTP: settings.AllowInsecureHTTP,
		clock:             source,
	}
}

// SecureOnly reports whether session cookies always require the Secure attribute.
func (p CookiePolicy) SecureOnly() bool {
	return !p.allowInsecureHTTP
}
