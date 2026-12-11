// Package push defines vendor-neutral contracts for delivering Web Push (VAPID),
// native mobile push (FCM / APNs), generic mobile gateway notifications, and
// enterprise IM bot cards with runtime console configuration.
package push

import (
	"context"
	"errors"
)

const (
	ChannelWebPush = "webpush"
	ChannelMobile  = "mobile_gateway"
	ChannelFCM     = "fcm"
	ChannelAPNs    = "apns"
)

const (
	IMProviderFeishu   = "feishu"
	IMProviderDingTalk = "dingtalk"
	IMProviderWeCom    = "wecom"
	IMProviderSlack    = "slack"
	IMProviderTeams    = "teams"
)

var (
	// ErrRetryable indicates a transient upstream failure (e.g. 429/5xx or network error)
	// that should trigger asynchronous job retry with backoff.
	ErrRetryable = errors.New("push delivery retryable failure")
	// ErrPermanent indicates a non-retryable failure (e.g. misconfiguration or 4xx auth error).
	ErrPermanent = errors.New("push delivery permanent failure")
)

// DeviceSubscription describes one registered user push endpoint or mobile token.
type DeviceSubscription struct {
	Channel    string // "webpush" | "mobile_gateway" | "fcm" | "apns"
	Platform   string // "web" | "ios" | "android" | "desktop"
	Endpoint   string // Web Push endpoint URL or mobile device token
	P256DH     string // Web Push ECDH public key (base64url)
	AuthSecret string // Web Push auth secret (base64url)
}

// Message carries one push notification payload to deliver to a single device.
type Message struct {
	Subscription DeviceSubscription
	Title        string
	Body         string
	Kind         string
	SpaceID      string
	NodeID       string
	ResourceID   string
	URL          string
}

// DeliveryResult reports the outcome of one push or enterprise IM delivery attempt.
type DeliveryResult struct {
	Delivered   bool
	Expired     bool // true when endpoint returned 404/410 or UNREGISTERED and should be pruned
	StatusCode  int
	ChannelUsed string
	LatencyMs   int64
	Message     string
}

// Delivery is the vendor-neutral push dispatch port ("push.delivery@1")
// implemented by extensions/integrations/pushdelivery.
type Delivery interface {
	Send(ctx context.Context, msg Message) (DeliveryResult, error)
}

// IMTarget identifies an enterprise IM bot webhook destination.
type IMTarget struct {
	Provider             string // "feishu" | "dingtalk" | "wecom" | "slack" | "teams"
	WebhookURL           string
	Secret               string // Optional signing secret (Feishu / DingTalk)
	AllowedInternalCIDRs []string
}

// IMMessage carries structured card content for enterprise IM delivery.
type IMMessage struct {
	Title       string
	Body        string
	Kind        string
	SpaceName   string
	NodeName    string
	ActorName   string
	ActionLabel string
	ActionURL   string
	AccentColor string // "blue" | "green" | "orange" | "red"
}

// IMDelivery is an optional capability on push.delivery@1 for sending rich cards
// to enterprise IM bot webhooks (Feishu, DingTalk, WeCom, Slack, Microsoft Teams).
type IMDelivery interface {
	SendIM(ctx context.Context, target IMTarget, msg IMMessage) (DeliveryResult, error)
}

// RuntimeSettings carries console-editable push transport credentials and policy.
type RuntimeSettings struct {
	VAPIDPublicKey        string
	VAPIDPrivateKey       string
	VAPIDSubject          string
	MobileGatewayURL      string
	MobileGatewayToken    string
	FCMProjectID          string
	FCMServiceAccountJSON string
	APNsKeyID             string
	APNsTeamID            string
	APNsBundleID          string
	APNsAuthKeyP8         string
	APNsProduction        bool
	AllowedInternalCIDRs  []string
}

// SettingsProvider is contributed passively by domains/notifications to slot
// "push.settings-provider@1" for hot-reloading VAPID, FCM, APNs & gateway settings.
type SettingsProvider struct {
	ID   string
	Load func(ctx context.Context) (RuntimeSettings, bool, error)
}

// SettingsProviderSink collects passive push settings providers during assembly.
type SettingsProviderSink interface {
	AddSettingsProvider(SettingsProvider) error
}
