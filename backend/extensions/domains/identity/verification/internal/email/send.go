package email

import (
	"context"
	"errors"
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
	Passwords interface {
		Compare(context.Context, string, string) error
	}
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

func (s *Sender) SendCode(ctx context.Context, in action.Input, bound bool) action.Delivery {
	return s.sendCode(ctx, in, bound, false)
}

// PrepareEnrollment requires a password before reserving a code for the account's current mailbox.
func (s *Sender) PrepareEnrollment(ctx context.Context, in action.Input) action.Delivery {
	return s.sendCode(ctx, in, true, true)
}

func (s *Sender) sendCode(ctx context.Context, in action.Input, bound, enrollment bool) (resp action.Delivery) {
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
	if enrollment {
		canonicalPurpose, scenario, validPurpose = "enable-email-2fa", "SendEnableUserEmail2FAVerificationCode", true
	}
	if !validPurpose || (!bound && !s.Challenges.ValidEmail(in.Email)) {
		return resp
	}
	var accountID string
	var revision int64
	if canonicalPurpose == "login" {
		a, err := s.Challenges.AccountByEmail(ctx, owner)
		if err != nil && fault.Classify(proof.FromStore(err)) != fault.Rejected {
			cause = err
			outcome = fault.Classify(err)
			resp.Code = action.MailSessionFailed
			return resp
		}
		// Keep the send response independent of whether this address has an email factor.
		if err == nil {
			accountID, revision = a.UUID, a.Revision
		}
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
				accountID, revision = a.UUID, a.Revision
				if enrollment {
					if status, delay, err := s.authorizeEnrollment(ctx, a, in.Password); status != action.Sent {
						cause, resp.Code, resp.RetryAfterSeconds = err, status, delay
						if err != nil {
							outcome = fault.Classify(err)
						} else if status == action.MailNotConfigured {
							outcome = fault.Dependency
						}
						return resp
					}
					in.Email = a.EmailLower
				}
				if a.Type == "totp" {
					resp.Code = action.OtherFactor
					return resp
				}
				if a.Email == "" || (!enrollment && a.Type == "") {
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
	reservation := api.EmailReservationInput{AccountID: accountID, Revision: revision, Bound: bound, Owner: owner, Email: in.Email, Purpose: canonicalPurpose, Actor: in.UUID, Code: code}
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
	case enrollment && (receipt == nil || receipt.ID == "" || receipt.Finish == nil):
		resp.Code, outcome = action.InvalidReservation, fault.Dependency
	case receipt == nil || receipt.Restore == nil || (s.Deliveries != nil && (receipt.Finish == nil || receipt.Resolve == nil)):
		outcome = fault.Dependency
		resp.Code = action.InvalidReservation
	default:
		sendErr, restoreErr := s.deliver(ctx, to, mail, receipt, enrollment)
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

func (s *Sender) authorizeEnrollment(ctx context.Context, a api.FactorAccount, password string) (action.SendCode, int, error) {
	if a.Type == "totp" || a.Type == "email" {
		return action.OtherFactor, 0, nil
	}
	if !admission.AllowOrigin(ctx, s.Admission, admission.Credentials) {
		return action.SendOriginDenied, 0, nil
	}
	release, ok, delay := admission.BeginWithRetry(ctx, s.Admission, admission.Credentials, admission.VerifiedUUID(a.UUID))
	if !ok {
		return action.SendBusy, delay, nil
	}
	defer release()
	if s.Passwords == nil {
		return action.MailerMissing, 0, errors.New("account password verifier unavailable")
	}
	if password == "" {
		return action.SendPasswordInvalid, 0, nil
	}
	if err := s.Passwords.Compare(ctx, a.Password, password); err != nil {
		if fault.Classify(err) == fault.Rejected {
			return action.SendPasswordInvalid, 0, err
		}
		return action.MailerMissing, 0, err
	}
	if s.Mailer == nil {
		return action.MailNotConfigured, 0, nil
	}
	available, err := s.Mailer.Ready(ctx)
	if err != nil {
		return action.MailerMissing, 0, err
	}
	if !available {
		return action.MailNotConfigured, 0, nil
	}
	return action.Sent, 0, nil
}
