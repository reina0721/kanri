package store

import "context"

// DeliveryReservation is kept only by the live sender. Restore captures the
// previous BSON in memory; no durable record contains that before-image.
type DeliveryReservation struct {
	ID      string
	Restore func(context.Context) (bool, error)
	Finish  func(context.Context, string) error
	Resolve func(context.Context, string, bool, error) error
}
