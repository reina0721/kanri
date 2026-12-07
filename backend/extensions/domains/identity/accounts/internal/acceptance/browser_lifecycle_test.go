package acceptance_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"testing"
	"time"
)

func TestUserBrowserLifecycle(t *testing.T) {
	site, stop := startAcceptanceSite(t, nil, map[string]string{
		"ACCOUNTS_PASSWORD_MEMORY_KIB": "1024",
		"ACCOUNTS_PASSWORD_TIME":       "1",
		"ACCOUNTS_PASSWORD_THREADS":    "1",
	})
	defer stop()

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar}
	baseURL, err := url.Parse(site.server.URL)
	if err != nil {
		t.Fatal(err)
	}
	cookieVal := func(name string) string {
		for _, c := range jar.Cookies(baseURL) {
			if c.Name == name {
				return c.Value
			}
		}
		return ""
	}
	call := func(method, path string, payload any) map[string]any {
		t.Helper()
		var body bytes.Buffer
		if payload != nil {
			if err := json.NewEncoder(&body).Encode(payload); err != nil {
				t.Fatal(err)
			}
		}
		req, err := http.NewRequestWithContext(t.Context(), method, site.server.URL+path, &body)
		if err != nil {
			t.Fatal(err)
		}
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return out
	}

	const email = "Reader@example.test"
	now := time.Now().UnixMilli()
	const invitation = "INV1-AB24-CD68"
	if err := site.ds.Collection("user-invitation-codes").Insert(t.Context(), map[string]any{
		"creatorUUID": "existing", "creatorUid": int64(919), "invitationCode": invitation,
		"disabled": false, "generationDateTime": now, "editDateTime": now, "createDateTime": now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := site.ds.Collection("general-email-verification-codes").Insert(t.Context(), map[string]any{
		"email": email, "emailLowerCase": "reader@example.test", "exclusive": "registration",
		"verificationCreatedDate": now, "verificationCode": "001234", "used": false,
		"totalCreateTimesToday": 1, "totalVerifierTimesToday": 0,
	}); err != nil {
		t.Fatal(err)
	}
	reg := call("POST", "/api/v1/auth/register", map[string]any{
		"email": email, "username": "reader", "password": "browser-test-password",
		"verificationCode": "001234", "invitationCode": invitation,
	})
	if reg["data"] == nil || cookieVal("kanri_session") == "" {
		t.Fatalf("registration did not issue single session cookie: %v", reg)
	}
	session := call("GET", "/api/v1/auth/session", nil)
	if session["data"].(map[string]any)["authenticated"] != true {
		t.Fatalf("session not authenticated: %v", session)
	}
	call("POST", "/api/v1/auth/logout", nil)
	if cookieVal("kanri_session") != "" {
		t.Fatal("logout did not clear kanri_session cookie")
	}
	session = call("GET", "/api/v1/auth/session", nil)
	if session["data"].(map[string]any)["authenticated"] != false {
		t.Fatalf("revoked session remained authenticated: %v", session)
	}
	logged := call("POST", "/api/v1/auth/login", map[string]string{"email": email, "password": "browser-test-password"})
	if logged["data"] == nil || cookieVal("kanri_session") == "" {
		t.Fatalf("login did not issue session cookie: %v", logged)
	}
}
