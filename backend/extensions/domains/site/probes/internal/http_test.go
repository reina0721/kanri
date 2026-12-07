package internal

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPublicRoutesAndProbes(t *testing.T) {
	w := httptest.NewRecorder()
	Live(w, httptest.NewRequest("GET", "/healthz", nil))
	if w.Code != 200 || w.Body.String() != `{"status":"ok"}` {
		t.Fatal(w.Code, w.Body.String())
	}
	var dbErr error
	ready := Ready(func(ctx context.Context) error {
		d, ok := ctx.Deadline()
		if !ok || time.Until(d) > 2*time.Second {
			t.Error("missing readiness deadline")
		}
		return dbErr
	})
	for _, tc := range []struct {
		err    error
		status int
		body   string
	}{{nil, 200, `{"status":"ready"}`}, {errors.New("offline"), 503, `{"status":"unavailable"}`}} {
		dbErr = tc.err
		w = httptest.NewRecorder()
		ready(w, httptest.NewRequest("GET", "/readyz", nil))
		if w.Code != tc.status || w.Body.String() != tc.body || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(w.Code, w.Body.String(), w.Header())
		}
	}
}
