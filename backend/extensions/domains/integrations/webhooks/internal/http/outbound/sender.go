// Package outbound signs webhook deliveries and sends them through the policy-aware HTTP client.
package outbound

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/integrations/webhooks/internal/delivery"
	swh "github.com/standard-webhooks/standard-webhooks/libraries/go"
)

type SafeHTTPClient interface {
	DoWithPolicy(req *http.Request, allowedCIDRs []string, allowHTTPForAllowed bool) (*http.Response, error)
}

type Sender struct {
	Client SafeHTTPClient
}

func (s Sender) Send(ctx context.Context, attempt delivery.Attempt) (delivery.Receipt, error) {
	wh, err := swh.NewWebhook(attempt.Secret)
	if err != nil {
		return delivery.Receipt{}, err
	}
	signature, err := wh.Sign(attempt.DeliveryID, attempt.Timestamp, attempt.Payload)
	if err != nil {
		return delivery.Receipt{}, err
	}
	if s.Client == nil {
		return delivery.Receipt{}, errors.New("outbound safe http client unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, attempt.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, attempt.URL, bytes.NewReader(attempt.Payload))
	if err != nil {
		return delivery.Receipt{}, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Kanri-Webhooks/1.0")
	req.Header.Set(swh.HeaderWebhookID, attempt.DeliveryID)
	req.Header.Set(swh.HeaderWebhookTimestamp, strconv.FormatInt(attempt.Timestamp.Unix(), 10))
	req.Header.Set(swh.HeaderWebhookSignature, signature)
	req.Header.Set("X-Kanri-Event", attempt.EventType)
	req.Header.Set("X-Kanri-Delivery", attempt.DeliveryID)
	mac := hmac.New(sha256.New, []byte(attempt.Secret))
	mac.Write(attempt.Payload)
	req.Header.Set("X-Kanri-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))

	start := time.Now()
	resp, err := s.Client.DoWithPolicy(req, attempt.AllowedInternalCIDRs, attempt.AllowHTTPForAllowedCIDRs)
	receipt := delivery.Receipt{Duration: time.Since(start)}
	if err != nil {
		return receipt, err
	}
	defer func() {
		// Release the response after capturing its log excerpt.
		_ = resp.Body.Close()
	}()
	excerpt, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	receipt.StatusCode = resp.StatusCode
	receipt.ResponseSnippet = string(excerpt)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return receipt, fmt.Errorf("non-2xx response status %d", resp.StatusCode)
	}
	return receipt, nil
}
