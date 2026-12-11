// Package api exposes the multi-channel notification center contracts.
package api

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/push"
)

var (
	ErrNotFound          = errors.New("notification or push device not found")
	ErrInvalidInput      = errors.New("invalid notification input")
	ErrUnavailable       = errors.New("notifications service unavailable")
	ErrLimitReached      = errors.New("notification im channel limit reached")
	ErrPushNotConfigured = errors.New("push or im delivery is not configured")
)

const (
	DigestModeImmediate = "immediate"
	DigestModeHourly    = "hourly"
	DigestModeDaily     = "daily"
	DigestModeOff       = "off"
)

// NotifyInput is an unnamed struct alias exposed via "notifications.dispatcher@1".
type NotifyInput = struct {
	RecipientAccountID string
	Kind               string
	Title              string
	Body               string
	SpaceID            string
	NodeID             string
	ResourceID         string
	ActorAccountID     string
}

// Dispatcher is the cross-leaf notification dispatch contract ("notifications.dispatcher@1").
type Dispatcher interface {
	Dispatch(ctx context.Context, in NotifyInput) error
}

// Notification represents one persisted in-app notification item.
type Notification struct {
	NotificationID     string
	RecipientAccountID string
	Kind               string
	Title              string
	Body               string
	SpaceID            string
	NodeID             string
	ResourceID         string
	ActorAccountID     string
	ReadAt             *int64
	CreatedAt          int64
}

// Preferences stores a user's channel opt-in, quiet hours, and email digest settings.
type Preferences struct {
	AccountID          string
	InAppEnabled       bool
	EmailEnabled       bool
	PushEnabled        bool
	MutedKinds         []string
	QuietHoursEnabled  bool
	QuietHoursStart    string
	QuietHoursEnd      string
	QuietHoursTimezone string
	DigestMode         string
	DigestHour         int
	UpdatedAt          int64
}

// PushDevice represents a registered Web Push or mobile push endpoint.
type PushDevice struct {
	DeviceID   string
	AccountID  string
	Channel    string
	Platform   string
	Label      string
	Endpoint   string
	P256DH     string
	AuthSecret string
	CreatedAt  int64
	LastUsedAt int64
}

// RegisterDeviceInput registers or updates a user's push subscription.
type RegisterDeviceInput struct {
	AccountID  string
	Channel    string
	Platform   string
	Label      string
	Endpoint   string
	P256DH     string
	AuthSecret string
}

// TestPushInput specifies target device(s) or inline subscription for a test push.
type TestPushInput struct {
	AccountID    string
	DeviceID     string
	Subscription *push.DeviceSubscription
	Title        string
	Body         string
}

// DeliveryAttempt summarizes one test push or IM webhook attempt.
type DeliveryAttempt struct {
	DeviceID   string
	ChannelID  string
	Channel    string
	Delivered  bool
	Expired    bool
	StatusCode int
	LatencyMs  int64
	ErrorText  string
}

// IMChannel describes a configured enterprise IM bot webhook destination.
type IMChannel struct {
	ChannelID  string
	Name       string
	Provider   string
	WebhookURL string
	HasSecret  bool
	SpaceID    string
	Events     []string
	Enabled    bool
	LastStatus string
	LastError  string
	LastSentAt *int64
	CreatedAt  int64
	UpdatedAt  int64
}

// CreateIMChannelInput creates an enterprise IM bot channel.
type CreateIMChannelInput struct {
	Name       string
	Provider   string
	WebhookURL string
	Secret     string
	SpaceID    string
	Events     []string
	Enabled    *bool
}

// UpdateIMChannelInput applies partial updates to an enterprise IM bot channel.
type UpdateIMChannelInput struct {
	ChannelID  string
	Name       *string
	Provider   *string
	WebhookURL *string
	Secret     *string // nil preserves existing secret; empty string clears secret
	SpaceID    *string
	Events     *[]string
	Enabled    *bool
}

// StatusSummary aggregates durable notification channel counts for admin status checks.
type StatusSummary struct {
	ActivePushDevices  int64
	IMChannelCount     int64
	IMEnabledCount     int64
	DigestPendingCount int64
}

// CleanupSweepReport summarizes one retention and per-user cap sweep run.
type CleanupSweepReport struct {
	ExpiredDeleted  int64
	OverflowDeleted int64
}

// DigestSweepReport summarizes one queued email digest batch run.
type DigestSweepReport struct {
	SentEmails        int64
	ItemsFlushed      int64
	SkippedQuietHours int64
	SkippedNotDue     int64
	Failed            int64
}

// Store is the notification center domain contract ("notifications.store@1").
type Store interface {
	Dispatcher
	ListNotifications(ctx context.Context, accountID string, unreadOnly bool, page, pageSize int) ([]Notification, int64, int64, error)
	MarkRead(ctx context.Context, accountID, notificationID string) error
	MarkAllRead(ctx context.Context, accountID string) (int64, error)
	GetPreferences(ctx context.Context, accountID string) (Preferences, error)
	UpdatePreferences(ctx context.Context, pref Preferences) (Preferences, error)
	ListPushDevices(ctx context.Context, accountID string) ([]PushDevice, error)
	RegisterPushDevice(ctx context.Context, in RegisterDeviceInput) (PushDevice, error)
	DeletePushDevice(ctx context.Context, accountID, deviceID string) error
	TestPush(ctx context.Context, in TestPushInput) ([]DeliveryAttempt, error)
	ListIMChannels(ctx context.Context, spaceID string) ([]IMChannel, error)
	CreateIMChannel(ctx context.Context, in CreateIMChannelInput) (IMChannel, error)
	UpdateIMChannel(ctx context.Context, in UpdateIMChannelInput) (IMChannel, error)
	DeleteIMChannel(ctx context.Context, channelID string) error
	TestIMChannel(ctx context.Context, channelID, title, body string) (DeliveryAttempt, error)
	GetStatusSummary(ctx context.Context) (StatusSummary, error)
	CleanupAccount(ctx context.Context, accountID string) error
}
