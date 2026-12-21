package dlp_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/compliance"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp"
)

type stubRoutes struct{}

func (stubRoutes) AddRoute(transport.Route) error { return nil }

type stubGuard struct{}

func (stubGuard) RequireSession(fn func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { fn(w, r, access.Principal{}) }
}
func (stubGuard) RequireActiveSession(fn func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { fn(w, r, access.Principal{}) }
}
func (stubGuard) RequirePermission(_ string, fn func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { fn(w, r, access.Principal{}) }
}

type descSink struct{ items []storage.DomainDescriptor }

func (s *descSink) AddDescriptor(d storage.DomainDescriptor) error {
	s.items = append(s.items, d)
	return nil
}

type schemaSink struct{ items []runtimecfg.SchemaSpec }

func (s *schemaSink) AddSchema(spec runtimecfg.SchemaSpec) error {
	s.items = append(s.items, spec)
	return nil
}

type complianceSink struct{ items []compliance.SectionContributor }

func (s *complianceSink) AddSectionContributor(c compliance.SectionContributor) error {
	s.items = append(s.items, c)
	return nil
}

func TestDLPExtensionWiringSensitivityAndComplianceContributor(t *testing.T) {
	ds := &descSink{}
	if err := dlp.RegisterSetup(dlp.SetupInputs{Descriptors: ds}); err != nil {
		t.Fatalf("RegisterSetup: %v", err)
	}
	if len(ds.items) != 1 || len(ds.items[0].Collections) != 4 {
		t.Fatalf("unexpected descriptor: %+v", ds.items)
	}

	ss := &schemaSink{}
	if err := dlp.RegisterSchema(dlp.SchemaInputs{Schemas: ss}); err != nil {
		t.Fatalf("RegisterSchema: %v", err)
	}
	if len(ss.items) != 1 || ss.items[0].Namespace != "security.dlp" {
		t.Fatalf("unexpected schema: %+v", ss.items)
	}

	ms := memstore.New("dlp-ext")
	if err := ds.items[0].Prepare(context.Background(), ms); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	out, err := dlp.BindStore(dlp.StoreInputs{
		Router: memstore.NewRouter(ms, nil),
	})
	if err != nil {
		t.Fatalf("BindStore: %v", err)
	}
	if out.Store == nil || out.Evaluator == nil || out.Sensitivity == nil || out.StepUpGrant == nil {
		t.Fatalf("expected Store, Evaluator, Sensitivity, StepUpGrant outputs, got %+v", out)
	}
	cs := &complianceSink{}
	if err := dlp.RegisterHTTP(dlp.HTTPInputs{
		Routes:                 stubRoutes{},
		Store:                  out.Store,
		Guard:                  stubGuard{},
		ComplianceContributors: cs,
	}); err != nil {
		t.Fatalf("RegisterHTTP: %v", err)
	}
	if len(cs.items) != 1 || cs.items[0].ID != "dlp_and_labels" || cs.items[0].Section != "dlp_and_labels" {
		t.Fatalf("unexpected compliance contributors: %+v", cs.items)
	}
	snap, err := cs.items[0].Collect(t.Context(), compliance.Filter{})
	if err != nil || snap.Section != "dlp_and_labels" {
		t.Fatalf("Collect: snap=%+v err=%v", snap, err)
	}
}
