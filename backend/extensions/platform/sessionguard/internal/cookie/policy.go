package cookie

import (
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
)

type CookiePolicy struct {
	domain string
	clock  clock.Source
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
