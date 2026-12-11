package accounts

import (
	"context"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/store"
)

type StoreSettings struct {
	SessionValidationMode string
}

func LoadStoreSettings(ctx context.Context, s config.Section) (StoreSettings, error) {
	raw, _ := s.Lookup("AUTH_SESSION_VALIDATION_MODE")
	mode := strings.ToLower(strings.TrimSpace(raw))
	switch mode {
	case "", store.ValidationModeCoherent:
		return StoreSettings{SessionValidationMode: store.ValidationModeCoherent}, ctx.Err()
	case store.ValidationModeStrictPrimary:
		return StoreSettings{SessionValidationMode: store.ValidationModeStrictPrimary}, ctx.Err()
	default:
		return StoreSettings{}, &config.FieldError{Field: "AUTH_SESSION_VALIDATION_MODE"}
	}
}

type StoreInputs struct {
	Units    spi.UnitSink
	Settings StoreSettings
	Router   datastore.Router
	Cache    hotcache.Factory
	Broker   realtime.Broker
	Clock    clock.Source
	IDPolicy interface{ NextEligible(int64) int64 }
}

type StoreOutputs struct {
	Credentials      api.CredentialStore
	Directory        api.Directory
	StatusDirectory  api.StatusDirectory
	Lifecycle        api.Lifecycle
	Restrictions     api.Restrictions
	Factors          api.Factors
	Roles            api.Roles
	SessionLock      api.SessionLock
	InvitationIssuer api.InvitationIssuer
	VanityUID        api.VanityUID
	BootstrapStatus  api.BootstrapStatusChecker
	SecuritySummary  api.SecuritySummaryProvider
}

type bootstrapStatusAdapter struct{ store *store.Store }

func (a bootstrapStatusAdapter) BootstrapStatus(ctx context.Context) (bool, error) {
	return a.store.HasAnyAccount(ctx)
}

func BindStore(in StoreInputs) (result StoreOutputs, err error) {
	var handle datastore.Handle
	if in.Router != nil {
		handle = in.Router.For(store.OwnerID)
	}
	s, err := store.NewWithOptions(handle, in.Cache, in.Clock, in.Broker, in.Settings.SessionValidationMode)
	if err != nil {
		return StoreOutputs{}, err
	}
	if handle != nil {
		handle.OnSwitch(s.PurgeCaches)
	}
	if in.IDPolicy != nil {
		s.WithJumpPolicy(in.IDPolicy)
	}
	if in.Units != nil {
		if err := in.Units.Add(s.Unit("domains.accounts.store")); err != nil {
			return StoreOutputs{}, err
		}
	}
	return StoreOutputs{
		Credentials:      s,
		Directory:        s.Directory(),
		StatusDirectory:  s.StatusDirectory(),
		SecuritySummary:  s,
		Lifecycle:        s.Lifecycle(),
		Restrictions:     s,
		Factors:          s,
		Roles:            s,
		SessionLock:      s,
		InvitationIssuer: s,
		VanityUID:        s,
		BootstrapStatus:  bootstrapStatusAdapter{store: s},
	}, nil
}
