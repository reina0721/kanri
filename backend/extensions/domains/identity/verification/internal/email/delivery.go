package email

import (
	"context"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
)

func (s *Sender) reserve(ctx context.Context, in api.EmailReservationInput, counts func(api.EmailChallenge, time.Time) (int, int, bool)) (*api.DeliveryReservation, error) {
	if s.Deliveries != nil {
		return s.Deliveries.ReserveCommitted(ctx, in, s.Now, counts)
	}
	restore, err := s.Challenges.ReserveEmail(ctx, in, s.Now, counts)
	if err != nil || restore == nil {
		return nil, err
	}
	return &api.DeliveryReservation{Restore: func(ctx context.Context) (bool, error) {
		return false, restore(ctx) // The legacy callback does not report its match count.
	}}, nil
}

func (s *Sender) send(ctx context.Context, to string, mail api.Email) (string, error) {
	result, err := s.Mailer.Deliver(ctx, api.Message{Recipient: to, Subject: mail.Subject, Text: mail.Text, HTML: mail.HTML})
	if err == nil {
		return "accepted", nil
	}
	switch result.Stage {
	case "pre_send", "rejected":
		return result.Stage, err
	default:
		return "unknown", err
	}
}

// Delivery starts only after the reservation transaction returns. Every live
// sender error gets the original, full compensation budget before bookkeeping.
func (s *Sender) deliver(ctx context.Context, to string, mail api.Email, receipt *api.DeliveryReservation, enrollment bool) (error, error) {
	state, sendErr := s.send(ctx, to, mail)
	finish := context.WithoutCancel(ctx)
	if sendErr == nil {
		if receipt.Finish != nil {
			write, cancel := context.WithTimeout(finish, 5*time.Second)
			defer cancel()
			if err := receipt.Finish(write, state); enrollment && err != nil {
				return err, nil
			}
		}
		return nil, nil
	}
	undo, cancel := context.WithTimeout(finish, 5*time.Second)
	defer cancel()
	matched, restoreErr := receipt.Restore(undo)
	if receipt.Resolve != nil {
		write, stop := context.WithTimeout(finish, 5*time.Second)
		defer stop()
		_ = receipt.Resolve(write, state, matched, restoreErr)
	}
	return sendErr, restoreErr
}
