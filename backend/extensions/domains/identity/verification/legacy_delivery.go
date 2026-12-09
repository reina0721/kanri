package verification

import (
	"context"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
)

// Embedded callers that only report errors cannot prove whether a message was accepted.
type legacySend func(context.Context, string, string, string) (string, error)

// A legacy sender cannot attest to the current deployment's mail settings.
func (legacySend) Ready(context.Context) (bool, error) { return false, nil }
func (f legacySend) Deliver(ctx context.Context, m api.Message) (api.DeliveryResult, error) {
	stage, err := f(ctx, m.Recipient, m.Subject, m.HTML)
	return api.DeliveryResult{Stage: stage}, err
}
func legacyDelivery(m api.Mailer, classify bool) api.Delivery {
	if m == nil {
		return nil
	}
	if staged, ok := m.(interface {
		SendVerificationResult(context.Context, string, string, string) (string, error)
	}); classify && ok {
		return legacySend(staged.SendVerificationResult)
	}
	return legacySend(func(ctx context.Context, to, subject, body string) (string, error) {
		if err := m.SendVerification(ctx, to, subject, body); err != nil {
			return "unknown", err
		}
		return "accepted", nil
	})
}
