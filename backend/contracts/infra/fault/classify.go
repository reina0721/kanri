package fault

import (
	"context"
	"errors"
)

// Kind categorizes a private dependency error without formatting it.
type Kind uint8

const (
	NoFailure Kind = iota
	Dependency
	Rejected
	Canceled
	TimedOut
)

func Classify(err error) (kind Kind) {
	if err == nil {
		return NoFailure
	}
	// Is, As, Unwrap and BusinessRejected may be implemented by an external provider.
	defer func() {
		if recover() != nil {
			kind = Dependency
		}
	}()
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return TimedOut
	case errors.Is(err, context.Canceled):
		return Canceled
	}
	if rejection, ok := errors.AsType[interface {
		error
		BusinessRejected() bool
	}](err); ok && rejection.BusinessRejected() {
		return Rejected
	}
	return Dependency
}
