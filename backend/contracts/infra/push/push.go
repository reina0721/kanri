// Package push defines vendor-neutral contracts for delivering Web Push (VAPID)
// and mobile push gateway notifications with runtime console configuration.
package push

import "context"

const (
	ChannelWebPush = "webpush"
	ChannelMobile  = "mobile_gateway"
)

// DeviceSubscription describes one registered user push endpoint or mobile token.
type DeviceSubscription struct {
	Channel    string // "webpush" | "mobile_gateway"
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

// DeliveryResult reports the outcome of one push delivery attempt.
type DeliveryResult struct {
	Delivered   bool
	Expired     bool // true when endpoint returned 404/410 and should be pruned
	StatusCode  int
	ChannelUsed string
}

// Delivery is the vendor-neutral push dispatch port ("push.delivery@1")
// implemented by extensions/integrations/pushdelivery.
type Delivery interface {
	Send(ctx context.Context, msg Message) (DeliveryResult, error)
}

// RuntimeSettings carries console-editable push transport credentials and policy.
type RuntimeSettings struct {
	VAPIDPublicKey       string
	VAPIDPrivateKey      string
	VAPIDSubject         string
	MobileGatewayURL     string
	MobileGatewayToken   string
	AllowedInternalCIDRs []string
}

// SettingsProvider is contributed passively by domains/notifications to slot
// "push.settings-provider@1" for hot-reloading VAPID & gateway settings.
type SettingsProvider struct {
	ID   string
	Load func(ctx context.Context) (RuntimeSettings, bool, error)
}

// SettingsProviderSink collects passive push settings providers during assembly.
type SettingsProviderSink interface {
	AddSettingsProvider(SettingsProvider) error
}
