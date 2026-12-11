// Package api exposes event webhook subscription and delivery log contracts.
package api

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
)

var (
	ErrNotFound     = errors.New("webhook subscription or delivery not found")
	ErrForbidden    = errors.New("webhook access denied")
	ErrInvalidInput = errors.New("invalid webhook subscription input")
	ErrDisabled     = errors.New("webhooks are currently disabled")
	ErrLimitReached = errors.New("webhook subscription quota reached")
	ErrUnavailable  = errors.New("webhook service unavailable")
)

const (
	ScopeGlobal = "global"
	ScopeSpace  = "space"
	ScopeAll    = "all"
)

const (
	StatusPending    = "pending"
	StatusSucceeded  = "succeeded"
	StatusFailed     = "failed"
	StatusDeadLetter = "dead_letter"
)

type ListFilter struct {
	Scope   string // "global" (default) | "space" | "all"
	SpaceID string // optional filter when listing space webhooks
}

type DeliveryFilter struct {
	Status    string // "", "pending", "succeeded", "failed", "dead_letter"
	EventType string
}

type Actor struct {
	AccountID  string
	SuperAdmin bool
}

type Subscription struct {
	WebhookID           string
	Scope               string // "global" | "space"
	SpaceID             string
	Name                string
	URL                 string
	Secret              string // only populated on create or rotate-secret
	SecretPrefix        string
	Events              []string
	Enabled             bool
	ConsecutiveFailures int
	LastError           string
	CreatedBy           string
	CreatedAt           int64
	UpdatedAt           int64
}

type CreateInput struct {
	SpaceID string // empty for global subscription
	Name    string
	URL     string
	Events  []string
	Enabled *bool
	Actor   Actor
}

type UpdateInput struct {
	SpaceID   string
	WebhookID string
	Name      *string
	URL       *string
	Events    []string
	Enabled   *bool
	Actor     Actor
}

type Delivery struct {
	DeliveryID    string
	WebhookID     string
	EventID       string
	EventType     string
	PayloadJSON   string
	Status        string
	Attempts      int
	StatusCode    int
	DurationMs    int64
	ResponseSnip  string
	ErrorMessage  string
	CreatedAt     int64
	CompletedAt   *int64
}

type Store interface {
	List(ctx context.Context, spaceID string, actor Actor) ([]Subscription, error)
	ListWithFilter(ctx context.Context, filter ListFilter, actor Actor) ([]Subscription, error)
	Create(ctx context.Context, in CreateInput) (Subscription, error)
	Update(ctx context.Context, in UpdateInput) (Subscription, error)
	Delete(ctx context.Context, spaceID, webhookID string, actor Actor) error
	RotateSecret(ctx context.Context, spaceID, webhookID string, actor Actor) (Subscription, error)
	SendTest(ctx context.Context, spaceID, webhookID string, actor Actor) (Delivery, error)
	ListDeliveries(ctx context.Context, spaceID, webhookID string, page, pageSize int, actor Actor, filters ...DeliveryFilter) ([]Delivery, int64, error)
	Redeliver(ctx context.Context, spaceID, webhookID, deliveryID string, actor Actor) (Delivery, error)
	HandleDomainEvent(ctx context.Context, evt domainevents.Event) error
	ExecuteDeliveryJob(ctx context.Context, payload []byte) error
}
