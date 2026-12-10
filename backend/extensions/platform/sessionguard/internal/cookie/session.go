package cookie

import (
	"net/http"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
)

const (
	// SessionCookieName is the default opaque HttpOnly, Secure session cookie.
	SessionCookieName = "kanri_session"
	// InsecureSessionCookieName isolates plain-HTTP compatibility sessions from Secure HTTPS cookies.
	InsecureSessionCookieName = "kanri_session_http"
)

// SetSession issues the Secure session cookie without inspecting a request.
func (p CookiePolicy) SetSession(w http.ResponseWriter, rawToken string, ttl time.Duration) {
	p.SetSessionForRequest(w, nil, rawToken, ttl)
}

// SetSessionForRequest issues a session cookie honoring the configured transport policy.
// Secure requests and default policies always issue kanri_session with Secure=true.
// Only plain-HTTP requests under explicit AUTH_SESSION_COOKIE_SECURE=false issue kanri_session_http.
func (p CookiePolicy) SetSessionForRequest(w http.ResponseWriter, r *http.Request, rawToken string, ttl time.Duration) {
	if ttl <= 0 {
		ttl = cookieAge
	}
	expires := clock.Now(p.clock).UTC().Add(ttl)
	if !p.allowInsecureHTTP || isSecureRequest(r) {
		http.SetCookie(w, &http.Cookie{
			Name:     SessionCookieName,
			Value:    rawToken,
			Domain:   p.domain,
			Path:     "/",
			HttpOnly: true,
			Secure:   true,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   int(ttl / time.Second),
			Expires:  expires,
		})
		if p.allowInsecureHTTP {
			p.clearCookie(w, InsecureSessionCookieName, false)
		}
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     InsecureSessionCookieName,
		Value:    rawToken,
		Domain:   p.domain,
		Path:     "/",
		HttpOnly: true,
		Secure:   false,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(ttl / time.Second),
		Expires:  expires,
	})
}

// ClearSession expires the session cookie(s) immediately.
func (p CookiePolicy) ClearSession(w http.ResponseWriter) {
	p.ClearSessionForRequest(w, nil)
}

// ClearSessionForRequest expires the active session cookie(s) immediately.
func (p CookiePolicy) ClearSessionForRequest(w http.ResponseWriter, _ *http.Request) {
	p.clearCookie(w, SessionCookieName, true)
	if p.allowInsecureHTTP {
		p.clearCookie(w, InsecureSessionCookieName, false)
	}
}

func (p CookiePolicy) clearCookie(w http.ResponseWriter, name string, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Domain:   p.domain,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0).UTC(),
	})
}

// ReadSession extracts the raw opaque session token from kanri_session.
func ReadSession(r *http.Request) string {
	return strings.TrimSpace(CookieValue(r, SessionCookieName))
}

// ReadSession extracts the raw opaque session token according to the configured policy.
// HTTPS requests never accept kanri_session_http even when plain-HTTP compatibility is enabled.
func (p CookiePolicy) ReadSession(r *http.Request) string {
	if tok := ReadSession(r); tok != "" {
		return tok
	}
	if p.allowInsecureHTTP && !isSecureRequest(r) {
		return strings.TrimSpace(CookieValue(r, InsecureSessionCookieName))
	}
	return ""
}

func isSecureRequest(r *http.Request) bool {
	if r == nil || r.TLS != nil {
		return true
	}
	for _, raw := range r.Header.Values("X-Forwarded-Proto") {
		for part := range strings.SplitSeq(raw, ",") {
			if strings.EqualFold(strings.TrimSpace(part), "https") {
				return true
			}
		}
	}
	for _, raw := range r.Header.Values("Forwarded") {
		for entry := range strings.SplitSeq(raw, ",") {
			for param := range strings.SplitSeq(entry, ";") {
				k, v, ok := strings.Cut(strings.TrimSpace(param), "=")
				if ok && strings.EqualFold(strings.TrimSpace(k), "proto") &&
					strings.EqualFold(strings.Trim(strings.TrimSpace(v), `"`), "https") {
					return true
				}
			}
		}
	}
	return false
}

// ReadBearer extracts a Bearer token from the Authorization header.
func ReadBearer(r *http.Request) (string, bool) {
	raw := strings.TrimSpace(r.Header.Get("Authorization"))
	if raw == "" {
		return "", false
	}
	scheme, token, ok := strings.Cut(raw, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return "", false
	}
	return token, true
}
