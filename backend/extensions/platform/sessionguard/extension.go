// Package sessionguard supplies session cookie policy and modern auth/permission guards.
package sessionguard

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/extensions/platform/sessionguard/api"
	"github.com/reina0721/kanri/backend/extensions/platform/sessionguard/internal/cookie"
)

type CookieSettings = cookie.Settings

func LoadCookies(ctx context.Context, section configport.Section) (CookieSettings, error) {
	return cookie.LoadSettings(ctx, section)
}

func RegisterCookies(domain string) (api.CookiePolicy, error) {
	return BindCookies(CookieInputs{Settings: CookieSettings{Domain: domain}})
}

type CookieInputs struct {
	Settings CookieSettings
	Clock    clock.Source
}

func BindCookies(in CookieInputs) (result api.CookiePolicy, err error) {
	return cookie.WithSettings(in.Settings, in.Clock), nil
}
