package secretreader

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/dependency"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
)

type secretGate struct {
	t        *testing.T
	starts   int
	failed   []bool
	deny     bool
	deadline time.Time
}

func (g *secretGate) Open(d dependency.Descriptor, _ dependency.Policy) (dependency.Gate, error) {
	if d.Purpose != "secret.read" {
		g.t.Fatal("unexpected operation", d)
	}
	return g, nil
}

func (g *secretGate) Begin(ctx context.Context) (context.Context, func(bool), error) {
	g.starts++
	if g.deny {
		return nil, nil, errors.New("unavailable")
	}
	work, cancel := context.WithDeadline(ctx, g.deadline)
	return work, func(failed bool) { g.failed = append(g.failed, failed); cancel() }, nil
}

func TestSignedRequestsUseOnlySDKOriginAndOneChannelAcrossRetries(t *testing.T) {
	origin := &url.URL{Scheme: "https", Host: "secretsmanager.us-east-1.amazonaws.com"}
	g := &secretGate{t: t, deadline: time.Now().Add(10 * time.Second)}
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	jar.SetCookies(origin, []*http.Cookie{{Name: "unrelated", Value: "fixture"}})
	var attempts, redirects int
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { redirects++; return nil }}
	h.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		attempts++
		if r.URL.Scheme != origin.Scheme || r.URL.Host != origin.Host || r.Header.Get("Authorization") == "" || r.Header.Get("Cookie") != "" {
			t.Fatal("signed request escaped its SDK endpoint or imported ambient cookies")
		}
		if d, ok := r.Context().Deadline(); !ok || d.After(g.deadline) {
			t.Fatal("attempt escaped the dependency deadline")
		}
		resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Request: r}
		body := `{"SecretString":"fixture"}`
		switch attempts {
		case 1:
			resp.StatusCode = http.StatusTemporaryRedirect
			resp.Header.Set("Location", "https://unrelated.example.test/receiver")
			body = "{}"
		case 2:
			resp.StatusCode = http.StatusServiceUnavailable
			body = "{}"
		case 4:
			cancel()
			return nil, context.Canceled
		}
		resp.Body = io.NopCloser(strings.NewReader(body))
		return resp, nil
	})
	c, err := Bind(Inputs{Settings: Config{Resources: map[string]string{"app.fixture": "fixture"}, Region: "us-east-1", KeyID: "fixture", KeySecret: "synthetic"}, Client: h, Gates: g})
	if err != nil || !c.Configured() {
		t.Fatal("client unavailable", err)
	}
	if _, err := c.ReadResource(t.Context(), "app.fixture"); err == nil || attempts != 1 || redirects != 0 {
		t.Fatal("redirect replayed a signed operation")
	}
	if res, err := c.ReadResource(t.Context(), "app.fixture"); err != nil || res.State != secrets.Present || res.Value != "fixture" || attempts != 3 {
		t.Fatal("SDK retry did not recover within one logical call", err)
	}
	if _, err := c.ReadResource(ctx, "app.fixture"); err == nil || attempts != 4 {
		t.Fatal("caller cancellation was lost")
	}
	g.deny = true
	if _, err := c.ReadResource(t.Context(), "app.fixture"); err == nil || attempts != 4 {
		t.Fatal("rejected work touched the transport")
	}
	if g.starts != 4 || !slices.Equal(g.failed, []bool{true, false, false}) {
		t.Fatal("wrong logical outcome or layered retries")
	}
	if h.Jar != jar || h.CheckRedirect(nil, nil) != nil || redirects != 1 {
		t.Fatal("borrowed client settings were mutated")
	}
	disabled, err := Bind(Inputs{Settings: Config{Resources: map[string]string{"app.fixture": "fixture"}}, Client: h, Gates: g})
	if err != nil || disabled.Configured() {
		t.Fatal("empty configuration enabled AWS")
	}
	if _, err := disabled.ReadResource(t.Context(), "app.fixture"); err == nil || g.starts != 4 {
		t.Fatal("missing configuration charged the dependency")
	}
}
