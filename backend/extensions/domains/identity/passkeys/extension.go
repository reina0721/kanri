// Package passkeys wires FIDO2 / WebAuthn Passkeys for passwordless login
// and biometric DLP Step-Up verification.
package passkeys

import (
	"context"
	"errors"
	"io"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/content"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/storage"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/passkeys/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/identity/passkeys/internal/config"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/passkeys/internal/httpapi"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/passkeys/internal/store"
)

type SetupInputs struct {
	Descriptors storage.DescriptorSink
}

func RegisterSetup(in SetupInputs) error {
	if in.Descriptors == nil {
		return errors.New("domains.passkeys.setup requires storage descriptor receiver")
	}
	return in.Descriptors.AddDescriptor(store.Descriptor())
}

type SchemaInputs struct {
	Schemas runtimecfg.SchemaSink
}

func RegisterSchema(in SchemaInputs) error {
	if in.Schemas == nil {
		return errors.New("domains.passkeys.schema requires runtimecfg schema sink")
	}
	return in.Schemas.AddSchema(cfgpkg.Schema())
}

type StoreInputs struct {
	Router     datastore.Router
	RuntimeCfg runtimecfg.Reader
}

type StoreOutputs struct {
	Store      api.Store
	PublicInfo api.PublicInfoReader
}

func BindStore(in StoreInputs) (out StoreOutputs, err error) {
	if in.Router == nil {
		return StoreOutputs{}, errors.New("domains.passkeys.store requires datastore router")
	}
	st := store.New(in.Router.For(store.OwnerID))
	h := httpapi.Handlers{Store: st, RuntimeCfg: in.RuntimeCfg}
	return StoreOutputs{
		Store:      st,
		PublicInfo: h,
	}, nil
}

type HTTPInputs struct {
	Store       api.Store
	Accounts    api.AccountsProvisioning
	StepUpGrant api.DLPStepUpGranter
	Guard       httpapi.Guard
	Cookies     httpapi.CookiePolicy
	Responder   transport.Responder
	Audit       audit.Recorder
	Clock       clock.Source
	Random      io.Reader
	RuntimeCfg  runtimecfg.Reader
	Routes      transport.Routes
}

func RegisterHTTP(in HTTPInputs) error {
	return httpapi.Handlers{
		Store:       in.Store,
		Accounts:    in.Accounts,
		StepUpGrant: in.StepUpGrant,
		Guard:       in.Guard,
		Cookies:     in.Cookies,
		Responder:   in.Responder,
		Audit:       in.Audit,
		Clock:       in.Clock,
		Random:      in.Random,
		RuntimeCfg:  in.RuntimeCfg,
	}.Register(in.Routes)
}

type CleanupInputs struct {
	Router  datastore.Router
	Cleanup content.CleanupSink
}

func RegisterCleanup(in CleanupInputs) error {
	if in.Router == nil || in.Cleanup == nil {
		return errors.New("domains.passkeys.cleanup requires datastore router and cleanup sink")
	}
	st := store.New(in.Router.For(store.OwnerID))
	clean := func(ctx context.Context, accountID string) error {
		return st.CleanupAccount(ctx, accountID)
	}
	return in.Cleanup.AddCleanupHook(content.CleanupHook{
		ID:               "passkeys",
		AnonymizeAccount: clean,
		PurgeAccount:     clean,
	})
}
