package docpreview

import (
	"errors"
	"testing"
)

func TestSentinelErrorsDistinct(t *testing.T) {
	if errors.Is(ErrUnsupportedFormat, ErrUnavailable) {
		t.Fatal("sentinel errors must remain distinct")
	}
}
