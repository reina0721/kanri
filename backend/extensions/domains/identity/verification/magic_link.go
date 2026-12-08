package verification

import (
	"context"
	"errors"
	"io"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	factorhttp "github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/http"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/magiclink"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
)

type MagicLinkStorageInputs struct {
	Router datastore.Router
}

func BindMagicLinkStorage(in MagicLinkStorageInputs) (storage api.MagicLinkStorage, err error) {
	if in.Router == nil {
		return nil, errors.New("domains.verification.magic-link-storage requires datastore router")
	}
	return store.NewMagicLinkStore(in.Router.For(store.OwnerID)), nil
}

type MagicLinkSettings = magiclink.Settings

func LoadMagicLinkSettings(ctx context.Context, section configport.Section) (MagicLinkSettings, error) {
	return magiclink.LoadSettings(ctx, section)
}

type MagicLinkInputs struct {
	Settings    MagicLinkSettings
	Storage     api.MagicLinkStorage
	Templates   *Templates
	Mailer      api.Delivery
	Responder   transport.Responder
	Routes      transport.Routes
	Admission   admission.Policy
	Clock       clock.Source
	RuntimeCfg  runtimecfg.Reader
	RandomBytes io.Reader
}

type MagicLinkOutputs struct {
	MagicLink     api.MagicLinkVerifier
	SecurityAlert api.SecurityAlerter
}

func BindMagicLink(in MagicLinkInputs) (result MagicLinkOutputs, err error) {
	if in.Storage == nil || in.Templates == nil || in.Mailer == nil {
		return MagicLinkOutputs{}, errors.New("domains.verification.magic-link requires storage, templates, and mail delivery")
	}
	svc := &magiclink.Service{
		Store:       in.Storage,
		Templates:   in.Templates,
		Mailer:      in.Mailer,
		Admission:   in.Admission,
		Clock:       in.Clock,
		Settings:    in.Settings,
		RuntimeCfg:  in.RuntimeCfg,
		RandomBytes: in.RandomBytes,
	}
	if in.Routes != nil && in.Responder != nil {
		if err := factorhttp.AddMagicLink(in.Routes, in.Responder, svc); err != nil {
			return MagicLinkOutputs{}, err
		}
	}
	return MagicLinkOutputs{
		MagicLink:     svc,
		SecurityAlert: svc,
	}, nil
}
