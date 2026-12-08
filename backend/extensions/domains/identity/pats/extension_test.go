package pats_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/expression"
	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats"
	"github.com/reina0721/kanri/backend/kernel/host"
	"go.yaml.in/yaml/v3"
)

type captureDescriptors struct{ items []storage.DomainDescriptor }

func (c *captureDescriptors) AddDescriptor(d storage.DomainDescriptor) error {
	c.items = append(c.items, d)
	return nil
}

type captureSchemas struct{ items []runtimecfg.SchemaSpec }

func (c *captureSchemas) AddSchema(s runtimecfg.SchemaSpec) error {
	c.items = append(c.items, s)
	return nil
}

type captureUnits struct{ items []host.Unit }

func (c *captureUnits) Add(u host.Unit) error { c.items = append(c.items, u); return nil }

type capturePATResolvers struct{ items []access.PATResolver }

func (c *capturePATResolvers) AddPATResolver(r access.PATResolver) error {
	c.items = append(c.items, r)
	return nil
}

type captureRoutes struct{ ids []string }

func (c *captureRoutes) AddRoute(r transport.Route) error { c.ids = append(c.ids, r.ID); return nil }

type captureExports struct{ items []content.ExportSource }

func (c *captureExports) AddExportSource(s content.ExportSource) error {
	c.items = append(c.items, s)
	return nil
}

type captureCleanup struct{ items []content.CleanupHook }

func (c *captureCleanup) AddCleanupHook(h content.CleanupHook) error {
	c.items = append(c.items, h)
	return nil
}

type noopGuard struct{}

func (noopGuard) Optional(func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc {
	return func(http.ResponseWriter, *http.Request) {}
}
func (noopGuard) RequireSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(http.ResponseWriter, *http.Request) {}
}
func (noopGuard) RequireActiveSession(func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(http.ResponseWriter, *http.Request) {}
}
func (noopGuard) RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(http.ResponseWriter, *http.Request) {}
}

func TestPATsExtensionRegistrationAndManifestParity(t *testing.T) {
	descs := &captureDescriptors{}
	if err := pats.RegisterSetup(pats.SetupInputs{Descriptors: descs}); err != nil || len(descs.items) != 1 || descs.items[0].OwnerID != "domains.pats" {
		t.Fatalf("RegisterSetup: %+v err=%v", descs.items, err)
	}

	schemas := &captureSchemas{}
	if err := pats.RegisterSchema(pats.SchemaInputs{Schemas: schemas}); err != nil || len(schemas.items) != 1 || schemas.items[0].Namespace != "pats" {
		t.Fatalf("RegisterSchema: %+v err=%v", schemas.items, err)
	}

	stOut, err := pats.BindStore(pats.StoreInputs{})
	if err != nil || stOut.Store == nil {
		t.Fatalf("BindStore: %+v err=%v", stOut, err)
	}

	units := &captureUnits{}
	patResolvers := &capturePATResolvers{}
	resOut, err := pats.RegisterResolver(pats.ResolverInputs{
		Units:        units,
		Store:        stOut.Store,
		PATResolvers: patResolvers,
	})
	if err != nil || resOut.Invalidator == nil || len(patResolvers.items) != 1 || len(units.items) != 1 {
		t.Fatalf("RegisterResolver: out=%+v resolvers=%d units=%d err=%v", resOut, len(patResolvers.items), len(units.items), err)
	}

	routes := &captureRoutes{}
	if err := pats.RegisterHTTP(pats.RouteInputs{
		Routes:      routes,
		Store:       stOut.Store,
		Invalidator: resOut.Invalidator,
		Guard:       noopGuard{},
	}); err != nil {
		t.Fatalf("RegisterHTTP: %v", err)
	}

	exports := &captureExports{}
	if err := pats.RegisterExport(pats.ExportInputs{Store: stOut.Store, Sources: exports}); err != nil || len(exports.items) != 1 || exports.items[0].ID != "pats" {
		t.Fatalf("RegisterExport: %+v err=%v", exports.items, err)
	}

	cleanups := &captureCleanup{}
	if err := pats.RegisterCleanup(pats.CleanupInputs{Store: stOut.Store, Invalidator: resOut.Invalidator, Hooks: cleanups}); err != nil || len(cleanups.items) != 1 || cleanups.items[0].ID != "pats" {
		t.Fatalf("RegisterCleanup: %+v err=%v", cleanups.items, err)
	}

	rawManifest, err := os.ReadFile("extension.json")
	if err != nil {
		t.Fatalf("read extension.json: %v", err)
	}
	var manifest struct {
		Units []struct {
			Contributes []struct {
				Slot string   `json:"slot"`
				IDs  []string `json:"ids"`
			} `json:"contributes"`
		} `json:"units"`
	}
	if err := json.Unmarshal(rawManifest, &manifest); err != nil {
		t.Fatalf("parse extension.json: %v", err)
	}
	var declaredRoutes []string
	for _, u := range manifest.Units {
		for _, c := range u.Contributes {
			if c.Slot == "transport.http.routes" {
				declaredRoutes = append(declaredRoutes, c.IDs...)
			}
		}
	}
	slices.Sort(routes.ids)
	slices.Sort(declaredRoutes)
	if !slices.Equal(routes.ids, declaredRoutes) {
		t.Fatalf("route mismatch between RegisterHTTP (%v) and extension.json (%v)", routes.ids, declaredRoutes)
	}

	rawOpenAPI, err := os.ReadFile("openapi.yaml")
	if err != nil {
		t.Fatalf("read openapi.yaml: %v", err)
	}
	var doc struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(rawOpenAPI, &doc); err != nil {
		t.Fatalf("parse openapi.yaml: %v", err)
	}
	var openAPIRoutes []string
	for p, methods := range doc.Paths {
		for m := range methods {
			openAPIRoutes = append(openAPIRoutes, strings.ToUpper(m)+" "+p)
		}
	}
	slices.Sort(openAPIRoutes)
	if !slices.Equal(declaredRoutes, openAPIRoutes) {
		t.Fatalf("route mismatch between extension.json (%v) and openapi.yaml (%v)", declaredRoutes, openAPIRoutes)
	}

	localeDir := filepath.Join("internal", "locales")
	for _, file := range []string{"en.json", "zh-Hans.json", "zh-Hant.json", "ja.json", "ko.json"} {
		if _, err := os.Stat(filepath.Join(localeDir, file)); err != nil {
			t.Fatalf("missing locale file %s: %v", file, err)
		}
	}
	keys, err := expression.ValidateCatalog("pats", os.DirFS(localeDir))
	if err != nil {
		t.Fatalf("ValidateCatalog(pats): %v", err)
	}
	if len(keys) == 0 {
		t.Fatal("expected non-empty pats locale catalog")
	}
}
