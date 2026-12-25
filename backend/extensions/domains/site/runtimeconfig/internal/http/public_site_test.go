package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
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
		"security.login":   {"passwordMinLength": 8, "passwordRequireLowercase": false, "requireMfaForAllUsers": false, "allowMagicLinkLogin": true, "allowSelfPasswordReset": true},
		"storage.quotas":   {"globalMaxFileBytes": int64(2 << 30)},
		"pats":             {"enabled": true, "maxTokensPerUser": 20, "maxExpiryDays": 365},
		"preview.renderer": {"enabled": true, "watermarkEnabled": true, "watermarkOpacity": 0.25, "watermarkRotation": -35, "watermarkFontSize": 28, "maxPages": 200, "pollTimeoutSeconds": 120, "zipPreviewMaxMb": 50, "csvPreviewMaxRows": 500},
		"realtime.gateway": {"heartbeatSeconds": 25},
		"collab.engine":    {"enabled": true},
		"library.collab":   {"locksEnabled": true},
		"library.spaces":   {"batchMaxItems": 200},
		"security.dlp":     {"stepUpTtlMinutes": 15},
		"push.delivery":    {"vapidPublicKey": ""},
		"sync.clients":     {"allowMobileOfflineCache": true},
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
			case string:
				field.Type = runtimecfg.TypeString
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

type countedSiteStore struct {
	datastore.Store
	reads        int
	primaryReads int
}

func (s *countedSiteStore) Collection(name string) datastore.Collection {
	return countedSettings{s.Store.Collection(name), s}
}

type countedSettings struct {
	datastore.Collection
	store *countedSiteStore
}

func (c countedSettings) Find(ctx context.Context, filter datastore.Filter, opts ...datastore.FindOption) (datastore.Cursor, error) {
	c.store.reads++
	var options datastore.FindOptions
	for _, apply := range opts {
		apply(&options)
	}
	if options.PrimaryRead {
		c.store.primaryReads++
	}
	return c.Collection.Find(ctx, filter, opts...)
}

func (c countedSettings) FindOne(ctx context.Context, filter datastore.Filter, out any, opts ...datastore.FindOneOption) (bool, error) {
	c.store.reads++
	return c.Collection.FindOne(ctx, filter, out, opts...)
}

func TestSiteProjectionReadsOnlyPublicNamespacesInOnePrimaryQuery(t *testing.T) {
	ctx := t.Context()
	st := &countedSiteStore{Store: memstore.New("config")}
	service, err := store.NewService(store.Options{Backend: store.NewDatastoreBackend(memstore.NewRouter(st, nil).For("runtimeconfig"))})
	if err != nil {
		t.Fatal(err)
	}
	for ns, raw := range map[string]string{"site.branding": `{"siteName":"First"}`, "mail.delivery": "malformed private record"} {
		if err := st.Collection(store.SettingsCollection).Insert(ctx, map[string]any{"namespace": ns, "version": 1, "rawJson": raw}); err != nil {
			t.Fatal(err)
		}
	}
	h := Handlers{Store: service, Schemas: testSiteSchemas(t), Responder: fakeResponder{}}
	render := func(name string) {
		t.Helper()
		st.reads, st.primaryReads = 0, 0
		w := httptest.NewRecorder()
		h.getSiteConfig(w, httptest.NewRequest("GET", "/api/v1/site/config", nil), nil)
		var got struct{ Data siteConfigDTO }
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if w.Code != 200 || got.Data.SiteName != name || st.reads != 1 || st.primaryReads != 1 {
			t.Fatalf("site config: HTTP %d, name %q, reads %d, primary reads %d", w.Code, got.Data.SiteName, st.reads, st.primaryReads)
		}
	}
	render("First")
	if _, err := st.Collection(store.SettingsCollection).UpdateOne(ctx, datastore.Eq("namespace", "site.branding"),
		datastore.NewUpdate().Set("rawJson", `{"siteName":"Second"}`)); err != nil {
		t.Fatal(err)
	}
	render("Second")
}

func (s unreadableSitePolicy) GetNamespace(ctx context.Context, namespace string) (api.NamespaceRecord, bool, error) {
	if namespace == "security.login" {
		return api.NamespaceRecord{}, false, errors.New("login policy unavailable")
	}
	return s.Store.GetNamespace(ctx, namespace)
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
	h.Store = struct{ api.Store }{svc}
	if err := json.Unmarshal(render(), &got); err != nil || !reflect.DeepEqual(want, got) {
		t.Fatalf("single-namespace store differs from shared fixture: %v", err)
	}
	h.Store = svc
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
	if res.Data.Auth.AllowMagicLinkLogin || res.Data.Features != (siteFeaturesPolicyDTO{}) || res.Data.PATs.Enabled || res.Data.Preview.Enabled || res.Data.Sync.DesktopSyncEnabled {
		t.Fatalf("a missing extension was advertised: %+v", res.Data)
	}

}

