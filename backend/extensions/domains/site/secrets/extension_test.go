package secrets

import (
	"context"
	"net/http"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/transport"
)

type routeRecorder struct{ routes []transport.Route }

func (r *routeRecorder) AddRoute(route transport.Route) error {
	r.routes = append(r.routes, route)
	return nil
}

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

type noopAudit struct{}

func (noopAudit) Record(context.Context, audit.Event) error { return nil }

func TestRegisterRequiresMandatoryAuditAndBindsBearerRoute(t *testing.T) {
	routes := &routeRecorder{}
	if err := Register(Inputs{Routes: routes, Guard: noopGuard{}, Responder: noopResponder{}}); err == nil {
		t.Fatal("missing audit recorder must be rejected")
	}
	if err := Register(Inputs{Routes: routes, Guard: noopGuard{}, Responder: noopResponder{}, Audit: noopAudit{}}); err != nil {
		t.Fatal(err)
	}
	if len(routes.routes) != 3 ||
		routes.routes[0].Path != "/api/v1/admin/secrets" ||
		routes.routes[1].Path != "/api/v1/admin/secrets/rotate-envelopes" ||
		routes.routes[2].Path != "/api/v1/admin/secrets/{resource}" ||
		routes.routes[0].Permission != "admin.secrets.read" ||
		routes.routes[1].Permission != "admin.secrets.write" ||
		routes.routes[2].Permission != "admin.secrets.read" {
		t.Fatalf("unexpected registered routes: %+v", routes.routes)
	}
}
