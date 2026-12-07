package devices

import (
	"context"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
)

func (s *Devices) DisableTOTP(ctx context.Context, a store.FactorAccount, token string, p store.VerifiedTOTP, clock func() time.Time) error {
	return s.Tx.Within(ctx, func(tx context.Context) error {
		if p.BackupHash != "" {
			if err := s.ResetTOTP(tx, p, clock().UnixMilli()); err != nil {
				return err
			}
		}
		return s.removeTOTP(tx, p.Device, func() error {
			return s.Accounts.DisableFactor(tx, a.UUID, token, a.Password, a.Type, clock().UnixMilli())
		})
	})
}

func (s *Devices) DisableEmail(ctx context.Context, a store.FactorAccount, token string, challenge store.EmailChallenge, clock func() time.Time) error {
	return s.Tx.Within(ctx, func(tx context.Context) error {
		if err := s.Challenges.ConsumeEmail(tx, true, challenge); err != nil {
			return err
		}
		return s.Accounts.DisableFactor(tx, a.UUID, token, a.Password, a.Type, clock().UnixMilli())
	})
}
