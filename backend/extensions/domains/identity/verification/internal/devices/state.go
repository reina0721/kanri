package devices

import (
	"context"
	"io"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/proof"
)

type AccountPasswords interface {
	Compare(context.Context, string, string) error
}

type SuperAdminRoles interface {
	IsBuiltinSuperAdmin(context.Context, string) (bool, error)
}

type Actions struct {
	MailReadiness api.Readiness
	AdminRoles    SuperAdminRoles
	Random        entropy.Generator
	Bytes         io.Reader
	Passwords     AccountPasswords
	Admission     admission.Policy
	*proof.Service
	Devices Repository
}
type Repository = api.DeviceRepository

func (s *Actions) StateByEmail(ctx context.Context, email string) api.FactorState {
	if email == "" {
		return api.FactorState{Condition: api.FactorEmailRequired}
	}
	a, err := s.Devices.AccountByEmail(ctx, strings.ToLower(email))
	if err != nil || a.UUID == "" {
		return api.FactorState{Condition: api.FactorAccountUnavailable, Cause: proof.FromStore(err)}
	}
	return s.factorState(ctx, a)
}

func (s *Actions) StateBySession(ctx context.Context, uuid, token string) api.FactorState {
	a, err := s.Devices.Session(ctx, uuid, token)
	if err != nil || a.UUID == "" {
		return api.FactorState{Condition: api.FactorSessionUnavailable, Cause: proof.FromStore(err)}
	}
	return s.factorState(ctx, a)
}

func (s *Actions) factorState(ctx context.Context, a api.FactorAccount) api.FactorState {
	switch a.Type {
	case "totp":
		device, err := s.Devices.EnabledTOTP(ctx, a.UUID)
		if err != nil {
			// A promised device missing from storage is an inconsistent account.
			return api.FactorState{Condition: api.FactorDeviceUnavailable, Cause: err}
		}
		return api.FactorState{Condition: api.FactorTOTPEnabled, Created: &device.Created}
	case "email":
		return api.FactorState{Condition: api.FactorEmailEnabled}
	default:
		return api.FactorState{Condition: api.FactorDisabled}
	}
}
