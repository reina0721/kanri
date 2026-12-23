package store

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/api"
)

func TestIsTransientBlobWriteError(t *testing.T) {
	transient := []error{
		io.EOF,
		io.ErrUnexpectedEOF,
		context.DeadlineExceeded,
		objectstore.ErrTimeout,
		objectstore.ErrUnavailable,
		errors.New("write tcp: connection reset by peer"),
		errors.New("write tcp: broken pipe"),
	}
	for _, err := range transient {
		if !isTransientBlobWriteError(err) {
			t.Errorf("expected %v to be classified as transient retryable write error", err)
		}
	}

	nonTransient := []error{
		nil,
		context.Canceled,
		objectstore.ErrAccessDenied,
		objectstore.ErrEntityTooLarge,
		objectstore.ErrEntityTooSmall,
		objectstore.ErrStorageFull,
		objectstore.ErrInvalidKey,
		api.ErrIngestionBlocked,
		api.ErrQuarantined,
	}
	for _, err := range nonTransient {
		if isTransientBlobWriteError(err) {
			t.Errorf("expected %v NOT to be retried as transient write error", err)
		}
	}
}
