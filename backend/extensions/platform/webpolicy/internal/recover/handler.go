package recover

import (
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/platform/webpolicy/internal/locales"
	"github.com/reina0721/kanri/backend/extensions/platform/webpolicy/internal/responder"
)

func Recover(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				rec := recover()
				if rec == nil {
					return
				}
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				transport.ReportResult(r.Context(), transport.RecoveredPanic)
				attrs := []any{
					slog.String("method", r.Method),
					slog.String("panicType", fmt.Sprintf("%T", rec)),
				}
				if site := panicOriginSite(); site != "" {
					attrs = append(attrs, slog.String("panicSite", site))
				}
				log.ErrorContext(transport.CompletionContext(r.Context()), "request panicked", attrs...)
				transport.WriteError(responder.New(), w, r, locales.Catalog(), http.StatusInternalServerError, "http.internal_error", nil)
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// panicOriginSite returns the first non-runtime, non-recover call frame in compact
// "pkgdir/file.go:line" form without leaking request paths, query strings, or panic values.
func panicOriginSite() string {
	var pcs [32]uintptr
	n := runtime.Callers(1, pcs[:])
	if n == 0 {
		return ""
	}
	frames := runtime.CallersFrames(pcs[:n])
	for {
		fr, more := frames.Next()
		if fr.File != "" &&
			!strings.HasPrefix(fr.Function, "runtime.") &&
			!strings.HasSuffix(fr.Function, "/recover.panicOriginSite") &&
			!strings.Contains(fr.Function, "/recover.Recover.") {
			dir := filepath.Base(filepath.Dir(fr.File))
			base := filepath.Base(fr.File)
			return dir + "/" + base + ":" + strconv.Itoa(fr.Line)
		}
		if !more {
			break
		}
	}
	return ""
}
