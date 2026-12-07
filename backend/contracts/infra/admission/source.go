package admission

import (
	"context"
	"net/netip"
)

// Origin is an ingress classification. The zero value is unproven.
type Origin uint8

const (
	AbsentOrigin Origin = iota + 1
	TrustedOrigin
	CrossOrigin
)

type Source struct {
	Peer   netip.Addr
	Origin Origin
}

type sourceStamp struct{ _ byte }

// SourceScope belongs to a single policy instance. A constructor call cannot
// reproduce another instance's private stamp. Context carries only Source.
type SourceScope struct{ stamp *sourceStamp }

func NewSourceScope() SourceScope { return SourceScope{new(sourceStamp)} }

func (s SourceScope) Capture(ctx context.Context, v Source) context.Context {
	if s.stamp == nil {
		return ctx
	}
	return context.WithValue(ctx, s.stamp, v)
}

func (s SourceScope) From(ctx context.Context) (Source, bool) {
	if s.stamp == nil {
		return Source{}, false
	}
	v, ok := ctx.Value(s.stamp).(Source)
	return v, ok
}
