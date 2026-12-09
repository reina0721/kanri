// Package delivery defines a single webhook attempt and the observations kept in the delivery log.
package delivery

import (
	"context"
	"time"
)

type Attempt struct {
	URL                      string
	Secret                   string
	DeliveryID               string
	EventType                string
	Payload                  []byte
	Timestamp                time.Time
	Timeout                  time.Duration
	AllowedInternalCIDRs     []string
	AllowHTTPForAllowedCIDRs bool
}

type Receipt struct {
	StatusCode      int
	Duration        time.Duration
	ResponseSnippet string
}

type Sender interface {
	// Send returns any observations recorded before a failed attempt.
	Send(context.Context, Attempt) (Receipt, error)
}
