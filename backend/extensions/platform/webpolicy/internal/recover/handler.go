package recover

import (
	"io"
	"log/slog"
	"net/http"

	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/platform/webpolicy/internal/locales"
	"github.com/reina0721/kanri/backend/extensions/platform/webpolicy/internal/responder"
	"github.com/unrolled/recovery"
)

func Recover(log *slog.Logger) func(http.Handler) http.Handler {
	mw := recovery.New(recovery.Options{Out: io.Discard})
	mw.SetPanicHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		transport.ReportResult(r.Context(), transport.RecoveredPanic)
		log.ErrorContext(transport.CompletionContext(r.Context()), "request panicked")
		transport.WriteError(responder.New(), w, r, locales.Catalog(), http.StatusInternalServerError, "http.internal_error", nil)
	}))
	return mw.Handler
}
