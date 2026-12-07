package mailreceipt

import (
	"context"
	"errors"
)

type Message = struct{ Recipient, Subject, HTML string }
type Receipt = struct{ Stage string }
type Mailer struct{}

var Sent = make(chan Message, 2)

func Register() (Mailer, error) { return Mailer{}, nil }

func (Mailer) Deliver(_ context.Context, m Message) (Receipt, error) {
	select {
	case Sent <- m:
		return Receipt{"accepted"}, nil
	default:
		return Receipt{"rejected"}, errors.New("duplicate mail")
	}
}
