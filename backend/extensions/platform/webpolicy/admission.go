package webpolicy

import (
	"context"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/platform/webpolicy/api"
	"github.com/reina0721/kanri/backend/extensions/platform/webpolicy/internal/ingress"
)

type AdmissionSettings = ingress.Settings

func LoadAdmission(ctx context.Context, s config.Section) (AdmissionSettings, error) {
	return ingress.Load(ctx, s)
}

type AdmissionInputs struct {
	Settings    AdmissionSettings
	Observer    telemetry.Observer
	Clock       clock.Source
	Distributed admission.DistributedStore
}

type AdmissionOutputs struct {
	Policy          admission.Policy
	RequestSource   api.RequestSource
	ClientPeer      geoip.PeerExtractor
	CookieTransport transport.CookieTransport
}

func BindAdmissionClock(in AdmissionInputs) (result AdmissionOutputs, err error) {
	p := ingress.NewWithOptions(in.Settings, in.Observer, in.Clock, in.Distributed)
	return AdmissionOutputs{
		Policy:          p,
		RequestSource:   p,
		ClientPeer:      p,
		CookieTransport: p,
	}, nil
}
