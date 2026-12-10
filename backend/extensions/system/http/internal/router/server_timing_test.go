package router

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/transport"
)

func TestServerTimingPreservesFlusherAndSuppressesAuthRoutes(t *testing.T) {
	var routes Routes
	var flusherOK bool

	if err := routes.AddRoute(transport.Route{
		ID:             "GET /api/v1/realtime/sse",
		Method:         http.MethodGet,
		Path:           "/api/v1/realtime/sse",
		OperationOwner: "realtime",
		OperationName:  "sse",
		Handle: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			transport.RecordDatastoreRTT(r.Context(), 1, 5*time.Millisecond)
			fl, ok := w.(http.Flusher)
			flusherOK = ok
			if !ok {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("data: ping\n\n"))
			fl.Flush()
		}),
	}); err != nil {
		t.Fatal(err)
	}
	if err := routes.AddRoute(transport.Route{
		ID:             "POST /api/v1/auth/login",
		Method:         http.MethodPost,
		Path:           "/api/v1/auth/login",
		OperationOwner: "accounts",
		OperationName:  "login",
		Handle: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			transport.RecordDatastoreRTT(r.Context(), 1, 7*time.Millisecond)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		}),
	}); err != nil {
		t.Fatal(err)
	}

	mux, err := routes.Build(nil)
	if err != nil {
		t.Fatal(err)
	}

	// 1. SSE route must preserve http.Flusher and emit Server-Timing.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/realtime/sse", nil))
	if !flusherOK {
		t.Fatalf("expected http.Flusher to be preserved through serverTiming wrapper")
	}
	if rec.Code != http.StatusOK || !rec.Flushed {
		t.Fatalf("expected 200 flushed SSE response, got code=%d flushed=%v", rec.Code, rec.Flushed)
	}
	if got := rec.Header().Get("Server-Timing"); got == "" {
		t.Fatalf("expected Server-Timing header on non-auth route")
	}

	// 2. Unauthenticated /api/v1/auth/* routes must suppress Server-Timing to prevent DB RTT oracle.
	authRec := httptest.NewRecorder()
	mux.ServeHTTP(authRec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil))
	if authRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on auth route, got %d", authRec.Code)
	}
	if got := authRec.Header().Get("Server-Timing"); got != "" {
		t.Fatalf("expected Server-Timing suppressed on /api/v1/auth/*, got %q", got)
	}
}
