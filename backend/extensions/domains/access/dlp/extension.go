// Package dlp owns end-to-end Data Loss Prevention enforcement:
// CIDR allowlists/denylists for file downloads and sync clients, step-up 2FA grants,
// and document sensitivity label governance.
package dlp

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/compliance"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
	"github.com/reina0721/kanri/backend/contracts/infra/ingestion"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/api"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/internal/httpapi"
	dmaint "github.com/reina0721/kanri/backend/extensions/domains/access/dlp/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/internal/policy"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/internal/scanner"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.dlp.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.dlp.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(policy.Schema())
}

type StoreInputs struct {
	Router     datastore.Router
	RuntimeCfg runtimecfg.Reader
	Proofs     store.StepUpTOTPVerifier
	Accounts   store.AccountDirectory
	Mailer     store.MailDelivery
	Clock      clock.Source
}

type StoreOutputs struct {
	Store       api.Store
	Evaluator   api.Evaluator
	Sensitivity api.SensitivityResolver
	StepUpGrant api.StepUpGranter
}

func BindStore(in StoreInputs) (out StoreOutputs, err error) {
	if in.Router == nil {
		return StoreOutputs{}, errors.New("domains.dlp.store requires datastore router")
	}
	st := store.New(in.Router.For(store.OwnerID), in.RuntimeCfg, in.Proofs, in.Accounts, in.Mailer, in.Clock)
	return StoreOutputs{Store: st, Evaluator: st, Sensitivity: st, StepUpGrant: st}, nil
}

type IngestionGatesInputs struct {
	Store      api.Store
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
	Gates      ingestion.GateSink
}

func RegisterIngestionGates(in IngestionGatesInputs) error {
	if in.Gates == nil {
		return nil
	}
	if err := in.Gates.AddIngestionGate(scanner.NewAntivirusGate(in.Store, in.RuntimeCfg, in.Clock)); err != nil {
		return err
	}
	return in.Gates.AddIngestionGate(scanner.NewContentDLPGate(in.Store, in.RuntimeCfg, in.Clock))
}

type HTTPInputs struct {
	Routes                 transport.Routes
	Store                  api.Store
	Quarantine             api.BlobQuarantineManager
	RuntimeCfg             runtimecfg.Reader
	Guard                  httpapi.Guard
	Responder              transport.Responder
	PeerExtractor          geoip.PeerExtractor
	Audit                  audit.Recorder
	Admission              admission.Policy
	Clock                  clock.Source
	ACLPolicy              httpapi.ACLPolicyEvaluator
	SpacesMeta             httpapi.SpacesMetadataReader
	ComplianceContributors compliance.SectionContributorSink
}

func RegisterHTTP(in HTTPInputs) error {
	if in.ComplianceContributors != nil {
		if collector, ok := in.Store.(interface {
			CollectComplianceSnapshot(context.Context, compliance.Filter) (compliance.SectionSnapshot, error)
		}); ok {
			if err := in.ComplianceContributors.AddSectionContributor(compliance.SectionContributor{
				ID:      "dlp_and_labels",
				Section: "dlp_and_labels",
				Collect: collector.CollectComplianceSnapshot,
			}); err != nil {
				return err
			}
		}
	}
	return httpapi.Handlers{
		Store:         in.Store,
		Quarantine:    in.Quarantine,
		RuntimeCfg:    in.RuntimeCfg,
		Guard:         in.Guard,
		Responder:     in.Responder,
		PeerExtractor: in.PeerExtractor,
		Audit:         in.Audit,
		Admission:     in.Admission,
		Clock:         in.Clock,
		ACLPolicy:     in.ACLPolicy,
		SpacesMeta:    in.SpacesMeta,
	}.Register(in.Routes)
}

type IndexInspectionInputs struct {
	Router datastore.Router
	Out    maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.dlp.index-inspections requires datastore router and inspection sink")
	}
	return in.Out.AddInspection(dmaint.Inspection(in.Router.For(store.OwnerID)))
}