func TestSiteConfigDecouplesCollabEngineFromLibraryLocks(t *testing.T) {
	renderFeatures := func(t *testing.T, reg *schemas.Schemas, stored map[string]map[string]any) siteFeaturesPolicyDTO {
		t.Helper()
		mem := newTestMemBackend()
		for ns, values := range stored {
			mem.namespaces[ns] = api.NamespaceRecord{Namespace: ns, Version: 1, Values: values}
		}
		svc, err := store.NewService(store.Options{Backend: mem})
		if err != nil {
			t.Fatal(err)
		}
		h := Handlers{Store: svc, Schemas: reg, Responder: fakeResponder{}}
		w := httptest.NewRecorder()
		h.getSiteConfig(w, httptest.NewRequest("GET", "/api/v1/site/config", nil), nil)
		if w.Code != 200 {
			t.Fatalf("unexpected HTTP %d: %s", w.Code, w.Body.String())
		}
		var env struct{ Data siteConfigDTO }
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		return env.Data.Features
	}

	mustSchemas := func(t *testing.T, specs ...runtimecfg.SchemaSpec) *schemas.Schemas {
		t.Helper()
		reg := schemas.NewSchemas()
		for _, spec := range specs {
			if err := reg.AddSchema(spec); err != nil {
				t.Fatal(err)
			}
		}
		return reg
	}

	t.Run("collab.engine enabled is authoritative and unaffected by stale library.collab fields", func(t *testing.T) {
		reg := mustSchemas(t,
			runtimecfg.SchemaSpec{
				Namespace: "collab.engine",
				Owner:     "domains.collab",
				Fields:    []runtimecfg.FieldSpec{{Key: "enabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true}},
			},
			runtimecfg.SchemaSpec{
				Namespace: "library.collab",
				Owner:     "domains.locks",
				Fields:    []runtimecfg.FieldSpec{{Key: "locksEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true}},
			},
		)

		gotDefault := renderFeatures(t, reg, nil)
		if !gotDefault.LocksEnabled || !gotDefault.CollabEnabled {
			t.Fatalf("expected both locks and collab enabled by default, got %+v", gotDefault)
		}

		// Disabling collab.engine must turn features.collabEnabled off even if a legacy DB row still has library.collab.collabEnabled=true.
		gotCollabDisabled := renderFeatures(t, reg, map[string]map[string]any{
			"collab.engine":  {"enabled": false},
			"library.collab": {"locksEnabled": true, "collabEnabled": true},
		})
		if !gotCollabDisabled.LocksEnabled || gotCollabDisabled.CollabEnabled {
			t.Fatalf("expected locksEnabled=true and collabEnabled=false when collab.engine is disabled, got %+v", gotCollabDisabled)
		}
	})

	t.Run("missing collab.engine is never advertised by legacy library.collab.collabEnabled", func(t *testing.T) {
		reg := mustSchemas(t,
			runtimecfg.SchemaSpec{
				Namespace: "library.collab",
				Owner:     "domains.locks",
				Fields: []runtimecfg.FieldSpec{
					{Key: "locksEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
					{Key: "collabEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
				},
			},
		)

		got := renderFeatures(t, reg, map[string]map[string]any{
			"library.collab": {"locksEnabled": true, "collabEnabled": true},
		})
		if !got.LocksEnabled || got.CollabEnabled {
			t.Fatalf("expected locksEnabled=true and collabEnabled=false when collab.engine is unregistered, got %+v", got)
		}
	})

	t.Run("collab.engine operates independently when locks extension is absent", func(t *testing.T) {
		reg := mustSchemas(t,
			runtimecfg.SchemaSpec{
				Namespace: "collab.engine",
				Owner:     "domains.collab",
				Fields:    []runtimecfg.FieldSpec{{Key: "enabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true}},
			},
		)

		got := renderFeatures(t, reg, nil)
		if got.LocksEnabled || !got.CollabEnabled {
			t.Fatalf("expected locksEnabled=false and collabEnabled=true without locks schema, got %+v", got)
		}
	})

	t.Run("library.locks namespace is supported with locksEnabled or enabled and takes precedence over library.collab", func(t *testing.T) {
		regLocksEnabledKey := mustSchemas(t,
			runtimecfg.SchemaSpec{
				Namespace: "library.locks",
				Owner:     "domains.locks",
				Fields:    []runtimecfg.FieldSpec{{Key: "locksEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true}},
			},
			runtimecfg.SchemaSpec{
				Namespace: "collab.engine",
				Owner:     "domains.collab",
				Fields:    []runtimecfg.FieldSpec{{Key: "enabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true}},
			},
		)
		if got := renderFeatures(t, regLocksEnabledKey, nil); !got.LocksEnabled || !got.CollabEnabled {
			t.Fatalf("expected library.locks.locksEnabled default true, got %+v", got)
		}
		if got := renderFeatures(t, regLocksEnabledKey, map[string]map[string]any{"library.locks": {"locksEnabled": false}}); got.LocksEnabled || !got.CollabEnabled {
			t.Fatalf("expected library.locks.locksEnabled=false respected, got %+v", got)
		}

		regEnabledKey := mustSchemas(t,
			runtimecfg.SchemaSpec{
				Namespace: "library.locks",
				Owner:     "domains.locks",
				Fields:    []runtimecfg.FieldSpec{{Key: "enabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true}},
			},
			runtimecfg.SchemaSpec{
				Namespace: "library.collab",
				Owner:     "domains.locks",
				Fields:    []runtimecfg.FieldSpec{{Key: "locksEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true}},
			},
		)
		if got := renderFeatures(t, regEnabledKey, map[string]map[string]any{
			"library.locks":  {"enabled": false},
			"library.collab": {"locksEnabled": true},
		}); got.LocksEnabled {
			t.Fatalf("expected library.locks to take precedence over library.collab, got %+v", got)
		}
	})
}
