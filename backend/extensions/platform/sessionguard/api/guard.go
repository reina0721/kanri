package api

import (
	"net/http"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/platform/sessionguard/internal/cookie"
	"github.com/reina0721/kanri/backend/extensions/platform/sessionguard/internal/guard"
)

const (
	SessionCookieName         = cookie.SessionCookieName
	InsecureSessionCookieName = cookie.InsecureSessionCookieName
)

type Auth = guard.Auth
type CookiePolicy = cookie.CookiePolicy
type CookieSettings = cookie.Settings

func NewModernAuth(resolver access.SessionResolver, perms access.PermissionCheck, r audit.Recorder, policy admission.Policy, resp transport.Responder) *Auth {
	return guard.NewModernAuth(resolver, perms, r, policy, resp)
}

func NewCookiePolicy(env, domain string) CookiePolicy { return cookie.NewCookiePolicy(env, domain) }
func NewCookiePolicyWithSettings(settings CookieSettings) CookiePolicy {
	return cookie.WithSettings(settings, nil)
}
func CookieValue(r *http.Request, name string) string { return cookie.CookieValue(r, name) }
func ReadSession(r *http.Request) string              { return cookie.ReadSession(r) }
func ReadBearer(r *http.Request) (string, bool)       { return cookie.ReadBearer(r) }
