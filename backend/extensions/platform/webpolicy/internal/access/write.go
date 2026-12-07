package access

import (
	"context"
	"io"
	"net/http"

	"github.com/felixge/httpsnoop"
	"github.com/reina0721/kanri/backend/contracts/transport"
)

// The timer in CaptureMetrics remains shared by logs and metrics. These hooks
// only watch the result of actual writes and preserve optional writer interfaces.
func observeWriteErrors(w http.ResponseWriter, ctx context.Context) http.ResponseWriter {
	failed := func() { transport.ReportResult(ctx, transport.ResponseWriteFailure) }
	return httpsnoop.Wrap(w, httpsnoop.Hooks{
		Write: func(next httpsnoop.WriteFunc) httpsnoop.WriteFunc {
			return func(p []byte) (int, error) {
				n, err := next(p)
				if err != nil || n < len(p) {
					failed()
				}
				return n, err
			}
		},
		WriteString: func(next httpsnoop.WriteStringFunc) httpsnoop.WriteStringFunc {
			return func(s string) (int, error) {
				n, err := next(s)
				if err != nil || n < len(s) {
					failed()
				}
				return n, err
			}
		},
		ReadFrom: func(next httpsnoop.ReadFromFunc) httpsnoop.ReadFromFunc {
			return func(r io.Reader) (int64, error) {
				n, err := next(r)
				if err != nil {
					failed()
				}
				return n, err
			}
		},
		FlushError: func(next httpsnoop.FlushErrorFunc) httpsnoop.FlushErrorFunc {
			return func() error {
				err := next()
				if err != nil {
					failed()
				}
				return err
			}
		},
	})
}
