package auditquery

import (
	"net/http"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
)

type noopGuard struct{}

func (noopGuard) RequireBearerOnly(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, access.Principal{}) }
}

type noopResponder struct{}

func (noopResponder) OK(http.ResponseWriter, *http.Request, any, ...*transport.Meta)      {}
func (noopResponder) Created(http.ResponseWriter, *http.Request, any, ...*transport.Meta) {}
func (noopResponder) NoContent(http.ResponseWriter, *http.Request)                        {}
func (noopResponder) Error(http.ResponseWriter, *http.Request, transport.ErrorSpec)       {}
func (noopResponder) Decode(http.ResponseWriter, *http.Request, any) bool                 { return true }

type schemaSink struct{ specs []runtimecfg.SchemaSpec }

func (s *schemaSink) AddSchema(spec runtimecfg.SchemaSpec) error {
	s.specs = append(s.specs, spec)
	return nil
}

type routeSink struct{ ids []string }

func (r *routeSink) AddRoute(rt transport.Route) error {
	r.ids = append(r.ids, rt.ID)
	return nil
}

func TestRegisterSchemaAndHTTP(t *testing.T) {
	schemas := &schemaSink{}
	if err := RegisterSchema(SchemaInputs{Schemas: schemas}); err != nil {
		t.Fatalf("RegisterSchema failed: %v", err)
	}
	if len(schemas.specs) != 3 || schemas.specs[0].Namespace != "auditquery" || schemas.specs[1].Namespace != "audit.siem" || schemas.specs[2].Namespace != "audit.policy" {
		t.Fatalf("unexpected schemas: %+v", schemas.specs)
	}

	routes := &routeSink{}
	if err := RegisterHTTP(HTTPInputs{
		Guard:     noopGuard{},
		Responder: noopResponder{},
		Routes:    routes,
	}); err != nil {
		t.Fatalf("RegisterHTTP failed: %v", err)
	}
	if len(routes.ids) != 10 {
		t.Fatalf("expected 10 routes, got %v", routes.ids)
	}
}
