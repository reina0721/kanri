package email

import (
	"context"
	"strings"
	"time"

	gonanoid "github.com/matoous/go-nanoid/v2"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/contracts/infra/fault"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/action"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/proof"
)

type Repository = api.EmailRepository
type DeliveryRepository = api.DeliveryRepository

type Templates interface {
	RenderMail(accepted []string, scenario, code string, ttl time.Duration) (api.Email, error)
}

type Sender struct {
	Random     entropy.Generator
	Admission  admission.Policy
	Challenges Repository
	Deliveries DeliveryRepository
	*proof.Service
	Templates Templates
	Mailer    api.Delivery
}

// purposeScenario maps strictly validated server-side verification purposes to template scenarios.
// Clients cannot inject arbitrary template names.
func purposeScenario(purpose string, bound bool) (canonicalPurpose string, scenario string, ok bool) {
	switch purpose {
	case "registration":
		if bound {
			return "", "", false
		}
		return "registration", "SendRegistrationVerificationCode", true
	case "login":
		if bound {
			return "", "", false
		}
		return "login", "SendLoginVerificationCode", true
	case "update-email", "change-email":
		return "update-email", "SendChangeEmailVerificationCode", true
	case "update-password", "change-password":
		if !bound {
			return "", "", false
		}
		return "update-password", "SendChangePasswordVerificationCode", true
	case "forgot-password", "reset-password":
		if bound {
			return "", "", false
		}
		return "forgot-password", "SendResetPasswordVerificationCode", true
	case "delete-email-2fa", "disable-email-2fa":
		if !bound {
			return "", "", false
		}
		return "delete-email-2fa", "SendDisableUserEmail2FAVerificationCode", true
	case "step-up":
		if !bound {
			return "", "", false
		}
		return "step-up", "SendGeneral2FAEmailVerificationCode", true
	case "general":
		if bound {
			return "general", "SendGeneral2FAEmailVerificationCode", true
		}
		return "general", "SendGeneralEmailVerificationCode", true
	default:
		return "", "", false
	}
}

func (s *Sender) SendCode(ctx context.Context, in action.Input, bound bool) (resp action.Delivery) {
	outcome := fault.Rejected
	var cause error
	defer func() { resp.Disposition, resp.Cause = outcome, cause }()
	owner := strings.ToLower(in.Email)
	to := in.Email
	limits := s.Limits.Email
	if bound {
		limits = s.Limits.FactorEmail
	}
	resp.CooldownSeconds = int(limits.Cooldown / time.Second)
	resp.TTLSeconds = int(limits.TTL / time.Second)
	resp.Code = action.InvalidSend
	canonicalPurpose, scenario, validPurpose := purposeScenario(in.Purpose, bound)
	if !validPurpose || (!bound && !s.Challenges.ValidEmail(in.Email)) {
		return resp
	}
	var subject admission.Subject
	if bound || in.UUID != "" {
		a, err := s.Challenges.Session(ctx, in.UUID, in.Token)
		if err != nil {
			if bound {
				cause = proof.FromStore(err)
				outcome = fault.Classify(cause)
				resp.Code = action.MailSessionFailed
				return resp
			}
		} else {
			if s.Admission != nil {
				subject = admission.VerifiedUUID(a.UUID)
			}
			if bound {
				if a.Type == "totp" {
					resp.Code = action.OtherFactor
					return resp
				}
				if a.Email == "" || a.Type == "" {
					resp.Code = action.MailAccountIncomplete
					return resp
				}
				owner, to = a.UUID, a.Email
			}
		}
	}
	if !admission.AllowOrigin(ctx, s.Admission, admission.Mail) {
		resp.Code = action.SendOriginDenied
		return resp
	}
	release, allowed, retryAfter := admission.BeginWithRetry(ctx, s.Admission, admission.Mail, subject)
	if !allowed {
		resp.Code = action.SendBusy
		resp.RetryAfterSeconds = retryAfter
		return resp
	}
	defer release()
	random := s.Random
	if random == nil {
		random = entropy.GenerateFunc(gonanoid.Generate)
	}
	code, err := random.Generate("0123456789", 6)
	if err != nil {
		cause = err
		outcome = fault.Classify(cause)
		resp.Code = action.CodeGenerationFailed
		return resp
	}
	mail, err := s.Templates.RenderMail(in.Locales, scenario, code, limits.TTL)
	if err != nil {
		cause = err
		outcome = fault.Classify(cause)
		resp.Code = action.TemplateFailed
		return resp
	}
	if s.Mailer == nil {
		outcome = fault.Dependency
		resp.Code = action.MailerMissing
		return resp
	}
	reservation := api.EmailReservationInput{Bound: bound, Owner: owner, Email: in.Email, Purpose: canonicalPurpose, Actor: in.UUID, Code: code}
	receipt, err := s.reserve(ctx, reservation, func(previous api.EmailChallenge, now time.Time) (int, int, bool) {
		resp.Cooling, resp.MaxSends, resp.MaxAttempts = false, false, false
		sends, attempts := sendCounts(previous, now, limits, &resp)
		return sends, attempts, !resp.Cooling && !resp.MaxSends && !resp.MaxAttempts
	})
	switch {
	case err != nil:
		cause = proof.FromStore(err)
		outcome = fault.Classify(cause)
		resp.Code = action.ReservationFailed
	case resp.MaxAttempts:
		resp.Code = action.AttemptsExceeded
	case resp.MaxSends:
		resp.Code = action.SendsExceeded
	case resp.Cooling:
		resp.Code = action.Cooldown
	case receipt == nil || receipt.Restore == nil || (s.Deliveries != nil && (receipt.Finish == nil || receipt.Resolve == nil)):
		outcome = fault.Dependency
		resp.Code = action.InvalidReservation
	default:
		sendErr, restoreErr := s.deliver(ctx, to, mail, receipt)
		if sendErr != nil {
			cause = sendErr
			outcome = fault.Classify(cause)
			resp.Code = action.DeliveryFailed
			if restoreErr != nil {
				cause = restoreErr
				outcome = fault.Classify(cause)
				resp.Code = action.RestoreFailed
			}
			return resp
		}
		outcome = fault.NoFailure
		resp.Code = action.Sent
	}
	return resp
}
