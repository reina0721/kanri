package secretreader

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
)

type section map[string]string

func (s section) Lookup(k string) (string, bool) { v, ok := s[k]; return v, ok }

func TestReaderUsesCredentialsIndependentlyOfHostingEnvironment(t *testing.T) {
	cfg, err := Load(t.Context(), section{"SERVER_ENV": "", "SECRET_LOCATION": "eu-west-1", "SECRET_ACCESS_ID": "fixture", "SECRET_ACCESS_KEY": "test-only"})
	if err != nil {
		t.Fatal(err)
	}
	client, err := Bind(Inputs{Settings: cfg, Client: http.DefaultClient})
	if err != nil || !client.Configured() {
		t.Fatal("site environment altered the independent resource reader")
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestConfiguredClientUsesSelectedTransport(t *testing.T) {
	calls := 0
	h := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("X-Amz-Target") != "secretsmanager.GetSecretValue" || !strings.Contains(r.Header.Get("Authorization"), "Credential=fixture/") {
			t.Fatal("unsigned or unrelated SDK operation")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"SecretString":"{}"}`)), Request: r}, nil
	})}
	cfg, err := Load(t.Context(), section{"SECRET_LOCATION": "us-east-1", "SECRET_ACCESS_ID": "fixture", "SECRET_ACCESS_KEY": "test-only"})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Resources = map[string]string{"app.key": "staging"}
	c, err := Bind(Inputs{Settings: cfg, Client: h})
	if err != nil || !c.Configured() {
		t.Fatal("missing configured client")
	}
	result, err := c.ReadResource(t.Context(), "app.key")
	v, ok := result.Value, result.State == secrets.Present
	if calls != 1 || err != nil || !ok || v != "{}" {
		t.Fatalf("SDK: %d/%t/%v", calls, ok, err)
	}
	for _, c := range []Config{{}, {Region: "", KeyID: "id", KeySecret: "secret"}, {Region: "us-east-1", KeyID: "", KeySecret: "secret"}, {Region: "us-east-1", KeyID: "id", KeySecret: ""}} {
		p, err := Bind(Inputs{Settings: c, Client: h})
		if err != nil || p.Configured() {
			t.Fatal("incomplete client consulted ambient configuration")
		}
	}
}
func TestResourceBindingAndExplicitEmptySecretName(t *testing.T) {
	for _, tc := range []struct {
		input  section
		want   string
		reject bool
	}{
		{nil, "", false},
		{section{"SECRET_RESOURCE_BINDINGS": `{"selected":" x "}`}, " x ", false},
		{section{"SECRET_RESOURCE_BINDINGS": `{"selected":""}`}, "", false},
		{section{"SECRET_RESOURCE_BINDINGS": `{"selected":"a","selected":"b"}`}, "", true},
		{section{"SECRET_RESOURCE_BINDINGS": `{"selected":null}`}, "", true},
		{section{"SECRET_RESOURCE_BINDINGS": `{}{}`}, "", true},
	} {
		cfg, err := Load(t.Context(), tc.input)
		if (err != nil) != tc.reject || cfg.Resources["selected"] != tc.want {
			t.Fatal("unexpected resource binding")
		}
	}
	client := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		t.Fatal("unbound logical resource reached AWS")
		return nil, nil
	})}
	cfg := Config{Region: "us-east-1", KeyID: "fixture", KeySecret: "private"}
	for _, tc := range []struct {
		id       string
		resource secrets.Resource
	}{{"", "app.bound"}, {"bound", "other.resource"}} {
		cfg.Resources = map[string]string{"app.bound": tc.id}
		c, err := Bind(Inputs{Settings: cfg, Client: client})
		if err != nil {
			t.Fatal(err)
		}
		res, err := c.ReadResource(t.Context(), tc.resource)
		if err != nil || res.State != secrets.Unbound || res.Value != "" {
			t.Fatal("unknown resource was bound")
		}
	}
}
