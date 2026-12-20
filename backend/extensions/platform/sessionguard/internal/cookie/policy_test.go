package cookie

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type fixedClock time.Time

func (f fixedClock) Now() time.Time { return time.Time(f) }

func TestSingleSessionCookieLifecycleAndBearerRead(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	policy := WithClock("prod", ".kanri.example", fixedClock(now))

	w := httptest.NewRecorder()
	policy.SetSession(w, "opaque-tok-123", 0)
	cookies := w.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected exactly 1 session cookie, got %d", len(cookies))
	}
	c := cookies[0]
	if c.Name != SessionCookieName || c.Value != "opaque-tok-123" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Domain != "kanri.example" || c.Path != "/" {
		t.Fatalf("unexpected cookie attributes: %+v", c)
	}
	if !c.Expires.Equal(now.Add(cookieAge)) {
		t.Fatalf("unexpected expiry %v", c.Expires)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(c)
	if got := policy.ReadSession(req); got != "opaque-tok-123" {
		t.Fatalf("expected opaque-tok-123, got %q", got)
	}

	wClear := httptest.NewRecorder()
	policy.ClearSession(wClear)
	cleared := wClear.Result().Cookies()
	if len(cleared) != 1 || cleared[0].Name != SessionCookieName || cleared[0].MaxAge != -1 || cleared[0].Value != "" {
		t.Fatalf("unexpected clear cookie: %+v", cleared)
	}

	dev := NewCookiePolicy("dev", ".kanri.example")
	wDev := httptest.NewRecorder()
	dev.SetSession(wDev, "tok", time.Hour)
	if wDev.Result().Cookies()[0].Domain != "" {
		t.Fatalf("dev mode must omit Domain attribute")
	}

	reqBearer := httptest.NewRequest(http.MethodGet, "/", nil)
	reqBearer.Header.Set("Authorization", "Bearer my-token")
	if tok, ok := ReadBearer(reqBearer); !ok || tok != "my-token" {
		t.Fatalf("expected bearer token, got %q %v", tok, ok)
	}
}

func TestPlainHTTPCompatibilityCookieIsolation(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	// 1. Default policy (and zero value) never issues or accepts kanri_session_http.
	var zeroPolicy CookiePolicy
	if !zeroPolicy.SecureOnly() {
		t.Fatal("zero-value CookiePolicy must be SecureOnly")
	}
	plainReq := httptest.NewRequest(http.MethodPost, "http://198.51.100.10:5174/api/v1/auth/login", nil)
	plainReq.Header.Set("X-Forwarded-Proto", "http")
	wStrict := httptest.NewRecorder()
	zeroPolicy.SetSessionForRequest(wStrict, plainReq, "tok-strict", time.Hour)
	strictCookies := wStrict.Result().Cookies()
	if len(strictCookies) != 1 || strictCookies[0].Name != SessionCookieName || !strictCookies[0].Secure {
		t.Fatalf("strict policy must always issue Secure kanri_session, got %+v", strictCookies)
	}
	plainReq.AddCookie(&http.Cookie{Name: InsecureSessionCookieName, Value: "tok-http"})
	if got := zeroPolicy.ReadSession(plainReq); got != "" {
		t.Fatalf("strict policy must reject kanri_session_http, got %q", got)
	}

	// 2. Explicit plain-HTTP compatibility mode issues kanri_session_http on HTTP only.
	compat := WithSettings(Settings{AllowInsecureHTTP: true}, fixedClock(now))
	if compat.SecureOnly() {
		t.Fatal("compat policy must report SecureOnly=false")
	}
	wHTTP := httptest.NewRecorder()
	httpReq := httptest.NewRequest(http.MethodPost, "http://198.51.100.10:5174/api/v1/auth/login", nil)
	httpReq.Header.Set("X-Forwarded-Proto", "http")
	compat.SetSessionForRequest(wHTTP, httpReq, "tok-http-1", time.Hour)
	httpCookies := wHTTP.Result().Cookies()
	if len(httpCookies) != 1 {
		t.Fatalf("expected 1 cookie on HTTP login, got %+v", httpCookies)
	}
	hc := httpCookies[0]
	if hc.Name != InsecureSessionCookieName || hc.Value != "tok-http-1" || hc.Secure || !hc.HttpOnly || hc.SameSite != http.SameSiteLaxMode || hc.Path != "/" {
		t.Fatalf("unexpected plain-HTTP cookie: %+v", hc)
	}

	// Plain-HTTP request reads kanri_session_http.
	readHTTP := httptest.NewRequest(http.MethodGet, "http://198.51.100.10:5174/api/v1/me", nil)
	readHTTP.Header.Set("X-Forwarded-Proto", "http")
	readHTTP.AddCookie(hc)
	if got := compat.ReadSession(readHTTP); got != "tok-http-1" {
		t.Fatalf("expected tok-http-1 on plain HTTP, got %q", got)
	}

	// 3. HTTPS requests (TLS or X-Forwarded-Proto=https or Forwarded proto=https or mixed) NEVER accept kanri_session_http
	// and always issue Secure kanri_session while clearing stale kanri_session_http.
	for _, tc := range []struct {
		name  string
		build func() *http.Request
	}{
		{
			name: "direct TLS",
			build: func() *http.Request {
				r := httptest.NewRequest(http.MethodGet, "https://console.example.test/api/v1/me", nil)
				r.TLS = &tls.ConnectionState{}
				return r
			},
		},
		{
			name: "X-Forwarded-Proto https",
			build: func() *http.Request {
				r := httptest.NewRequest(http.MethodGet, "http://kanri-backend:30000/api/v1/me", nil)
				r.Header.Set("X-Forwarded-Proto", "https")
				return r
			},
		},
		{
			name: "mixed X-Forwarded-Proto fails closed to HTTPS",
			build: func() *http.Request {
				r := httptest.NewRequest(http.MethodGet, "http://kanri-backend:30000/api/v1/me", nil)
				r.Header.Set("X-Forwarded-Proto", "https, http")
				return r
			},
		},
		{
			name: "RFC 7239 Forwarded proto=https",
			build: func() *http.Request {
				r := httptest.NewRequest(http.MethodGet, "http://kanri-backend:30000/api/v1/me", nil)
				r.Header.Set("Forwarded", "for=192.0.2.1;proto=https")
				return r
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.build()
			r.AddCookie(hc)
			if got := compat.ReadSession(r); got != "" {
				t.Fatalf("HTTPS request must ignore kanri_session_http, got %q", got)
			}
			wHTTPS := httptest.NewRecorder()
			compat.SetSessionForRequest(wHTTPS, r, "tok-https", time.Hour)
			got := wHTTPS.Result().Cookies()
			if len(got) != 2 || got[0].Name != SessionCookieName || !got[0].Secure || got[1].Name != InsecureSessionCookieName || got[1].MaxAge != -1 {
				t.Fatalf("HTTPS login under compat must set Secure kanri_session and expire kanri_session_http, got %+v", got)
			}
		})
	}

	// 4. ClearSessionForRequest under compat clears both cookies.
	wClear := httptest.NewRecorder()
	compat.ClearSessionForRequest(wClear, readHTTP)
	cleared := wClear.Result().Cookies()
	if len(cleared) != 2 || cleared[0].Name != SessionCookieName || cleared[0].MaxAge != -1 || cleared[1].Name != InsecureSessionCookieName || cleared[1].MaxAge != -1 || cleared[1].Secure {
		t.Fatalf("expected both cookies cleared, got %+v", cleared)
	}
}

