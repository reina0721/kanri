package proof

import (
	"context"
	"crypto/subtle"
	"strings"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
)

func (s *Service) CheckEmail(ctx context.Context, bound bool, owner, code, purpose string) (api.EmailChallenge, error) {
	if owner == "" || code == "" || purpose == "" {
		return api.EmailChallenge{}, invalidFactor
	}
	limits := s.Limits.Email
	if bound {
		limits = s.Limits.FactorEmail
	}
	challenge, err := s.Store.ClaimEmail(ctx, bound, owner, purpose, s.Now(), limits.Attempts, limits.TTL)
	if err != nil {
		return api.EmailChallenge{}, FromStore(err)
	}
	if subtle.ConstantTimeCompare([]byte(challenge.Code), []byte(code)) != 1 {
		return api.EmailChallenge{}, invalidFactor
	}
	return challenge, nil
}

func (s *Service) emailProof(ctx context.Context, bound bool, owner, code, purpose string) error {
	challenge, err := s.CheckEmail(ctx, bound, owner, code, purpose)
	if err != nil {
		return err
	}
	return FromStore(s.Store.ConsumeEmail(ctx, bound, challenge))
}

func (s *Service) VerifyEmail(ctx context.Context, email, proof, purpose string) error {
	return s.emailProof(ctx, false, strings.ToLower(email), proof, purpose)
}
