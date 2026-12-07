// Package auditquery provides Bearer-only admin audit database search and
// compliance export (NDJSON / RFC 4180 CSV with formula neutralization and SHA-256 digest)
// over the durable audit.reader@1 contract.
package auditquery

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	httpapi "github.com/reina0721/kanri/backend/extensions/domains/site/auditquery/internal/http"
	"github.com/reina0721/kanri/backend/extensions/domains/site/auditquery/internal/policy"
)

type Guard = httpapi.Guard

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.auditquery.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(policy.SchemaSpec())
}

type HTTPInputs struct {
	Reader     audit.Reader
	Guard      Guard
	Responder  transport.Responder
	Audit      audit.Recorder
	RuntimeCfg runtimecfg.Reader
	Admission  admission.Policy
	Clock      clock.Source
	Routes     transport.Routes
}

func RegisterHTTP(in HTTPInputs) error {
	if in.Guard == nil || in.Responder == nil || in.Routes == nil {
		return errors.New("domains.auditquery.http requires guard, responder, and routes")
	}
	return httpapi.Handlers{
		Reader:     in.Reader,
		Guard:      in.Guard,
		Responder:  in.Responder,
		Audit:      in.Audit,
		RuntimeCfg: in.RuntimeCfg,
		Admission:  in.Admission,
		Clock:      in.Clock,
	}.Register(in.Routes)
}
