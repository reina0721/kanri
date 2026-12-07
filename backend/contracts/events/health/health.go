// Package health declares the version-one health notification payload.
package health

const Name = "system.health.changed"
const Major uint16 = 1

// ReasonCode is a stable diagnostic category safe for subscribers.
type HealthChanged struct{ Owner, Status, ReasonCode string }
