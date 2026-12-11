package sender

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/push"
	"github.com/sideshow/apns2"
	"github.com/sideshow/apns2/token"
)

func (s *Sender) sendAPNs(ctx context.Context, cfg push.RuntimeSettings, msg push.Message) (push.DeliveryResult, error) {
	start := time.Now()
	if cfg.APNsKeyID == "" || cfg.APNsTeamID == "" || cfg.APNsBundleID == "" || cfg.APNsAuthKeyP8 == "" {
		return push.DeliveryResult{ChannelUsed: push.ChannelAPNs}, fmt.Errorf("%w: apns credentials not fully configured", push.ErrPermanent)
	}
	deviceToken := strings.TrimSpace(msg.Subscription.Endpoint)
	if deviceToken == "" {
		return push.DeliveryResult{ChannelUsed: push.ChannelAPNs}, fmt.Errorf("%w: empty apns device token", push.ErrPermanent)
	}
	if s.httpClient == nil {
		return push.DeliveryResult{ChannelUsed: push.ChannelAPNs}, fmt.Errorf("%w: outbound safe http client unavailable", push.ErrPermanent)
	}

	authKey, err := token.AuthKeyFromBytes([]byte(cfg.APNsAuthKeyP8))
	if err != nil {
		return push.DeliveryResult{ChannelUsed: push.ChannelAPNs, Message: err.Error()}, fmt.Errorf("%w: invalid apns p8 key: %v", push.ErrPermanent, err)
	}
	tok := &token.Token{
		AuthKey: authKey,
		KeyID:   cfg.APNsKeyID,
		TeamID:  cfg.APNsTeamID,
	}

	client := apns2.NewTokenClient(tok)
	if cfg.APNsProduction {
		client.Production()
	} else {
		client.Development()
	}
	if s.apnsHost != "" {
		client.Host = strings.TrimRight(s.apnsHost, "/")
	}
	// Inject outboundhttp.safe-client transport for SSRF enforcement.
	client.HTTPClient = &http.Client{
		Transport: safeHTTPTransport{
			client:       s.httpClient,
			allowedCIDRs: cfg.AllowedInternalCIDRs,
			allowHTTP:    s.apnsHost != "",
		},
		Timeout: 15 * time.Second,
	}

	payload, _ := json.Marshal(map[string]any{
		"aps": map[string]any{
			"alert": map[string]string{
				"title": msg.Title,
				"body":  msg.Body,
			},
			"sound": "default",
		},
		"kind":       msg.Kind,
		"spaceId":    msg.SpaceID,
		"nodeId":     msg.NodeID,
		"resourceId": msg.ResourceID,
		"url":        msg.URL,
	})

	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	res, err := client.PushWithContext(reqCtx, &apns2.Notification{
		DeviceToken: deviceToken,
		Topic:       cfg.APNsBundleID,
		PushType:    apns2.PushTypeAlert,
		Payload:     payload,
	})
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return push.DeliveryResult{
			ChannelUsed: push.ChannelAPNs,
			LatencyMs:   latency,
			Message:     err.Error(),
		}, fmt.Errorf("%w: %v", push.ErrRetryable, err)
	}
	if res.Sent() {
		return push.DeliveryResult{
			Delivered:   true,
			StatusCode:  res.StatusCode,
			ChannelUsed: push.ChannelAPNs,
			LatencyMs:   latency,
		}, nil
	}
	if res.StatusCode == http.StatusGone || res.Reason == apns2.ReasonUnregistered || res.Reason == apns2.ReasonBadDeviceToken {
		return push.DeliveryResult{
			Delivered:   false,
			Expired:     true,
			StatusCode:  res.StatusCode,
			ChannelUsed: push.ChannelAPNs,
			LatencyMs:   latency,
			Message:     res.Reason,
		}, nil
	}
	err = classifyHTTPFailure(push.ChannelAPNs, res.StatusCode, res.Reason)
	return push.DeliveryResult{
		Delivered:   false,
		StatusCode:  res.StatusCode,
		ChannelUsed: push.ChannelAPNs,
		LatencyMs:   latency,
		Message:     res.Reason,
	}, err
}
