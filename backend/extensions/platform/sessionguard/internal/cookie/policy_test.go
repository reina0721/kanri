package cookie

import (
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
