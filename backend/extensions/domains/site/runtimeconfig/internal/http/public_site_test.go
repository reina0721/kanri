package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/api"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/internal/schemas"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/internal/store"
)

type testSiteMail struct {
	ready bool
	err   error
}

func (m testSiteMail) Ready(context.Context) (bool, error) { return m.ready, m.err }
func (testSiteMail) Deliver(context.Context, MailMessage) (MailReceipt, error) {
	panic("site configuration must not send email")
}

func testSiteSchemas(t *testing.T) *schemas.Schemas {
	t.Helper()
	registry := schemas.NewSchemas()
	for ns, fields := range map[string]map[string]any{
		"security.login":   {"passwordMinLength": 8, "passwordRequireLowercase": false, "requireMfaForAllUsers": false, "allowMagicLinkLogin": true},
		"storage.quotas":   {"globalMaxFileBytes": int64(2 << 30)},
		"pats":             {"enabled": true, "maxTokensPerUser": 20, "maxExpiryDays": 365},
		"preview.renderer": {"enabled": true, "watermarkEnabled": true, "watermarkOpacity": 0.25, "watermarkRotation": -35, "watermarkFontSize": 28, "maxPages": 200},
		"realtime.gateway": {"heartbeatSeconds": 25},
		"library.collab":   {"locksEnabled": true, "collabEnabled": true},
		"collab.comments":  {"enabled": true}, "search.engine": {"enabled": true}, "library.approvals": {"enabled": true}, "notifications": {"inAppEnabled": true},
	} {
		spec := runtimecfg.SchemaSpec{Namespace: ns}
		for key, val := range fields {
			field := runtimecfg.FieldSpec{Key: key, Default: val, Type: runtimecfg.TypeInt}
			switch val.(type) {
			case bool:
				field.Type = runtimecfg.TypeBool
			case float64:
				field.Type = runtimecfg.TypeFloat
			}
			spec.Fields = append(spec.Fields, field)
		}
		if err := registry.AddSchema(spec); err != nil {
			t.Fatal(err)
		}
	}
	return registry
}

type unreadableSitePolicy struct {
	api.Store
}

func (s unreadableSitePolicy) GetNamespace(ctx context.Context, ns string) (api.NamespaceRecord, bool, error) {
	if ns == "security.login" {
		return api.NamespaceRecord{}, false, errors.New("login policy unavailable")
	}
	return s.Store.GetNamespace(ctx, ns)
}

func TestPublicSiteConfigRejectsUnreadablePolicy(t *testing.T) {
	svc, err := store.NewService(store.Options{Backend: newTestMemBackend()})
	if err != nil {
		t.Fatal(err)
	}
	h := Handlers{Store: unreadableSitePolicy{Store: svc}, Schemas: testSiteSchemas(t), Responder: fakeResponder{}}
	r := httptest.NewRequest("GET", "/api/v1/site/config", nil)
	w := httptest.NewRecorder()
	h.getSiteConfig(w, r, nil)
	if w.Code != 503 || w.Header().Get("Cache-Control") == "public, max-age=30" {
		t.Fatalf("unexpected policy failure response: status=%d cache=%q", w.Code, w.Header().Get("Cache-Control"))
	}
}

func TestPublicSiteConfigContract(t *testing.T) {
	mem := newTestMemBackend()
	for ns, values := range map[string]map[string]any{
		"site.branding":    {"siteName": "Example Library", "siteTagline": "Research together", "logoUrl": "/logo.png", "faviconUrl": "/favicon.ico", "supportEmail": "help@example.test", "publicBaseUrl": "https://library.example.test", "defaultLocale": "ja", "customFooterText": "Library Services", "announcementEnabled": true, "announcementText": "Reading room open"},
		"site.portal":      {"uploadConcurrency": 5, "allowPublicShares": false, "consoleUrl": "/console", "realtimeBaseUrl": "/events"},
		"security.login":   {"allowMagicLinkLogin": true, "passwordMinLength": 13, "passwordRequireLowercase": true, "requireMfaForAllUsers": true},
		"storage.quotas":   {"globalMaxFileBytes": 46137344},
		"pats":             {"maxTokensPerUser": 3, "maxExpiryDays": 17},
		"preview.renderer": {"maxPages": 47, "watermarkRotation": 0},
		"realtime.gateway": {"heartbeatSeconds": 39},
		"library.collab":   {"locksEnabled": false},
		"notifications":    {"inAppEnabled": false},
		"mail.delivery":    {"password": "private", "host": "private.example.test"},
	} {
		mem.namespaces[ns] = api.NamespaceRecord{Namespace: ns, Version: 1, Values: values}
	}
	svc, err := store.NewService(store.Options{Backend: mem})
	if err != nil {
		t.Fatal(err)
	}
	h := Handlers{Store: svc, Schemas: testSiteSchemas(t), Responder: fakeResponder{}, Mail: testSiteMail{ready: true}}
	render := func() []byte {
		r := httptest.NewRequest("GET", "/api/v1/site/config", nil)
		w := httptest.NewRecorder()
		h.getSiteConfig(w, r, nil)
		if w.Code != 200 {
			t.Fatalf("unexpected HTTP %d: %s", w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	body := render()
	expected, err := os.ReadFile("../../testdata/public-site-config.json")
	if err != nil {
		t.Fatal(err)
	}
	var want, got any
	if err := json.Unmarshal(expected, &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("public contract differs from shared fixture: %s", body)
	}
	for _, test := range []struct {
		name string
		mail MailSender
	}{{"no adapter", nil}, {"disabled", testSiteMail{}}, {"failed readiness", testSiteMail{ready: true, err: errors.New("unavailable")}}} {
		t.Run(test.name, func(t *testing.T) {
			h.Mail = test.mail
			var res struct{ Data siteConfigDTO }
			if err := json.Unmarshal(render(), &res); err != nil {
				t.Fatal(err)
			}
			if res.Data.Auth.MailDeliveryEnabled || res.Data.Auth.AllowMagicLinkLogin {
				t.Fatal("mail-dependent login offered without delivery")
			}
		})
	}
	h.Mail = testSiteMail{ready: true}
	_, err = svc.PutNamespace(t.Context(), "security.login", map[string]any{"allowMagicLinkLogin": false}, "admin", "Disable email sign-in")
	if err != nil {
		t.Fatal(err)
	}
	var res struct{ Data siteConfigDTO }
	if err := json.Unmarshal(render(), &res); err != nil {
		t.Fatal(err)
	}
	if !res.Data.Auth.MailDeliveryEnabled || res.Data.Auth.AllowMagicLinkLogin {
		t.Fatal("mail delivery readiness must preserve the separate login policy")
	}

	h.Schemas = schemas.NewSchemas()
	if err := json.Unmarshal(render(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Data.Auth.AllowMagicLinkLogin || res.Data.Features != (siteFeaturesPolicyDTO{}) || res.Data.PATs.Enabled || res.Data.Preview.Enabled {
		t.Fatalf("a missing extension was advertised: %+v", res.Data)
	}

}
