package probes

import (
	"context"
	"errors"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/transport"
)

type recorder map[string]transport.Route

func (r recorder) AddRoute(v transport.Route) error { r[v.ID] = v; return nil }
func TestReadyChecksStableOrderAndStopsAtFailure(t *testing.T) {
	c := NewChecks()
	var called []string
	for _, id := range []string{"z", "storage.write", "a"} {
		if err := c.AddProbe(transport.Probe{ID: id, Check: func(context.Context) error {
			called = append(called, id)
			if id == "storage.write" {
				return errors.New("offline")
			}
			return nil
		}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.AddProbe(transport.Probe{ID: "a", Check: func(context.Context) error { return nil }}); err == nil {
		t.Fatal("accepted duplicate check")
	}
	r := recorder{}
	if err := RegisterHTTP(r, c); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/healthz", "/readyz"} {
		v := r["GET "+path]
		if v.OperationOwner != "probes" || v.Path != path {
			t.Fatal(v)
		}
		w := httptest.NewRecorder()
		v.Handle.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if path == "/healthz" && (w.Code != 200 || len(called) != 0) || path == "/readyz" && (w.Code != 503 || !slices.Equal(called, []string{"a", "storage.write"})) {
			t.Fatal(w.Code, called)
		}
	}
}
