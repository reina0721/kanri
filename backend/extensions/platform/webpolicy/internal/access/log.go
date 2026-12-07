package access

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/felixge/httpsnoop"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/contracts/transport"
)

func AccessLog(log *slog.Logger) func(http.Handler) http.Handler {
	return Observe(log, nil)
}

func Observe(log *slog.Logger, observer telemetry.Observer) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			logRequest := log.Enabled(ctx, slog.LevelInfo)
			if !logRequest && observer == nil {
				next.ServeHTTP(w, r)
				return
			}
			var end func(error)
			if observer != nil {
				ctx = observer.Extract(ctx, r.RemoteAddr, r.Header.Get("Traceparent"))
				ctx, end = observer.Start(ctx, "http.server")
				observer.Active(ctx, "http.server", 1)
				defer observer.Active(ctx, "http.server", -1)
				w = observeWriteErrors(w, ctx)
				r = r.WithContext(ctx)
			}
			m := httpsnoop.CaptureMetrics(next, w, r)
			ctx = transport.CompletionContext(ctx)
			method := methodName(r.Method)
			if logRequest {
				log.InfoContext(ctx, "http request", "method", method, "status", m.Code, "duration", m.Duration)
			}
			if observer != nil {
				result, probe := transport.RequestResult(ctx)
				outcome, reason := classify(ctx, result, m.Code)
				if probe {
					method = "probe"
					if reason == nil {
						reason = telemetry.ErrRoutineProbe
					}
				}
				observer.Record(ctx, telemetry.Sample{Signal: "http.server", Operation: method, Outcome: outcome, Duration: m.Duration})
				end(reason)
			}
		})
	}
}

var failed = errors.New("HTTP operation failed")

func classify(ctx context.Context, result transport.Result, status int) (string, error) {
	switch {
	case result == transport.RecoveredPanic:
		return "panic", failed
	case result == transport.ResponseWriteFailure:
		return "write_error", failed
	case result == transport.EncodingFailure:
		return "encode_error", failed
	case result == transport.TimedOut:
		return "timeout", context.DeadlineExceeded
	case result == transport.Canceled || errors.Is(ctx.Err(), context.Canceled):
		return "canceled", context.Canceled
	case errors.Is(ctx.Err(), context.DeadlineExceeded) || status == http.StatusGatewayTimeout:
		return "timeout", context.DeadlineExceeded
	case status >= 500 || result == transport.DependencyFailure:
		return "server_error", failed
	case status >= 400:
		return "client_error", failed
	case result == transport.BusinessFailure:
		return "business_failure", nil
	case result == transport.Degraded && status >= 200 && status < 300:
		return "degraded", nil
	case result == transport.Succeeded:
		return "ok", nil
	default:
		return "completed", nil
	}
}

// Unknown method names originate from the request line and may contain arbitrary data.
func methodName(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodConnect, http.MethodOptions, http.MethodTrace:
		return method
	default:
		return "OTHER"
	}
}
