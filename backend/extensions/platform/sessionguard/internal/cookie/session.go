package cookie

import (
	"net/http"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
)

const (
	// SessionCookieName is the default opaque HttpOnly, Secure session cookie for the Web workspace.
	SessionCookieName = "kanri_session"
	// InsecureSessionCookieName isolates plain-HTTP compatibility sessions from Secure HTTPS cookies.
	InsecureSessionCookieName = "kanri_session_http"
	// ConsoleSessionCookieName isolates Admin Console sessions from Web workspace sessions on the same host across ports.
	ConsoleSessionCookieName = "kanri_console_session"
	// InsecureConsoleSessionCookieName isolates plain-HTTP Admin Console sessions from HTTPS cookies.
	InsecureConsoleSessionCookieName = "kanri_console_session_http"
	// SurfaceHeader identifies the caller surface ("console" vs default web/api).
	SurfaceHeader = "X-Kanri-Surface"
)

func sessionCookieNames(r *http.Request) (secureName, httpName string) {
	if r != nil && strings.EqualFold(strings.TrimSpace(r.Header.Get(SurfaceHeader)), "console") {
		return ConsoleSessionCookieName, InsecureConsoleSessionCookieName
	}
	return SessionCookieName, InsecureSessionCookieName
}

// SetSession issues the Secure session cookie without inspecting a request.
func (p CookiePolicy) SetSession(w http.ResponseWriter, rawToken string, ttl time.Duration) {
	p.SetSessionForRequest(w, nil, rawToken, ttl)
}

// SetSessionForRequest issues a session cookie honoring the configured transport policy.
// Secure requests and default policies always issue a Secure cookie.
// Only plain-HTTP requests under explicit AUTH_SESSION_COOKIE_SECURE=false issue the *_http cookie.
// Requests carrying X-Kanri-Surface: console use an isolated cookie name so Web and Console
// do not overwrite each other when accessed on the same host/IP across different ports.
func (p CookiePolicy) SetSessionForRequest(w http.ResponseWriter, r *http.Request, rawToken string, ttl time.Duration) {
	if ttl <= 0 {
		ttl = cookieAge
	}
	secureName, httpName := sessionCookieNames(r)
	expires := clock.Now(p.clock).UTC().Add(ttl)
	if !p.allowInsecureHTTP || isSecureRequest(r) {
		http.SetCookie(w, &http.Cookie{
			Name:     secureName,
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
			p.clearCookie(w, httpName, false)
		}
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     httpName,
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
func (p CookiePolicy) ClearSessionForRequest(w http.ResponseWriter, r *http.Request) {
	secureName, httpName := sessionCookieNames(r)
	p.clearCookie(w, secureName, true)
	if p.allowInsecureHTTP {
		p.clearCookie(w, httpName, false)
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
// HTTPS requests never accept *_http cookies even when plain-HTTP compatibility is enabled.
// Plain-HTTP requests under explicit allowInsecureHTTP prefer *_http first so a stale Secure
// cookie on the same host (e.g., localhost shared across ports/schemes) cannot shadow a fresh
// plain-HTTP login session.
func (p CookiePolicy) ReadSession(r *http.Request) string {
	secureName, httpName := sessionCookieNames(r)
	if p.allowInsecureHTTP && !isSecureRequest(r) {
		if tok := strings.TrimSpace(CookieValue(r, httpName)); tok != "" {
			return tok
		}
	}
	if tok := strings.TrimSpace(CookieValue(r, secureName)); tok != "" {
		return tok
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
