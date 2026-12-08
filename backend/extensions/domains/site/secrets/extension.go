// Package secrets exposes non-cookie Bearer-authenticated admin reads of allowlisted deployment secrets.
package secrets

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	secretport "github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/secrets/internal/httpapi"
	"github.com/reina0721/kanri/backend/extensions/domains/site/secrets/internal/read"
)

type Guard interface {
	RequireBearerOnly(permission string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

type Settings struct {
	LocalSigningSecretConfigured bool
}

func Load(ctx context.Context, section configport.Section) (Settings, error) {
	if err := ctx.Err(); err != nil {
		return Settings{}, err
	}
	v, ok := section.Lookup("STORAGE_SIGNING_SECRET")
	return Settings{LocalSigningSecretConfigured: ok && strings.TrimSpace(v) != ""}, nil
}

type Inputs struct {
	Settings  Settings
	Routes    transport.Routes
	Secrets   secretport.Reader
	Guard     Guard
	Responder transport.Responder
	Audit     audit.Recorder
}

func Register(in Inputs) error {
	if in.Routes == nil || in.Guard == nil || in.Responder == nil || in.Audit == nil {
		return errors.New("domains.secrets.http requires routes, bearer guard, responder, and audit recorder")
	}
	svc := read.Service{
		Reader:                       in.Secrets,
		Audit:                        in.Audit,
		LocalSigningSecretConfigured: in.Settings.LocalSigningSecretConfigured,
	}
	if err := in.Routes.AddRoute(transport.Route{
		ID:             "GET /api/v1/admin/secrets",
		Method:         http.MethodGet,
		Path:           "/api/v1/admin/secrets",
		OperationOwner: "secrets",
		OperationName:  "GET /api/v1/admin/secrets",
		Permission:     "admin.secrets.read",
		Handle:         httpapi.OverviewHandler(svc, in.Guard, in.Responder),
	}); err != nil {
		return err
	}
	return in.Routes.AddRoute(transport.Route{
		ID:             "GET /api/v1/admin/secrets/{resource}",
		Method:         http.MethodGet,
		Path:           "/api/v1/admin/secrets/{resource}",
		OperationOwner: "secrets",
		OperationName:  "GET /api/v1/admin/secrets/{resource}",
		Permission:     "admin.secrets.read",
		Handle:         httpapi.Handler(svc, in.Guard, in.Responder),
	})
}
