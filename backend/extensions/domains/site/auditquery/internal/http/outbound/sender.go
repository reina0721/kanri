// Package outbound isolates SIEM webhook HTTP transport calls under internal/http
// so the internal/siem business package remains transport-agnostic.
package outbound

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// SafeHTTPClient structurally matches outboundhttp.safe-client@1.
type SafeHTTPClient interface {
	Do(*http.Request) (*http.Response, error)
}

// Sender transmits JSON webhook batches through the SSRF-guarded outbound HTTP client.
type Sender struct {
	Client SafeHTTPClient
}

func (s Sender) PostJSON(ctx context.Context, endpoint string, body []byte, headers map[string]string) error {
	if s.Client == nil {
		return errors.New("outbound safe HTTP client unavailable")
	}
	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Kanri-SIEM-Forwarder/1.0")
	for k, v := range headers {
		if k != "" && v != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := s.Client.Do(req)
	if err != nil {
		return err
	}
	defer func() {
		// Drain small response body so keep-alive connections can be reused.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		// Response status was already read; close errors on teardown cannot affect delivery state.
		_ = resp.Body.Close()
	}()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("siem webhook returned HTTP %d", resp.StatusCode)
	}
	return nil
}
