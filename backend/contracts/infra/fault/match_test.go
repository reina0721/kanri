package fault_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/fault"
)

type reason struct{}

func (*reason) Error() string { return "approved reason" }

type malformed struct{}

func (malformed) Error() string { panic("unprintable") }
func (malformed) Is(error) bool { panic("broken matcher") }
func (malformed) As(dst any) bool {
	*dst.(**reason) = &reason{}
	panic("broken adapter")
}

func TestExternalMatching(t *testing.T) {
	cause := &reason{}
	err := errors.Join(errors.New("unrelated"), fmt.Errorf("wrapped: %w", cause))
	if !fault.Is(err, cause) {
		t.Fatal("lost a wrapped, joined cause")
	}
	if got, ok := fault.As[*reason](err); !ok || got != cause {
		t.Fatal("lost a wrapped typed cause")
	}
	if fault.Is(malformed{}, cause) {
		t.Fatal("accepted a malformed provider claim")
	}
	if got, ok := fault.As[*reason](malformed{}); ok || got != nil {
		t.Fatal("published a partial result after a provider panic")
	}
}
