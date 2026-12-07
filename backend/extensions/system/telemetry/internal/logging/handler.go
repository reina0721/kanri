package logging

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/reina0721/kanri/backend/kernel/operation"
)

type label struct{ owner, name string }
type operations map[label]struct{}

// Output owns an instance's policy and level. Writes go directly to its
// borrowed writer. There is no logging goroutine, queue or writer to close.
type Output struct {
	sink    slog.Handler
	level   slog.LevelVar
	labels  atomic.Pointer[operations]
	regMu   sync.Mutex
	pending operations
	owners  map[string]struct{}
}

func New(w io.Writer, level slog.Level) *Output {
	out := new(Output)
	out.level.Set(level)
	out.sink = slog.NewJSONHandler(w, &slog.HandlerOptions{Level: &out.level})
	return out
}

func (o *Output) Logger() *slog.Logger { return slog.New(handler{output: o}) }

// SetLevel belongs to the owning extension. Consumer loggers only carry a
// handler and cannot use it to change the level.
func (o *Output) SetLevel(level slog.Level) error {
	switch level {
	case slog.LevelDebug, slog.LevelInfo, slog.LevelWarn, slog.LevelError:
		o.level.Set(level)
		return nil
	default:
		return errors.New("unsupported log level")
	}
}

// FreezeOperations seals operation registration into an immutable read-only
// table even in profiles without an HTTP unit.
func (o *Output) FreezeOperations() {
	if o.labels.Load() != nil {
		return
	}
	o.regMu.Lock()
	defer o.regMu.Unlock()
	if o.labels.Load() != nil {
		return
	}
	frozen := o.pending
	if frozen == nil {
		frozen = make(operations)
	}
	o.labels.Store(&frozen)
	o.pending = nil
	o.owners = nil
}

type handler struct {
	output  *Output
	bound   fields
	grouped bool
}

// RegisterOperations takes a single immutable copy while the route owner is
// binding the profile. Callers cannot grant a label by supplying record attrs.
func (h handler) RegisterOperations(in []operation.Info) error {
	return h.RegisterOperationsForOwner("default", in)
}

// RegisterOperationsForOwner permits distinct transport listener owners
// (for example system.http.accept and system.http.stream) to each register
// their static routes at most once during binding before FreezeOperations seals
// the allowlist at host initialization.
func (h handler) RegisterOperationsForOwner(owner string, in []operation.Info) error {
	if owner == "" || h.output.labels.Load() != nil {
		return errors.New("log operation labels already sealed")
	}
	h.output.regMu.Lock()
	defer h.output.regMu.Unlock()
	if h.output.labels.Load() != nil {
		return errors.New("log operation labels already sealed")
	}
	if h.output.owners == nil {
		h.output.owners = make(map[string]struct{})
	}
	if _, exists := h.output.owners[owner]; exists {
		return errors.New("log operation labels already sealed")
	}
	if h.output.pending == nil {
		h.output.pending = make(operations, len(in))
	}
	for _, info := range in {
		if validLabel(info.Owner, 128) && validLabel(info.Name, 256) {
			h.output.pending[label{info.Owner, info.Name}] = struct{}{}
		}
	}
	h.output.owners[owner] = struct{}{}
	return nil
}

func validLabel(value string, limit int) bool {
	if value == "" || len(value) > limit {
		return false
	}
	for _, c := range value {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == ' ', c == '.', c == '-', c == '_', c == '/', c == ':', c == '*', c == '{', c == '}':
		default:
			return false
		}
	}
	return true
}

func (h handler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.output.sink.Enabled(ctx, level)
}

func (h handler) Handle(ctx context.Context, input slog.Record) error {
	h.output.FreezeOperations()
	msg, category := event(input.Message)
	r := slog.NewRecord(input.Time, input.Level, msg, 0)
	r.AddAttrs(slog.String("category", category))
	if ctx != nil {
		if info, ok := operation.From(ctx); ok {
			if len(info.Owner) <= 128 && len(info.Name) <= 256 {
				if _, ok := (*h.output.labels.Load())[label{info.Owner, info.Name}]; ok {
					r.AddAttrs(slog.String("owner", info.Owner), slog.String("operation", info.Name))
				}
			}
			if validID(info.CorrelationID) {
				r.AddAttrs(slog.String("correlation_id", info.CorrelationID))
			}
			if validID(info.TraceLink) {
				r.AddAttrs(slog.String("trace_id", info.TraceLink))
			}
		}
	}
	f := h.bound
	if !h.grouped {
		budget := maxAttrs
		input.Attrs(func(a slog.Attr) bool {
			f.collect(a, &budget, 0)
			return budget > 0
		})
	}
	f.appendTo(&r, msg)
	return h.output.sink.Handle(ctx, r)
}

func (h handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if !h.grouped {
		budget := maxAttrs
		for _, a := range attrs {
			h.bound.collect(a, &budget, 0)
			if budget == 0 {
				break
			}
		}
	}
	return h
}

func (h handler) WithGroup(name string) slog.Handler {
	// Current event contracts contain only top-level fields. Never retain a
	// caller-supplied group name or evaluate values nested inside that group.
	h.grouped = h.grouped || name != ""
	return h
}

func validID(id string) bool {
	if len(id) != 32 {
		return false
	}
	nonzero := false
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
		nonzero = nonzero || c != '0'
	}
	return nonzero
}
