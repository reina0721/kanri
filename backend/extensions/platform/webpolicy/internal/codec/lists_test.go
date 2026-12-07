package codec

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/extensions/platform/webpolicy/internal/responder"
)

func TestRunBoundedGuardsConcurrencyAndReleasesSlots(t *testing.T) {
	l := NewLists(ListSettings{Active: 1, Waiting: 1})
	resp := responder.New()
	begin, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	go func() {
		defer close(done)
		l.RunBounded(httptest.NewRecorder(), req, resp, func() { close(begin); <-release })
	}()
	<-begin

	ctx, cancel := context.WithCancel(t.Context())
	queued := make(chan struct{})
	wQueued := httptest.NewRecorder()
	go func() {
		defer close(queued)
		l.RunBounded(wQueued, req.WithContext(ctx), resp, func() { t.Error("canceled handler ran") })
	}()
	deadline := time.Now().Add(time.Second)
	for len(l.waiting) != 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}

	full := httptest.NewRecorder()
	l.RunBounded(full, req, resp, func() { t.Fatal("overflow handler ran") })
	if full.Code != http.StatusServiceUnavailable || !strings.Contains(full.Body.String(), `"http.service_unavailable"`) {
		t.Fatalf("unexpected overflow response: %d %s", full.Code, full.Body.String())
	}

	cancel()
	<-queued
	if wQueued.Code != http.StatusServiceUnavailable || len(l.waiting) != 0 {
		t.Fatalf("canceled claim leaked: %d waiting=%d", wQueued.Code, len(l.waiting))
	}

	close(release)
	<-done
	if len(l.active) != 0 {
		t.Fatalf("active slot leaked: %d", len(l.active))
	}

	defer func() {
		if recover() == nil || len(l.active) != 0 {
			t.Error("panic leaked list slot")
		}
	}()
	l.RunBounded(httptest.NewRecorder(), req, resp, func() { panic("aborted") })
}

type listSection map[string]string

func (s listSection) Lookup(k string) (string, bool) { v, ok := s[k]; return v, ok }

func TestCompleteListLimitsValidateBeforeReads(t *testing.T) {
	for _, bad := range []listSection{{"WEBPOLICY_LIST_ACTIVE": "129"}, {"WEBPOLICY_LIST_WAITING": "-1"}, {"WEBPOLICY_LIST_ACTIVE": "text"}} {
		if _, err := LoadLists(t.Context(), bad); err == nil {
			t.Fatal("invalid list budget accepted")
		}
	}
	cfg, err := LoadLists(t.Context(), listSection{})
	if err != nil || cfg.Active != 8 || cfg.Waiting != 128 {
		t.Fatal(cfg, err)
	}
	unbounded, err := LoadLists(t.Context(), listSection{"WEBPOLICY_LIST_ACTIVE": "0"})
	if err != nil {
		t.Fatal(err)
	}
	var ran bool
	NewLists(unbounded).RunBounded(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil), responder.New(), func() { ran = true })
	if !ran {
		t.Fatal("zero active limit should bypass bound")
	}
}
