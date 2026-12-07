// Package sessionguard supplies session cookie policy and modern auth/permission guards.
package sessionguard

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/extensions/platform/sessionguard/api"
	"github.com/reina0721/kanri/backend/extensions/platform/sessionguard/internal/cookie"
)

func LoadCookies(ctx context.Context, section configport.Section) (string, error) {
	return cookie.Domain(ctx, section)
}

func RegisterCookies(domain string) (api.CookiePolicy, error) {
	return BindCookies(CookieInputs{Domain: domain})
}

type CookieInputs struct {
	Domain string
	Clock  clock.Source
}

func BindCookies(in CookieInputs) (result api.CookiePolicy, err error) {
	return cookie.WithClock("", in.Domain, in.Clock), nil
}
