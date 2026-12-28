package accounts

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/compliance"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
	endpoint "github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/http"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/registration"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/session"
)

type Registration = api.Registration
type Proofs interface {
	VerifyEmail(context.Context, string, string, string) error
	VerifyAccount(context.Context, string, string, string, string) error
	VerifyLoginTOTP(context.Context, string, string, string) error
}
type Invitations = registration.Invitations
type Profiles = registration.Profiles

type RegistrationDependencies struct {
	Store       api.CredentialStore
	Router      datastore.Router
	Proofs      Proofs
	Invitations Invitations
	Profiles    Profiles
}

func RegisterRegistration(deps RegistrationDependencies) (Registration, error) {
	out, err := BindRegistrationSources(RegistrationInputs{
		Credentials: deps.Store, Router: deps.Router, Proofs: deps.Proofs,
		Invitations: deps.Invitations, Profiles: deps.Profiles,
	})
	return out.Registration, err
}

type RegistrationOutputs struct {
	Registration       Registration
	RegistrationPolicy api.RegistrationPolicyReader
	Provisioning       api.ProvisioningPort
}

type TeamAssigner = registration.TeamAssigner
type RoleAssigner = registration.RoleAssigner

type RegistrationInputs struct {
	Credentials  api.CredentialStore
	Router       datastore.Router
	Proofs       Proofs
	Invitations  Invitations
	Profiles     Profiles
	Audit        audit.Recorder
	Passwords    *Passwords
	Admission    admission.Policy
	Clock        clock.Source
	Random       entropy.Generator
	RuntimeCfg   runtimecfg.Reader
	TeamAssigner TeamAssigner
	RoleAssigner RoleAssigner
}

func BindRegistrationSources(in RegistrationInputs) (result RegistrationOutputs, err error) {
	reg := &registration.Accounts{
		Clock: in.Clock, Random: in.Random, Passwords: in.Passwords.accountWork(),
		Admission: in.Admission, Audit: in.Audit, Store: in.Credentials,
		Router: in.Router, Proofs: in.Proofs, Invitations: in.Invitations, Profiles: in.Profiles,
		RuntimeCfg: in.RuntimeCfg, TeamAssigner: in.TeamAssigner, RoleAssigner: in.RoleAssigner,
	}
	return RegistrationOutputs{
		Registration:       reg,
		RegistrationPolicy: reg,
		Provisioning:       reg,
	}, nil
}

type Guard = endpoint.Guard
type Cookies = endpoint.CookiePolicy
type UsernameLookup = session.UsernameLookup
type ProfileCards = session.ProfileCards
type TeamsMembership = session.TeamsMembership
type MagicLinkVerifier = session.MagicLinkVerifier
type SecurityAlerter = session.SecurityAlerter
type ActiveRegionToucher = session.ActiveRegionToucher

type HTTPDependencies struct {
	Registration Registration
	Store        api.CredentialStore
	Proofs       Proofs
	Guard        Guard
	Cookies      Cookies
	Responder    transport.Responder
}

func RegisterHTTP(routes transport.Routes, deps HTTPDependencies) error {
	return BindHTTPSources(HTTPInputs{
		Routes: routes, Registration: deps.Registration, Credentials: deps.Store,
		Proofs: deps.Proofs, Guard: deps.Guard, Cookies: deps.Cookies, Responder: deps.Responder,
	})
}

type HTTPInputs struct {
	Routes         transport.Routes
	Registration   Registration
	Credentials    api.CredentialStore
	Proofs         Proofs
	Guard          Guard
	Cookies        Cookies
	Responder      transport.Responder
	PermCheck      endpoint.PermChecker
	Audit          audit.Recorder
	Passwords      *Passwords
	Admission      admission.Policy
	Clock          clock.Source
	Random         entropy.Generator
	PeerExtractor  geoip.PeerExtractor
	GeoIP          geoip.Lookup
	SecurityAlert  SecurityAlerter
	UsernameLookup UsernameLookup
	ProfileCards   ProfileCards
	Teams          TeamsMembership
	ActiveRegion   ActiveRegionToucher
	Enqueuer       jobs.Enqueuer
	RuntimeCfg     runtimecfg.Reader
}

func BindHTTPSources(in HTTPInputs) error {
	sessions := &session.Accounts{
		Clock: in.Clock, Random: in.Random, Passwords: in.Passwords.accountWork(),
		Admission: in.Admission, Audit: in.Audit, Store: in.Credentials, Proofs: in.Proofs,
		UsernameLookup: in.UsernameLookup, ProfileCards: in.ProfileCards, Teams: in.Teams, SecurityAlert: in.SecurityAlert,
		ActiveRegion: in.ActiveRegion, Enqueuer: in.Enqueuer, RuntimeCfg: in.RuntimeCfg,
	}
	changes := &credentials.Accounts{
		Clock: in.Clock, Random: in.Random, Passwords: in.Passwords.accountWork(),
		Admission: in.Admission, Audit: in.Audit, Store: in.Credentials, Proofs: in.Proofs,
		RuntimeCfg: in.RuntimeCfg,
	}
	return endpoint.Register(in.Routes, endpoint.Actions{
		RegistrationAction: in.Registration,
		Sessions:           sessions,
		Changes:            changes,
		PermCheck:          in.PermCheck,
		PeerExtractor:      in.PeerExtractor,
		GeoIP:              in.GeoIP,
	}, in.Guard, in.Cookies, in.Responder)
}

type SecurityHTTPInputs struct {
	Routes         transport.Routes
	Compliance     compliance.SectionContributorSink
	Credentials    api.CredentialStore
	Guard          Guard
	Cookies        Cookies
	Responder      transport.Responder
	Audit          audit.Recorder
	Passwords      *Passwords
	Admission      admission.Policy
	Clock          clock.Source
	Random         entropy.Generator
	PeerExtractor  geoip.PeerExtractor
	GeoIP          geoip.Lookup
	MagicLink      MagicLinkVerifier
	SecurityAlert  SecurityAlerter
	UsernameLookup UsernameLookup
	ProfileCards   ProfileCards
	ActiveRegion   ActiveRegionToucher
	Enqueuer       jobs.Enqueuer
	RuntimeCfg     runtimecfg.Reader
	Retention      RetentionGuard
	LifecycleExec  api.LifecycleExecutor
}

func BindSecurityHTTP(in SecurityHTTPInputs) error {
	sessions := &session.Accounts{
		Clock: in.Clock, Random: in.Random, Passwords: in.Passwords.accountWork(),
		Admission: in.Admission, Audit: in.Audit, Store: in.Credentials,
		UsernameLookup: in.UsernameLookup, ProfileCards: in.ProfileCards, MagicLink: in.MagicLink,
		SecurityAlert: in.SecurityAlert, ActiveRegion: in.ActiveRegion,
		Enqueuer: in.Enqueuer, RuntimeCfg: in.RuntimeCfg,
		Retention: in.Retention, LifecycleExec: in.LifecycleExec,
	}
	if in.Compliance != nil {
		if err := in.Compliance.AddSectionContributor(compliance.SectionContributor{
			ID:      "security_posture",
			Section: "security_posture",
			Collect: sessions.CollectComplianceSecurityPosture,
		}); err != nil {
			return err
		}
	}
	return endpoint.RegisterSecurity(in.Routes, endpoint.SecurityActions{
		Operations:    sessions,
		PeerExtractor: in.PeerExtractor,
		GeoIP:         in.GeoIP,
	}, in.Guard, in.Cookies, in.Responder)
}
