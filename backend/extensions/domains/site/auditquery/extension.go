// Package auditquery provides Bearer-only admin audit database search,
// compliance export (NDJSON / JSON / RFC 4180 CSV with SHA-256 digest),
// cryptographic hash-chain verification, and decoupled SIEM forwarding.
package auditquery

import (
	"errors"
	"log/slog"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	secretport "github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/contracts/transport"
	httpapi "github.com/reina0721/kanri/backend/extensions/domains/site/auditquery/internal/http"
	"github.com/reina0721/kanri/backend/extensions/domains/site/auditquery/internal/http/outbound"
	"github.com/reina0721/kanri/backend/extensions/domains/site/auditquery/internal/policy"
	"github.com/reina0721/kanri/backend/extensions/domains/site/auditquery/internal/siem"
)

type Guard = httpapi.Guard
type SIEMForwarder = siem.Forwarder

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.auditquery.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(siem.Descriptor())
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.auditquery.schema requires runtimecfg schema sink")
	}
	if err := in.Schemas.AddSchema(policy.SchemaSpec()); err != nil {
		return err
	}
	if err := in.Schemas.AddSchema(policy.SIEMSchemaSpec()); err != nil {
		return err
	}
	return in.Schemas.AddSchema(policy.ActivityPolicySchemaSpec())
}

type SIEMInputs struct {
	Units      spi.UnitSink
	Router     datastore.Router
	Reader     audit.Reader
	Objects    objectstore.Router
	SafeHTTP   outbound.SafeHTTPClient
	Cipher     secretport.EnvelopeCipher
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
	Logger     *slog.Logger
}

func BindSIEM(in SIEMInputs) (out *SIEMForwarder, err error) {
	if in.Router == nil {
		return nil, errors.New("domains.auditquery.siem requires datastore router")
	}
	var sender siem.WebhookSender
	if in.SafeHTTP != nil {
		sender = outbound.Sender{Client: in.SafeHTTP}
	}
	fwd := siem.NewForwarder(siem.Deps{
		Handle:     in.Router.For(siem.OwnerID),
		Reader:     in.Reader,
		Objects:    in.Objects,
		Webhook:    sender,
		Cipher:     in.Cipher,
		RuntimeCfg: in.RuntimeCfg,
		Clock:      in.Clock,
		Logger:     in.Logger,
	})
	if in.Units != nil {
		if err := in.Units.Add(fwd.Unit("domains.auditquery.siem")); err != nil {
			return nil, err
		}
	}
	return fwd, nil
}

type HTTPInputs struct {
	Reader     audit.Reader
	SIEM       *SIEMForwarder
	Guard      Guard
	Responder  transport.Responder
	Audit      audit.Recorder
	RuntimeCfg runtimecfg.Reader
	Admission  admission.Policy
	Clock      clock.Source
	Routes     transport.Routes
	Rotators   secretport.EnvelopeRotatorSink
}

func RegisterHTTP(in HTTPInputs) error {
	if in.Guard == nil || in.Responder == nil || in.Routes == nil {
		return errors.New("domains.auditquery.http requires guard, responder, and routes")
	}
	if in.Rotators != nil && in.SIEM != nil {
		if err := in.Rotators.AddRotator(in.SIEM.Rotator()); err != nil {
			return err
		}
	}
	return httpapi.Handlers{
		Reader:     in.Reader,
		SIEM:       in.SIEM,
		Guard:      in.Guard,
		Responder:  in.Responder,
		Audit:      in.Audit,
		RuntimeCfg: in.RuntimeCfg,
		Admission:  in.Admission,
		Clock:      in.Clock,
	}.Register(in.Routes)
}
