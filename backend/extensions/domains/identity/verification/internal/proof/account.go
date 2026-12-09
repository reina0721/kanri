package proof

import (
	"context"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/fault"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	settings "github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal"
)

// FactorRepository performs the conditional writes that pair proof consumption
// with the account revision observed by the use case. Its provider owns the transaction
// whenever several records must change together.
type FactorRepository = api.FactorRepository

type Service struct {
	Audit  audit.Recorder
	Store  FactorRepository
	Limits settings.Verification
	Now    func() time.Time
}

func New(store FactorRepository, limits settings.Verification) *Service {
	return &Service{Store: store, Limits: limits.WithDefaults(), Now: time.Now}
}

func (s *Service) VerifyAccount(ctx context.Context, uuid, token, proof, purpose string) error {
	a, err := s.Store.Session(ctx, uuid, token)
	if err != nil {
		return FromStore(err)
	}
	switch a.Type {
	case "totp":
		p, err := s.CheckTOTP(ctx, uuid, "", proof, false, false)
		if err != nil {
			return err
		}
		return FromStore(s.Store.ResetTOTP(ctx, p, s.Now().UnixMilli()))
	case "email", "none", "":
		return s.emailProof(ctx, true, uuid, proof, purpose, &a)
	default:
		return invalidFactor
	}
}

func (s *Service) VerifyLoginTOTP(ctx context.Context, uuid, token, proof string) error {
	if token == "" {
		return invalidFactor
	}
	a, err := s.Store.Session(ctx, uuid, token)
	if err != nil {
		return FromStore(err)
	}
	if a.Type != "totp" {
		return invalidFactor
	}
	p, err := s.CheckTOTP(ctx, uuid, "", proof, true, true)
	if err != nil {
		return err
	}
	err = FromStore(s.Store.CompleteTOTPLogin(ctx, a, token, p, s.Now))
	if p.Recovery || p.BackupHash != "" {
		event := audit.Event{Action: audit.Define("verification.totp.recover"), Outcome: audit.Succeeded}
		if !p.Recovery {
			event.Action = audit.Define("verification.totp.backup.consume")
		}
		if err == nil {
			event.Actor = audit.UUID(uuid)
			event.Object = audit.Ref("account", uuid)
		} else {
			event.Outcome = audit.WriteFailure(err)
			if fault.Classify(err) == fault.Rejected {
				event.Outcome = audit.Denied
			}
		}
		audit.Emit(ctx, s.Audit, event)
	}
	return err
}

// VerifyStepUpTOTP verifies a live RFC 6238 TOTP code (with single-step replay protection)
// for an already-authenticated account performing a sensitive step-up action.
func (s *Service) VerifyStepUpTOTP(ctx context.Context, uuid, code string) error {
	p, err := s.CheckTOTP(ctx, uuid, "", code, false, false)
	if err != nil {
		return err
	}
	return FromStore(s.Store.ResetTOTP(ctx, p, s.Now().UnixMilli()))
}
