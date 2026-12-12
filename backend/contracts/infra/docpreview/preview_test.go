package docpreview

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestSentinelErrorsDistinctAndClassified(t *testing.T) {
	if errors.Is(ErrUnsupportedFormat, ErrUnavailable) {
		t.Fatal("sentinel errors must remain distinct")
	}
	cases := []struct {
		err  error
		want string
	}{
		{nil, ""},
		{fmt.Errorf("wrapped: %w", ErrPasswordProtected), ErrorCodePasswordProtected},
		{ErrFileTooLarge, ErrorCodeFileTooLarge},
		{ErrCorruptedArchive, ErrorCodeCorruptedArchive},
		{ErrConversionTimeout, ErrorCodeTimeout},
		{context.DeadlineExceeded, ErrorCodeTimeout},
		{ErrConverterUnavailable, ErrorCodeConverterUnavailable},
		{ErrUnsupportedFormat, ErrorCodeUnsupportedFormat},
		{errors.New("other"), ErrorCodeConversionFailed},
	}
	for _, tc := range cases {
		if got := ClassifyErrorCode(tc.err); got != tc.want {
			t.Fatalf("ClassifyErrorCode(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}

func TestRenderProfileHashChangesWithLayoutSettings(t *testing.T) {
	a := RuntimeSettings{
		ConversionStrategy:             StrategyExternalPreferred,
		EnableExternalFallback:         true,
		ExternalServiceURL:             "http://gotenberg:3000",
		GotenbergLandscapeSpreadsheets: true,
	}
	b := a
	b.GotenbergSinglePageSheets = true
	if a.RenderProfileHash() == "" || a.RenderProfileHash() == b.RenderProfileHash() {
		t.Fatalf("expected distinct profile hashes: a=%q b=%q", a.RenderProfileHash(), b.RenderProfileHash())
	}
}
