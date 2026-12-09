package api

import "context"

// Email is the completed subject, plain-text, and HTML bodies returned by the verification template capability.
type Email struct{ Subject, Text, HTML string }

// Mailer delivers the rendered verification message once, after its reservation
// commits. A nil result confirms acceptance by the delivery service.
type Mailer interface {
	SendVerification(ctx context.Context, recipient, subject, html string) error
}

type Message = struct{ Recipient, Subject, Text, HTML string }

// DeliveryResult is the observed result of this one attempt. An interrupted confirmation can be unknown.
type DeliveryResult = struct{ Stage string }
type Readiness interface {
	Ready(context.Context) (bool, error)
}
type Delivery interface {
	Readiness
	Deliver(context.Context, Message) (DeliveryResult, error)
}
