package issue

import (
	"context"
	"errors"
	"sync"

	"github.com/matoous/go-nanoid/v2"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/api"
)

const CooldownRetryAfterSeconds = 7 * 24 * 3600

type Accounts struct {
	Clock     clock.Source
	Random    entropy.Generator
	Store     api.Repository
	Admission admission.Policy
	Audit     audit.Recorder
}

type State uint8

const (
	InvalidIssuer State = iota
	OriginDenied
	RateLimited
	NewAccountCooling
	Cooling
	RandomUnavailable
	CollisionsExhausted
	StorageUnavailable
	Issued
)

type Result struct {
	State             State
	Cause             error
	RetryAfterSeconds int
	Invitation        api.Invitation
}

func (s *Accounts) CreateInvitation(ctx context.Context, uid int64) Result {
	if uid <= 0 || uid > 1<<53-1 {
		return Result{State: InvalidIssuer}
	}
	release, ok, retryAfter := admission.BeginWithRetry(ctx, s.Admission, admission.Guarded, admission.VerifiedUID(uid))
	if !ok {
		return Result{State: RateLimited, RetryAfterSeconds: retryAfter}
	}
	defer release()
	var allowed func() bool
	if s.Admission != nil {
		allowed = sync.OnceValue(func() bool { return admission.AllowOrigin(ctx, s.Admission, admission.Guarded) })
	}
	random := s.Random
	if random == nil {
		random = entropy.GenerateFunc(gonanoid.Generate)
	}
	for range 5 {
		code, err := invitationCode(random)
		if err != nil {
			return Result{State: RandomUnavailable, Cause: err}
		}
		invite, err := s.Store.CreateInvitation(ctx, uid, "", code, clock.Now(s.Clock).UnixMilli(), allowed)
		switch {
		case err == nil:
			return Result{State: Issued, Invitation: invite}
		case errors.Is(err, api.ErrOriginDenied):
			return Result{State: OriginDenied}
		case errors.Is(err, api.ErrCodeTaken):
			continue
		case errors.Is(err, api.ErrNewAccountCooldown):
			return Result{State: NewAccountCooling}
		case errors.Is(err, api.ErrInvitationCooldown):
			return Result{State: Cooling}
		case errors.Is(err, api.ErrNotFound):
			return Result{State: InvalidIssuer, Cause: err}
		default:
			return Result{State: StorageUnavailable, Cause: err}
		}
	}
	return Result{State: CollisionsExhausted}
}

func (s *Accounts) DisableInvitation(ctx context.Context, actorAccountID, code string) error {
	event := audit.Event{
		Action:  audit.Define("invitations.admin.disable"),
		Actor:   audit.UUID(actorAccountID),
		Object:  audit.Ref("invitation", code),
		Outcome: audit.Unconfirmed,
	}
	defer func() { audit.Emit(ctx, s.Audit, event) }()
	if !api.ValidCode(code) {
		event.Outcome = audit.Denied
		return api.ErrNotFound
	}
	err := s.Store.DisableInvitation(ctx, code, clock.Now(s.Clock).UnixMilli())
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			event.Outcome = audit.Denied
		} else {
			event.Outcome = audit.WriteFailure(err)
		}
		return err
	}
	event.Outcome = audit.Succeeded
	return nil
}

func invitationCode(random entropy.Generator) (string, error) {
	const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	a, err := random.Generate(alphabet, 4)
	if err != nil {
		return "", err
	}
	b, err := random.Generate(alphabet, 4)
	if err != nil {
		return "", err
	}
	c, err := random.Generate(alphabet, 4)
	if err != nil {
		return "", err
	}
	return a + "-" + b + "-" + c, nil
}
