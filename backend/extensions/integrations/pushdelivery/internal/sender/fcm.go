package sender

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/reina0721/kanri/backend/contracts/infra/push"
)

const (
	fcmScope        = "https://www.googleapis.com/auth/firebase.messaging"
	defaultTokenURI = "https://oauth2.googleapis.com/token"
)

type fcmServiceAccount struct {
	ProjectID   string `json:"project_id"`
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
	TokenURI    string `json:"token_uri"`
}

func exchangeFCMToken(ctx context.Context, safeClient *http.Client, sa fcmServiceAccount) (string, error) {
	if strings.TrimSpace(sa.ClientEmail) == "" || strings.TrimSpace(sa.PrivateKey) == "" {
		return "", fmt.Errorf("%w: fcm service account missing client_email or private_key", push.ErrPermanent)
	}
	rsaKey, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(sa.PrivateKey))
	if err != nil {
		return "", fmt.Errorf("%w: invalid fcm rsa private key: %v", push.ErrPermanent, err)
	}
	tokenURI := strings.TrimSpace(sa.TokenURI)
	if tokenURI == "" {
		tokenURI = defaultTokenURI
	}
	now := time.Now().UTC()
	claims := jwt.MapClaims{
		"iss":   sa.ClientEmail,
		"scope": fcmScope,
		"aud":   tokenURI,
		"iat":   now.Unix(),
		"exp":   now.Add(55 * time.Minute).Unix(),
	}
	assertion, err := jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(rsaKey)
	if err != nil {
		return "", fmt.Errorf("%w: failed to sign fcm jwt assertion: %v", push.ErrPermanent, err)
	}
	form := url.Values{}
	form.Set("grant_type", "urn:ietf:params:oauth:grant-type:jwt-bearer")
	form.Set("assertion", assertion)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURI, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("%w: %v", push.ErrPermanent, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := safeClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: fcm oauth exchange failed: %v", push.ErrRetryable, err)
	}
	defer func() {
		// Release OAuth token exchange response body.
		_ = resp.Body.Close()
	}()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", classifyHTTPFailure("fcm_oauth", resp.StatusCode, string(raw))
	}
	var parsed struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || strings.TrimSpace(parsed.AccessToken) == "" {
		return "", fmt.Errorf("%w: empty access_token from fcm oauth endpoint", push.ErrRetryable)
	}
	return parsed.AccessToken, nil
}

func (s *Sender) sendFCM(ctx context.Context, cfg push.RuntimeSettings, msg push.Message) (push.DeliveryResult, error) {
	start := time.Now()
	if cfg.FCMServiceAccountJSON == "" {
		return push.DeliveryResult{ChannelUsed: push.ChannelFCM}, fmt.Errorf("%w: fcm service account json not configured", push.ErrPermanent)
	}
	token := strings.TrimSpace(msg.Subscription.Endpoint)
	if token == "" {
		return push.DeliveryResult{ChannelUsed: push.ChannelFCM}, fmt.Errorf("%w: empty fcm device token", push.ErrPermanent)
	}
	if s.httpClient == nil {
		return push.DeliveryResult{ChannelUsed: push.ChannelFCM}, fmt.Errorf("%w: outbound safe http client unavailable", push.ErrPermanent)
	}

	var sa fcmServiceAccount
	if err := json.Unmarshal([]byte(cfg.FCMServiceAccountJSON), &sa); err != nil {
		return push.DeliveryResult{ChannelUsed: push.ChannelFCM, Message: err.Error()}, fmt.Errorf("%w: invalid fcm service account json: %v", push.ErrPermanent, err)
	}
	projectID := strings.TrimSpace(cfg.FCMProjectID)
	if projectID == "" {
		projectID = strings.TrimSpace(sa.ProjectID)
	}
	if projectID == "" {
		return push.DeliveryResult{ChannelUsed: push.ChannelFCM}, fmt.Errorf("%w: fcm project id not configured", push.ErrPermanent)
	}

	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	// Route both Google OAuth2 JWT token exchange and FCM HTTP v1 calls through outboundhttp.safe-client.
	safeClient := &http.Client{
		Transport: safeHTTPTransport{
			client:       s.httpClient,
			allowedCIDRs: cfg.AllowedInternalCIDRs,
			allowHTTP:    s.fcmBaseURL != "",
		},
		Timeout: 15 * time.Second,
	}
	accessToken, err := exchangeFCMToken(reqCtx, safeClient, sa)
	if err != nil {
		return push.DeliveryResult{
			ChannelUsed: push.ChannelFCM,
			LatencyMs:   time.Since(start).Milliseconds(),
			Message:     err.Error(),
		}, err
	}

	baseURL := s.fcmBaseURL
	if baseURL == "" {
		baseURL = "https://fcm.googleapis.com"
	}
	endpoint := strings.TrimRight(baseURL, "/") + "/v1/projects/" + projectID + "/messages:send"

	dataFields := map[string]string{
		"kind":       msg.Kind,
		"spaceId":    msg.SpaceID,
		"nodeId":     msg.NodeID,
		"resourceId": msg.ResourceID,
		"url":        msg.URL,
	}
	payload, _ := json.Marshal(map[string]any{
		"message": map[string]any{
			"token": token,
			"notification": map[string]string{
				"title": msg.Title,
				"body":  msg.Body,
			},
			"data": dataFields,
		},
	})

	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return push.DeliveryResult{ChannelUsed: push.ChannelFCM}, fmt.Errorf("%w: %v", push.ErrPermanent, err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := safeClient.Do(httpReq)
	if err != nil {
		return push.DeliveryResult{
			ChannelUsed: push.ChannelFCM,
			LatencyMs:   time.Since(start).Milliseconds(),
			Message:     err.Error(),
		}, fmt.Errorf("%w: %v", push.ErrRetryable, err)
	}
	defer func() {
		// Release FCM HTTP v1 response body.
		_ = resp.Body.Close()
	}()
	rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	latency := time.Since(start).Milliseconds()

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return push.DeliveryResult{
			Delivered:   true,
			StatusCode:  resp.StatusCode,
			ChannelUsed: push.ChannelFCM,
			LatencyMs:   latency,
		}, nil
	}

	bodyStr := string(rawBody)
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone ||
		strings.Contains(bodyStr, "UNREGISTERED") || strings.Contains(bodyStr, "REGISTRATION_TOKEN_NOT_REGISTERED") {
		return push.DeliveryResult{
			Delivered:   false,
			Expired:     true,
			StatusCode:  resp.StatusCode,
			ChannelUsed: push.ChannelFCM,
			LatencyMs:   latency,
			Message:     "fcm token unregistered",
		}, nil
	}

	err = classifyHTTPFailure(push.ChannelFCM, resp.StatusCode, bodyStr)
	return push.DeliveryResult{
		Delivered:   false,
		StatusCode:  resp.StatusCode,
		ChannelUsed: push.ChannelFCM,
		LatencyMs:   latency,
		Message:     err.Error(),
	}, err
}
