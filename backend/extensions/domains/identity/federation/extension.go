// Package federation wires enterprise identity federation (OIDC, SAML 2.0, LDAP/AD,
// SCIM 2.0), controlled external guests, and OAuth 2.0 service accounts.
package federation

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/federation/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/identity/federation/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/federation/internal/httpapi"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/federation/internal/store"
)

type PermissionSpec = struct {
	Code        string
	Category    string
	Description string
}

type PermissionSink interface {
	AddPermission(PermissionSpec) error
}

type ServiceTokenResolverSink interface {
	AddServiceTokenResolver(access.ServiceTokenResolver) error
}

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.federation.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type PermissionsInputs struct {
	Permissions PermissionSink
}

func RegisterPermissions(in PermissionsInputs) error {
	if in.Permissions == nil {
		return nil
	}
	for _, spec := range []PermissionSpec{
		{Code: "admin.identity.read", Category: "identity", Description: "View enterprise identity providers, SCIM tokens, guests, and OAuth 2.0 service accounts"},
		{Code: "admin.identity.write", Category: "identity", Description: "Manage enterprise identity providers, SCIM tokens, guests, and OAuth 2.0 service accounts"},
	} {
		if err := in.Permissions.AddPermission(spec); err != nil {
			return err
		}
	}
	return nil
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.federation.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(cfgpkg.Schema())
}

type StoreInputs struct {
	Router     datastore.Router
	RuntimeCfg runtimecfg.Reader
	Clock      clock.Source
	Cipher     secrets.EnvelopeCipher
}

type StoreOutputs struct {
	Store      api.Store
	PublicInfo api.PublicInfoReader
	GuestScope api.GuestScopeLookup
}

func BindStore(in StoreInputs) (out StoreOutputs, err error) {
	if in.Router == nil {
		return StoreOutputs{}, errors.New("domains.federation.store requires datastore router")
	}
	st := store.NewWithCipher(in.Router.For(store.OwnerID), in.Cipher)
	h := httpapi.Handlers{Store: st, RuntimeCfg: in.RuntimeCfg, Clock: in.Clock}
	return StoreOutputs{
		Store:      st,
		PublicInfo: h,
		GuestScope: st,
	}, nil
}

type ResolverInputs struct {
	Store                 api.Store
	RuntimeCfg            runtimecfg.Reader
	Clock                 clock.Source
	ServiceTokenResolvers ServiceTokenResolverSink
}

func RegisterResolver(in ResolverInputs) error {
	if in.Store == nil || in.ServiceTokenResolvers == nil {
		return nil
	}
	h := httpapi.Handlers{Store: in.Store, RuntimeCfg: in.RuntimeCfg, Clock: in.Clock}
	return in.ServiceTokenResolvers.AddServiceTokenResolver(h.ResolveServiceToken)
}

type HTTPInputs struct {
	Store      api.Store
	Accounts   api.AccountsProvisioning
	Teams      api.TeamsDirectorySync
	PATRevoker api.PATRevoker
	SyncWiper  api.SyncOffboardWiper
	SafeHTTP   httpapi.SafeHTTPClient
	Guard      httpapi.Guard
	Cookies    httpapi.CookiePolicy
	Responder  transport.Responder
	Audit      audit.Recorder
	Clock      clock.Source
	Random     io.Reader
	RuntimeCfg runtimecfg.Reader
	Routes     transport.Routes
}

func RegisterHTTP(in HTTPInputs) error {
	return httpapi.Handlers{
		Store:      in.Store,
		Accounts:   in.Accounts,
		Teams:      in.Teams,
		PATRevoker: in.PATRevoker,
		SyncWiper:  in.SyncWiper,
		SafeHTTP:   in.SafeHTTP,
		Guard:      in.Guard,
		Cookies:    in.Cookies,
		Responder:  in.Responder,
		Audit:      in.Audit,
		Clock:      in.Clock,
		Random:     in.Random,
		RuntimeCfg: in.RuntimeCfg,
	}.Register(in.Routes)
}

type JobsInputs struct {
	Store      api.Store
	Accounts   api.AccountsProvisioning
	Teams      api.TeamsDirectorySync
	PATRevoker api.PATRevoker
	SyncWiper  api.SyncOffboardWiper
	Audit      audit.Recorder
	Clock      clock.Source
	RuntimeCfg runtimecfg.Reader
	Handlers   jobs.HandlerSink
	Schedules  jobs.ScheduleSink
}

func RegisterJobs(in JobsInputs) error {
	h := httpapi.Handlers{
		Store:      in.Store,
		Accounts:   in.Accounts,
		Teams:      in.Teams,
		PATRevoker: in.PATRevoker,
		SyncWiper:  in.SyncWiper,
		Audit:      in.Audit,
		Clock:      in.Clock,
		RuntimeCfg: in.RuntimeCfg,
	}
	if in.Handlers != nil {
		if err := in.Handlers.AddHandler(jobs.HandlerSpec{
			ID:    "federation.guest-expiry",
			Queue: jobs.QueueGeneral,
			Kind:  "federation.guest-expiry",
			Lease: 2 * time.Minute,
			Handle: func(ctx context.Context, _ jobs.JobContext) error {
				_, err := h.RunGuestExpirySweep(ctx)
				return err
			},
		}); err != nil {
			return err
		}
		if err := in.Handlers.AddHandler(jobs.HandlerSpec{
			ID:    "federation.ldap-sync",
			Queue: jobs.QueueGeneral,
			Kind:  "federation.ldap-sync",
			Lease: 5 * time.Minute,
			Handle: func(ctx context.Context, _ jobs.JobContext) error {
				return h.RunLDAPSyncAll(ctx)
			},
		}); err != nil {
			return err
		}
	}
	if in.Schedules != nil {
		if err := in.Schedules.AddSchedule(jobs.ScheduleSpec{
			ID:       "federation.guest-expiry-sweep",
			Queue:    jobs.QueueGeneral,
			Kind:     "federation.guest-expiry",
			Interval: 15 * time.Minute,
		}); err != nil {
			return err
		}
		if err := in.Schedules.AddSchedule(jobs.ScheduleSpec{
			ID:       "federation.ldap-directory-sync",
			Queue:    jobs.QueueGeneral,
			Kind:     "federation.ldap-sync",
			Interval: time.Hour,
			IntervalProvider: func(ctx context.Context) time.Duration {
				mins := cfgpkg.Load(ctx, in.RuntimeCfg).LDAPSyncIntervalMinutes
				if mins < 5 {
					mins = 60
				}
				return time.Duration(mins) * time.Minute
			},
		}); err != nil {
			return err
		}
	}
	return nil
}

type CleanupInputs struct {
	Router  datastore.Router
	Clock   clock.Source
	Cleanup content.CleanupSink
}

func RegisterCleanup(in CleanupInputs) error {
	if in.Router == nil || in.Cleanup == nil {
		return errors.New("domains.federation.cleanup requires datastore router and cleanup sink")
	}
	st := store.New(in.Router.For(store.OwnerID))
	revoke := func(ctx context.Context, accountID string) error {
		return st.RevokeAccountGuests(ctx, accountID, clock.Now(in.Clock).UnixMilli())
	}
	return in.Cleanup.AddCleanupHook(content.CleanupHook{
		ID:               "federation",
		OnSoftDelete:     revoke,
		AnonymizeAccount: revoke,
		PurgeAccount: func(ctx context.Context, accountID string) error {
			return st.PurgeAccountGuests(ctx, accountID)
		},
	})
}