func TestConsoleSurfaceCookieIsStrictlyIsolatedFromWebSession(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	compat := WithSettings(Settings{AllowInsecureHTTP: true}, fixedClock(now))

	consoleLogin := httptest.NewRequest(http.MethodPost, "http://198.51.100.10:5174/api/v1/auth/login", nil)
	consoleLogin.Header.Set(SurfaceHeader, "console")
	consoleLogin.Header.Set("X-Forwarded-Proto", "http")
	wConsole := httptest.NewRecorder()
	compat.SetSessionForRequest(wConsole, consoleLogin, "tok-admin", time.Hour)
	cc := wConsole.Result().Cookies()
	if len(cc) != 1 || cc[0].Name != InsecureConsoleSessionCookieName || cc[0].Value != "tok-admin" || cc[0].Secure {
		t.Fatalf("expected isolated plain-HTTP console cookie, got %+v", cc)
	}

	webReq := httptest.NewRequest(http.MethodGet, "http://198.51.100.10:5173/api/v1/me", nil)
	webReq.Header.Set("X-Forwarded-Proto", "http")
	webReq.AddCookie(cc[0])
	if got := compat.ReadSession(webReq); got != "" {
		t.Fatalf("web request must not read console cookie, got %q", got)
	}

	consoleReq := httptest.NewRequest(http.MethodGet, "http://198.51.100.10:5174/api/v1/me", nil)
	consoleReq.Header.Set(SurfaceHeader, "console")
	consoleReq.Header.Set("X-Forwarded-Proto", "http")
	consoleReq.AddCookie(&http.Cookie{Name: InsecureSessionCookieName, Value: "tok-web"})
	if got := compat.ReadSession(consoleReq); got != "" {
		t.Fatalf("logged-out console request must not fall back to web cookie, got %q", got)
	}
	consoleReq.AddCookie(cc[0])
	if got := compat.ReadSession(consoleReq); got != "tok-admin" {
		t.Fatalf("console request expected tok-admin, got %q", got)
	}

	wClear := httptest.NewRecorder()
	compat.ClearSessionForRequest(wClear, consoleReq)
	cleared := wClear.Result().Cookies()
	if len(cleared) != 2 || cleared[0].Name != ConsoleSessionCookieName || cleared[1].Name != InsecureConsoleSessionCookieName {
		t.Fatalf("expected only console cookies cleared, got %+v", cleared)
	}
}
