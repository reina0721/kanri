package access

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/transport"
	recovery "github.com/reina0721/kanri/backend/extensions/platform/webpolicy/internal/recover"
)

func TestDegradedCompletionRetainsWireAndContextPriority(t *testing.T) {
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tc := range []struct {
		ctx    context.Context
		status int
		want   string
		fail   bool
	}{
		{t.Context(), 200, "degraded", false},
		{t.Context(), 299, "degraded", false},
		{t.Context(), 302, "completed", false},
		{t.Context(), 403, "client_error", true},
		{t.Context(), 503, "server_error", true},
		{t.Context(), 504, "timeout", true},
		{canceled, 200, "canceled", true},
	} {
		result, err := classify(tc.ctx, transport.Degraded, tc.status)
		if result != tc.want || (err != nil) != tc.fail {
			t.Fatalf("status %d returned %s, want %s", tc.status, result, tc.want)
		}
	}
}

type testObserver struct {
	telemetry.Observer
	active int64
}

func (testObserver) Extract(ctx context.Context, _, _ string) context.Context { return ctx }
func (testObserver) Start(ctx context.Context, _ string) (context.Context, func(error)) {
	return ctx, func(error) {}
}
func (o *testObserver) Active(_ context.Context, _ string, delta int64) { o.active += delta }
func (testObserver) Record(context.Context, telemetry.Sample)           {}

func TestObservationReleasesActiveGaugeOnPanicAndCancel(t *testing.T) {
	obs := &testObserver{}
	h := Observe(slog.New(slog.DiscardHandler), obs)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if obs.active != 1 {
			t.Fatal("expected active gauge 1")
		}
		panic("boom")
	}))
	func() {
		defer func() { _ = recover() }()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	}()
	if obs.active != 0 {
		t.Fatalf("active gauge leaked: %d", obs.active)
	}
}

func TestPanicAndAccessLog(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&output, nil))
	h := AccessLog(logger)(recovery.Recover(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { panic("private-panic-value") })))
	r := httptest.NewRequest("POST", "/route?key=private-token", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 500 || !strings.Contains(w.Body.String(), `"http.internal_error"`) || strings.Contains(w.Body.String(), "private") || strings.Contains(output.String(), "private") || !strings.Contains(output.String(), `"status":500`) {
		t.Fatal(w.Code, w.Body, output.String())
	}
}

func TestAccessLogPreservesResponseWriterCapabilities(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&output, nil))
	h := AccessLog(logger)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		} else {
			t.Error("wrapped writer lost flushing")
		}
	}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/path?secret=private", nil))
	if !w.Flushed || strings.Contains(output.String(), "private") || !strings.Contains(output.String(), "status=200") {
		t.Fatal(w.Flushed, output.String())
	}
}

func TestObservePreservesResponseControllerDeadlines(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&output, nil))
	obs := &testObserver{}
	var readErr, writeErr error

	h := Observe(logger, obs)(recovery.Recover(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		readErr = rc.SetReadDeadline(time.Now().Add(2 * time.Minute))
		writeErr = rc.SetWriteDeadline(time.Now().Add(2 * time.Minute))
		w.WriteHeader(http.StatusOK)
	})))

	srv := httptest.NewServer(h)
	defer srv.Close()

	resp, err := srv.Client().Get(srv.URL + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unexpected status %d", resp.StatusCode)
	}
	if readErr != nil || writeErr != nil {
		t.Fatalf("ResponseController deadlines broken by Observe/Recover middleware: readErr=%v writeErr=%v", readErr, writeErr)
	}
}
