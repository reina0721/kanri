// Package api exposes the multi-channel notification center contracts.
package api

import (
	"context"
	"errors"
)

var (
	ErrNotFound     = errors.New("notification or push device not found")
	ErrInvalidInput = errors.New("invalid notification input")
	ErrUnavailable  = errors.New("notifications service unavailable")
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

// Preferences stores a user's channel opt-in settings.
type Preferences struct {
	AccountID    string
	InAppEnabled bool
	EmailEnabled bool
	PushEnabled  bool
	MutedKinds   []string
	UpdatedAt    int64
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
	CleanupAccount(ctx context.Context, accountID string) error
}
