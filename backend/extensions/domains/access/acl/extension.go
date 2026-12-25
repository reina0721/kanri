// Package acl owns fine-grained space, folder, and file access control rules,
// inheritance barriers, implicit path traversal, permission presets, and diagnostics.
package acl

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/compliance"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/api"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/internal/httpapi"
	amaint "github.com/reina0721/kanri/backend/extensions/domains/access/acl/internal/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/access/acl/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.acl.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type StoreInputs struct {
	Units       spi.UnitSink
	Router      datastore.Router
	Teams       store.TeamsMembership
	RBACRoles   store.RBACUserRoles
	GuestScope  store.GuestScopeLookup
	RuntimeCfg  runtimecfg.Reader
	SpaceLookup any
	Cache       hotcache.Factory
	Realtime    realtime.Publisher
	Broker      realtime.Broker
	Clock       clock.Source
}

type StoreOutputs struct {
	Store           api.Store
	Evaluator       api.Evaluator
	Lifecycle       api.SpaceLifecycle
	PolicyEvaluator api.PolicyEvaluator
	RuleGranter     api.RuleGranter
}

func BindStore(in StoreInputs) (out StoreOutputs, err error) {
	if in.Router == nil {
		return StoreOutputs{}, errors.New("domains.acl.store requires datastore router")
	}
	handle := in.Router.For(store.OwnerID)
	st, err := store.NewFull(handle, in.Teams, in.RBACRoles, in.RuntimeCfg, in.SpaceLookup, in.Cache, in.Realtime, in.Broker, in.Clock)
	if err != nil {
		return StoreOutputs{}, err
	}
	if in.GuestScope != nil {
		st.SetGuestScope(in.GuestScope)
	}
	handle.OnSwitch(st.PurgeCaches)
	if in.Units != nil {
		if err := in.Units.Add(st.Unit("domains.acl.store")); err != nil {
			return StoreOutputs{}, err
		}
	}
	return StoreOutputs{Store: st, Evaluator: st, Lifecycle: st, PolicyEvaluator: st, RuleGranter: st}, nil
}

type HTTPInputs struct {
	Routes                 transport.Routes
	Store                  api.Store
	Evaluator              api.Evaluator
	NodeLookup             httpapi.NodeLookup
	PermCheck              httpapi.PlatformPermCheck
	Guard                  httpapi.Guard
	Responder              transport.Responder
	Audit                  audit.Recorder
	Admission              admission.Policy
	Clock                  clock.Source
	DLP                    httpapi.DLPEvaluator
	Events                 domainevents.Dispatcher
	Teams                  httpapi.TeamsDirectory
	Profiles               httpapi.ProfileCards
	Accounts               httpapi.AccountsDirectory
	RuntimeCfg             runtimecfg.Reader
	ComplianceContributors compliance.SectionContributorSink
}

func RegisterHTTP(in HTTPInputs) error {
	if in.ComplianceContributors != nil {
		if collector, ok := in.Store.(interface {
			CollectComplianceReview(context.Context, compliance.Filter) (compliance.SectionSnapshot, error)
		}); ok {
			if err := in.ComplianceContributors.AddSectionContributor(compliance.SectionContributor{
				ID:      "permission_review",
				Section: "permission_review",
				Collect: collector.CollectComplianceReview,
			}); err != nil {
				return err
			}
		}
	}
	return httpapi.Handlers{
		Store:      in.Store,
		Evaluator:  in.Evaluator,
		NodeLookup: in.NodeLookup,
		PermCheck:  in.PermCheck,
		Guard:      in.Guard,
		Responder:  in.Responder,
		Audit:      in.Audit,
		Admission:  in.Admission,
		Clock:      in.Clock,
		DLP:        in.DLP,
		Events:     in.Events,
		Teams:      in.Teams,
		Profiles:   in.Profiles,
		Accounts:   in.Accounts,
		RuntimeCfg: in.RuntimeCfg,
	}.Register(in.Routes)
}

type IndexInspectionInputs struct {
	Router datastore.Router
	Out    maintenance.InspectionSink
}

func RegisterIndexInspections(in IndexInspectionInputs) error {
	if in.Router == nil || in.Out == nil {
		return errors.New("domains.acl.index-inspections requires datastore router and inspection sink")
	}
	return in.Out.AddInspection(amaint.Inspection(in.Router.For(store.OwnerID)))
}

type CleanupInputs struct {
	Store api.Store
	Out   content.CleanupSink
}

func RegisterCleanup(in CleanupInputs) error {
	return in.Out.AddCleanupHook(content.CleanupHook{
		ID: "acl",
		AnonymizeAccount: func(ctx context.Context, accountID string) error {
			_, err := in.Store.RevokeDirectRulesForAccount(ctx, accountID, clock.Now(nil).UnixMilli())
			return err
		},
	})
}

type TeamCleanupInputs struct {
	Store api.Store
	Out   content.TeamCleanupSink
}

func RegisterTeamCleanup(in TeamCleanupInputs) error {
	if in.Store == nil || in.Out == nil {
		return errors.New("domains.acl.team-cleanup requires acl store and team cleanup sink")
	}
	ts, ok := in.Store.(api.TeamRuleStore)
	if !ok {
		return nil
	}
	return in.Out.AddTeamCleanupHook(content.TeamCleanupHook{
		ID: "acl",
		InspectImpact: func(ctx context.Context, teamID string) (content.TeamImpact, error) {
			cnt, err := ts.CountRulesForTeam(ctx, teamID)
			if err != nil {
				return content.TeamImpact{}, err
			}
			return content.TeamImpact{
				Domain: "acl",
				Counts: map[string]int64{
					"rules": cnt,
				},
			}, nil
		},
		PurgeTeam: func(ctx context.Context, teamID string, now int64) error {
			_, err := ts.PurgeRulesForTeam(ctx, teamID, now)
			return err
		},
	})
}
