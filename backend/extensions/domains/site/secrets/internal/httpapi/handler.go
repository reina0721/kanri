package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/secrets/internal/locales"
	"github.com/reina0721/kanri/backend/extensions/domains/site/secrets/internal/read"
)

type Guard interface {
	RequireBearerOnly(permission string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type secretPayload struct {
	Resource string                     `json:"resource"`
	Values   map[string]json.RawMessage `json:"values"`
}

func Handler(svc read.Service, guard Guard, resp transport.Responder) http.HandlerFunc {
	return guard.RequireBearerOnly("admin.secrets.read", func(w http.ResponseWriter, r *http.Request, principal access.Principal) {
		resource := r.PathValue("resource")
		result := svc.Read(r.Context(), principal.AccountID, resource)
		switch result.Failure {
		case read.None:
			transport.ReportResult(r.Context(), transport.Succeeded)
			w.Header().Set("Cache-Control", "no-store")
			resp.OK(w, r, secretPayload{Resource: result.Resource, Values: result.Values})
		case read.InvalidResource:
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusBadRequest, "secrets.invalid_resource", nil)
		case read.NotFound:
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusNotFound, "secrets.resource_not_found", map[string]any{"resource": resource})
		case read.InvalidPayload:
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusBadGateway, "secrets.invalid_payload", nil)
		default:
			if result.Err != nil {
				transport.ReportResult(r.Context(), transport.Failure(result.Err))
			}
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusServiceUnavailable, "secrets.provider_unavailable", nil)
		}
	})
}
