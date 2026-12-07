package fixtures

import (
	"net/http"
	"net/url"
)

// SetSession attaches the single opaque kanri_session cookie (Decision D3).
func SetSession(r *http.Request, token string) {
	r.AddCookie(&http.Cookie{Name: "kanri_session", Value: token})
}

// SetBearer attaches an Authorization: Bearer header for non-cookie API or admin calls.
func SetBearer(r *http.Request, token string) {
	r.Header.Set("Authorization", "Bearer "+token)
}

func (d *BrowserClient) Cookie(name string) string {
	u, err := url.Parse(d.Server.URL)
	if err != nil {
		d.t.Fatal(err)
	}
	for _, c := range d.Client.Jar.Cookies(u) {
		if c.Name == name {
			return c.Value
		}
	}
	return ""
}
