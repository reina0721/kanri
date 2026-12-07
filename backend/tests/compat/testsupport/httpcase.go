package testsupport

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Request runs an HTTP request through the supplied test site's transport.
func Request(ctx context.Context, client *http.Client, site, method, path, body, cookies string) (int, []byte, error) {
	status, _, raw, err := RequestWithHeaders(ctx, client, site, method, path, body, cookies)
	return status, raw, err
}

func RequestWithHeaders(ctx context.Context, client *http.Client, site, method, path, body, cookies string) (int, http.Header, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, site+path, strings.NewReader(body))
	if err != nil {
		return 0, nil, nil, err
	}
	req.Header.Set("Cookie", cookies)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, raw, err
}

// CallSiteJSON checks the status and the expected business result on a running test site.
func CallSiteJSON(t *testing.T, client *http.Client, site, method, path, body, cookies string, success bool) map[string]any {
	t.Helper()
	status, raw, err := Request(t.Context(), client, site, method, path, body, cookies)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil || status != http.StatusOK || out["success"] != success {
		t.Fatalf("%s %s: %d %s (%v)", method, path, status, raw, err)
	}
	return out
}

// CallJSON exercises the supplied router and checks the expected business result.
func CallJSON(t *testing.T, router http.Handler, method, path, body, cookies string, success bool) map[string]any {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Cookie", cookies)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out["success"] != success || rec.Code != http.StatusOK {
		t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body.String())
	}
	return out
}
