package httpapi

import (
	"encoding/json"
	"net/http"
	"time"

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

type resourceStatusDTO struct {
	Resource        string  `json:"resource"`
	Bound           bool    `json:"bound"`
	RotationEnabled bool    `json:"rotationEnabled"`
	LastRotatedAt   *string `json:"lastRotatedAt,omitempty"`
	NextRotationAt  *string `json:"nextRotationAt,omitempty"`
	LastChangedAt   *string `json:"lastChangedAt,omitempty"`
	CreatedAt       *string `json:"createdAt,omitempty"`
	VersionCount    int     `json:"versionCount"`
	CurrentVersion  string  `json:"currentVersion,omitempty"`
	Status          string  `json:"status"`
	Error           string  `json:"error,omitempty"`
}

type overviewPayload struct {
	Configured         bool                `json:"configured"`
	Provider           string              `json:"provider"`
	Resources          []resourceStatusDTO `json:"resources"`
	LocalSigningSecret struct {
		Configured bool   `json:"configured"`
		Source     string `json:"source"`
	} `json:"localSigningSecret"`
}

func fmtOptTime(t *time.Time) *string {
	if t == nil || t.IsZero() {
		return nil
	}
	s := t.UTC().Format(time.RFC3339)
	return &s
}

func OverviewHandler(svc read.Service, guard Guard, resp transport.Responder) http.HandlerFunc {
	return guard.RequireBearerOnly("admin.secrets.read", func(w http.ResponseWriter, r *http.Request, principal access.Principal) {
		ov, fail, err := svc.ListOverview(r.Context(), principal.AccountID)
		if fail != read.None {
			if err != nil {
				transport.ReportResult(r.Context(), transport.Failure(err))
			}
			transport.WriteError(resp, w, r, locales.Catalog(), http.StatusServiceUnavailable, "secrets.provider_unavailable", nil)
			return
		}
		payload := overviewPayload{
			Configured: ov.Configured,
			Provider:   ov.Provider,
			Resources:  make([]resourceStatusDTO, 0, len(ov.Resources)),
		}
		payload.LocalSigningSecret.Configured = ov.LocalSigningSecret.Configured
		payload.LocalSigningSecret.Source = ov.LocalSigningSecret.Source
		for _, item := range ov.Resources {
			payload.Resources = append(payload.Resources, resourceStatusDTO{
				Resource:        item.Resource,
				Bound:           item.Bound,
				RotationEnabled: item.RotationEnabled,
				LastRotatedAt:   fmtOptTime(item.LastRotatedAt),
				NextRotationAt:  fmtOptTime(item.NextRotationAt),
				LastChangedAt:   fmtOptTime(item.LastChangedAt),
				CreatedAt:       fmtOptTime(item.CreatedAt),
				VersionCount:    item.VersionCount,
				CurrentVersion:  item.CurrentVersion,
				Status:          item.Status,
				Error:           item.Error,
			})
		}
		transport.ReportResult(r.Context(), transport.Succeeded)
		w.Header().Set("Cache-Control", "no-store")
		resp.OK(w, r, payload)
	})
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
