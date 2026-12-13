package httpapi

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/reina0721/kanri/backend/extensions/domains/ai/assistant/api"
)

type SafeHTTPClient interface {
	Do(*http.Request) (*http.Response, error)
	DoWithPolicy(req *http.Request, allowedCIDRs []string, allowHTTPForAllowed bool) (*http.Response, error)
}

func AdaptSafeHTTP(safe SafeHTTPClient) api.OutboundDoer {
	if safe == nil {
		return nil
	}
	return func(ctx context.Context, method, endpoint string, headers map[string]string, body []byte, allowedCIDRs []string, allowHTTP bool) (int, []byte, error) {
		var rdr io.Reader
		if len(body) > 0 {
			rdr = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, endpoint, rdr)
		if err != nil {
			return 0, nil, err
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := safe.DoWithPolicy(req, allowedCIDRs, allowHTTP)
		if err != nil {
			return 0, nil, err
		}
		defer func() { _ = resp.Body.Close() }() // best-effort close upstream response body after bounded read
		raw, rErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if rErr != nil {
			return resp.StatusCode, nil, rErr
		}
		if resp == nil {
			return 0, nil, errors.New("empty upstream response")
		}
		return resp.StatusCode, raw, nil
	}
}
