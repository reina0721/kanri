package devices

import "github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"

type proofs struct {
	api.Codes
	api.FactorStates
}

func NewProofs(devices *Actions) api.Proofs {
	return &proofs{Codes: devices.Service, FactorStates: devices}
}
