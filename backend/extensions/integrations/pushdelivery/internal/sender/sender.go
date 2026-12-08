package sender

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/reina0721/kanri/backend/contracts/infra/push"
)

// SafeHTTPClient structurally matches outboundhttp.SafeHTTPClient with zero cross-leaf imports.
type SafeHTTPClient interface {
	DoWithPolicy(req *http.Request, allowedCIDRs []string, allowHTTPForAllowed bool) (*http.Response, error)
}

type safeWebPushClient struct {
	client       SafeHTTPClient
	allowedCIDRs []string
}

func (c safeWebPushClient) Do(req *http.Request) (*http.Response, error) {
	if c.client == nil {
		return nil, errors.New("outbound safe http client unavailable")
	}
	return c.client.DoWithPolicy(req, c.allowedCIDRs, false)
}

type Sender struct {
	defaults     push.RuntimeSettings
	httpClient   SafeHTTPClient
	loadSettings func(ctx context.Context) (push.RuntimeSettings, bool)
}

func New(defaults push.RuntimeSettings, httpClient SafeHTTPClient, loadSettings func(ctx context.Context) (push.RuntimeSettings, bool)) *Sender {
	return &Sender{
		defaults:     defaults,
		httpClient:   httpClient,
		loadSettings: loadSettings,
	}
}

func (s *Sender) effectiveConfig(ctx context.Context) push.RuntimeSettings {
	out := s.defaults
	if s.loadSettings != nil {
		if loaded, ok := s.loadSettings(ctx); ok {
			if strings.TrimSpace(loaded.VAPIDPublicKey) != "" {
				out.VAPIDPublicKey = strings.TrimSpace(loaded.VAPIDPublicKey)
			}
			if strings.TrimSpace(loaded.VAPIDPrivateKey) != "" {
				out.VAPIDPrivateKey = strings.TrimSpace(loaded.VAPIDPrivateKey)
			}
			if strings.TrimSpace(loaded.VAPIDSubject) != "" {
				out.VAPIDSubject = strings.TrimSpace(loaded.VAPIDSubject)
			}
			if strings.TrimSpace(loaded.MobileGatewayURL) != "" {
				out.MobileGatewayURL = strings.TrimRight(strings.TrimSpace(loaded.MobileGatewayURL), "/")
			}
			if strings.TrimSpace(loaded.MobileGatewayToken) != "" {
				out.MobileGatewayToken = strings.TrimSpace(loaded.MobileGatewayToken)
			}
			if len(loaded.AllowedInternalCIDRs) > 0 {
				out.AllowedInternalCIDRs = loaded.AllowedInternalCIDRs
			}
		}
	}
	return out
}

func (s *Sender) Send(ctx context.Context, msg push.Message) (push.DeliveryResult, error) {
	cfg := s.effectiveConfig(ctx)
	channel := strings.ToLower(strings.TrimSpace(msg.Subscription.Channel))
	if channel == "" {
		channel = push.ChannelWebPush
	}
	switch channel {
	case push.ChannelWebPush:
		return s.sendWebPush(ctx, cfg, msg)
	case push.ChannelMobile:
		return s.sendMobileGateway(ctx, cfg, msg)
	default:
		return push.DeliveryResult{}, errors.New("unsupported push channel: " + channel)
	}
}

func (s *Sender) sendWebPush(ctx context.Context, cfg push.RuntimeSettings, msg push.Message) (push.DeliveryResult, error) {
	if cfg.VAPIDPublicKey == "" || cfg.VAPIDPrivateKey == "" {
		return push.DeliveryResult{ChannelUsed: push.ChannelWebPush}, errors.New("web push vapid keys not configured")
	}
	if strings.TrimSpace(msg.Subscription.Endpoint) == "" {
		return push.DeliveryResult{ChannelUsed: push.ChannelWebPush}, errors.New("empty web push endpoint")
	}
	payload, _ := json.Marshal(map[string]any{
		"title":      msg.Title,
		"body":       msg.Body,
		"kind":       msg.Kind,
		"spaceId":    msg.SpaceID,
		"nodeId":     msg.NodeID,
		"resourceId": msg.ResourceID,
		"url":        msg.URL,
	})
	sub := &webpush.Subscription{
		Endpoint: msg.Subscription.Endpoint,
		Keys: webpush.Keys{
			P256dh: msg.Subscription.P256DH,
			Auth:   msg.Subscription.AuthSecret,
		},
	}
	subject := cfg.VAPIDSubject
	if subject == "" {
		subject = "mailto:no-reply@kanri.local"
	}
	opts := &webpush.Options{
		Subscriber:      subject,
		VAPIDPublicKey:  cfg.VAPIDPublicKey,
		VAPIDPrivateKey: cfg.VAPIDPrivateKey,
		TTL:             3600,
	}
	if s.httpClient != nil {
		opts.HTTPClient = safeWebPushClient{client: s.httpClient, allowedCIDRs: cfg.AllowedInternalCIDRs}
	}
	resp, err := webpush.SendNotificationWithContext(ctx, payload, sub, opts)
	if err != nil {
		return push.DeliveryResult{ChannelUsed: push.ChannelWebPush}, err
	}
	defer func() {
		// Release Web Push HTTP response body after checking status code.
		_ = resp.Body.Close()
	}()
	expired := resp.StatusCode == http.StatusGone || resp.StatusCode == http.StatusNotFound
	ok := resp.StatusCode >= 200 && resp.StatusCode < 300
	return push.DeliveryResult{
		Delivered:   ok,
		Expired:     expired,
		StatusCode:  resp.StatusCode,
		ChannelUsed: push.ChannelWebPush,
	}, nil
}

func (s *Sender) sendMobileGateway(ctx context.Context, cfg push.RuntimeSettings, msg push.Message) (push.DeliveryResult, error) {
	if cfg.MobileGatewayURL == "" {
		return push.DeliveryResult{ChannelUsed: push.ChannelMobile}, errors.New("mobile push gateway url not configured")
	}
	if s.httpClient == nil {
		return push.DeliveryResult{ChannelUsed: push.ChannelMobile}, errors.New("outbound safe http client unavailable")
	}
	body, _ := json.Marshal(map[string]any{
		"platform":   msg.Subscription.Platform,
		"token":      msg.Subscription.Endpoint,
		"title":      msg.Title,
		"body":       msg.Body,
		"kind":       msg.Kind,
		"spaceId":    msg.SpaceID,
		"nodeId":     msg.NodeID,
		"resourceId": msg.ResourceID,
		"url":        msg.URL,
	})
	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, cfg.MobileGatewayURL, bytes.NewReader(body))
	if err != nil {
		return push.DeliveryResult{ChannelUsed: push.ChannelMobile}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.MobileGatewayToken != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.MobileGatewayToken)
	}
	resp, err := s.httpClient.DoWithPolicy(req, cfg.AllowedInternalCIDRs, true)
	if err != nil {
		return push.DeliveryResult{ChannelUsed: push.ChannelMobile}, err
	}
	defer func() {
		// Release mobile push gateway response body after reading status.
		_ = resp.Body.Close()
	}()
	expired := resp.StatusCode == http.StatusGone || resp.StatusCode == http.StatusNotFound
	ok := resp.StatusCode >= 200 && resp.StatusCode < 300
	return push.DeliveryResult{
		Delivered:   ok,
		Expired:     expired,
		StatusCode:  resp.StatusCode,
		ChannelUsed: push.ChannelMobile,
	}, nil
}
