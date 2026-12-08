package devices

import (
	"context"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
)

type proofs struct {
	api.Codes
	api.FactorStates
	stepUp func(context.Context, string, string) error
}

func (p *proofs) VerifyStepUpTOTP(ctx context.Context, uuid, code string) error {
	return p.stepUp(ctx, uuid, code)
}

func NewProofs(devices *Actions) api.Proofs {
	return &proofs{
		Codes:        devices.Service,
		FactorStates: devices,
		stepUp:       devices.Service.VerifyStepUpTOTP,
	}
}
