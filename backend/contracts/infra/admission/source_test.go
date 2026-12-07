package admission_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/admission"
)

func TestCapturedSourceIsPrivateToTheProducingInstance(t *testing.T) {
	one, two := admission.NewSourceScope(), admission.NewSourceScope()
	base, cancel := context.WithCancel(t.Context())
	defer cancel()
	seen := admission.Source{Peer: netip.MustParseAddr("192.0.2.4"), Origin: admission.AbsentOrigin}
	ctx := one.Capture(base, seen)
	other := two.Capture(ctx, admission.Source{Origin: admission.TrustedOrigin})
	if got, ok := one.From(other); !ok || got != seen {
		t.Fatal("another classifier replaced the genuine source")
	}
	if _, ok := two.From(ctx); ok {
		t.Fatal("independent stamps were interchangeable")
	}
	var zero admission.SourceScope
	if _, ok := one.From(zero.Capture(base, seen)); ok {
		t.Fatal("an uninitialized scope produced provenance")
	}
	cancel()
	if other.Err() != context.Canceled {
		t.Fatal("capturing source lost parent cancellation")
	}
}
