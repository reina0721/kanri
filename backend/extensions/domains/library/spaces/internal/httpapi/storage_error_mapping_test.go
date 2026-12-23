package httpapi

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

func TestMapErrStorageAndIngestionDiagnostics(t *testing.T) {
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	h := Handlers{Responder: stubResponder{}, Logger: logger}

	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantLogSub string
	}{
		{
			name: "s3 access denied surfaces 403 and upstream code",
			err: &objectstore.StorageError{
				Sentinel:        objectstore.ErrAccessDenied,
				Driver:          "s3",
				Operation:       "PutObject",
				HTTPStatus:      403,
				UpstreamCode:    "AccessDenied",
				UpstreamMessage: "bucket write denied",
			},
			wantStatus: http.StatusForbidden,
			wantCode:   "spaces.storage_access_denied",
			wantLogSub: "AccessDenied",
		},
		{
			name: "s3 timeout surfaces 504",
			err: &objectstore.StorageError{
				Sentinel:     objectstore.ErrTimeout,
				Driver:       "s3",
				Operation:    "PutObject",
				HTTPStatus:   504,
				UpstreamCode: "RequestTimeout",
			},
			wantStatus: http.StatusGatewayTimeout,
			wantCode:   "spaces.storage_timeout",
			wantLogSub: "RequestTimeout",
		},
		{
			name:       "context deadline exceeded surfaces 504",
			err:        context.DeadlineExceeded,
			wantStatus: http.StatusGatewayTimeout,
			wantCode:   "spaces.storage_timeout",
			wantLogSub: "deadline exceeded",
		},
		{
			name: "s3 storage full surfaces 507",
			err: &objectstore.StorageError{
				Sentinel:     objectstore.ErrStorageFull,
				Driver:       "s3",
				Operation:    "PutObject",
				HTTPStatus:   507,
				UpstreamCode: "InsufficientStorage",
			},
			wantStatus: http.StatusInsufficientStorage,
			wantCode:   "spaces.storage_full",
			wantLogSub: "InsufficientStorage",
		},
		{
			name:       "ingestion blocked surfaces 422",
			err:        api.ErrIngestionBlocked,
			wantStatus: http.StatusUnprocessableEntity,
			wantCode:   "spaces.ingestion_blocked",
		},
		{
			name:       "quarantined surfaces 422",
			err:        api.ErrQuarantined,
			wantStatus: http.StatusUnprocessableEntity,
			wantCode:   "spaces.quarantined",
		},
		{
			name:       "unknown error logs structured diagnostic before 503",
			err:        errors.New("seaweedfs dial tcp 10.0.0.5:8333: connection refused"),
			wantStatus: http.StatusServiceUnavailable,
			wantCode:   "spaces.unavailable",
			wantLogSub: "connection refused",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logBuf.Reset()
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPut, "/api/v1/spaces/sp-1/nodes/nd-1/content", nil)
			h.mapErr(w, r, tc.err)
			if w.Code != tc.wantStatus {
				t.Fatalf("status=%d want %d body=%s", w.Code, tc.wantStatus, w.Body.String())
			}
			if !strings.Contains(w.Body.String(), tc.wantCode) {
				t.Fatalf("body=%s missing expected code %q", w.Body.String(), tc.wantCode)
			}
			if tc.wantLogSub != "" && !strings.Contains(logBuf.String(), tc.wantLogSub) {
				t.Fatalf("log=%q missing %q", logBuf.String(), tc.wantLogSub)
			}
		})
	}
}
