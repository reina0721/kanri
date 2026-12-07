package transport_test

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/kernel/operation"
)

func TestCompletionSeesOnlyTheDispatchedRequest(t *testing.T) {
	t.Parallel()
	entry := operation.Info{Owner: "http", Name: "pending", CorrelationID: "request-a"}
	base, cancel := context.WithCancelCause(t.Context())
	scope := transport.BeginRequest(base, entry)
	sibling := transport.BeginRequest(base, operation.Info{CorrelationID: "request-b"})
	annotated := entry
	annotated.TraceLink = "updated-in-pipeline"
	if _, ok := transport.DispatchedOperation(operation.With(scope, annotated)); ok {
		t.Fatal("entry metadata was mistaken for a dispatched route")
	}
	handler := transport.Dispatch(operation.With(scope, annotated), "owner", "matched")
	annotated.Owner, annotated.Name = "owner", "matched"
	if got, ok := transport.DispatchedOperation(operation.With(handler, entry)); !ok || got != annotated {
		t.Fatal("annotation replaced the dispatched identity")
	}
	if _, ok := transport.DispatchedOperation(sibling); ok {
		t.Fatal("dispatch escaped into a sibling request")
	}
	for _, ctx := range []context.Context{handler, transport.CompletionContext(scope)} {
		if got, _ := operation.From(ctx); got != annotated {
			t.Fatal("lost current route metadata", got)
		}
	}
	if got, _ := operation.From(scope); got != entry {
		t.Fatal("immutable operation context was modified")
	}
	if got, _ := operation.From(transport.CompletionContext(sibling)); got.CorrelationID != "request-b" || got.Name != "" {
		t.Fatal("scope escaped into a sibling request")
	}
	cause := errors.New("disconnected")
	cancel(cause)
	if context.Cause(transport.CompletionContext(scope)) != cause {
		t.Fatal("completion lost caller cancellation")
	}
}

func TestCompletionReportsStayWithinRequestAndKeepHighestSeverity(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	active := transport.BeginRequest(ctx, operation.Info{})
	sibling := transport.BeginRequest(ctx, operation.Info{})
	inner := transport.Dispatch(active, "owner", "route")
	for _, kind := range []transport.Result{transport.Succeeded, transport.DependencyFailure, transport.BusinessFailure, transport.ResponseWriteFailure, transport.RecoveredPanic, transport.ResponseWriteFailure, transport.Result(1000)} {
		transport.ReportResult(inner, kind)
	}
	transport.MarkProbe(inner)
	if kind, probe := transport.RequestResult(transport.CompletionContext(active)); kind != transport.RecoveredPanic || !probe {
		t.Fatal(kind, probe)
	}
	transport.ReportResult(ctx, transport.DependencyFailure)
	transport.MarkProbe(ctx)
	for _, untouched := range []context.Context{ctx, sibling} {
		if kind, probe := transport.RequestResult(untouched); kind != transport.Unclassified || probe {
			t.Fatal("result escaped request", kind, probe)
		}
	}
}

type proofRejection struct{ cause error }

func (p proofRejection) Error() string          { panic("public output used the provider's error") }
func (p proofRejection) Unwrap() error          { return p.cause }
func (p proofRejection) BusinessRejected() bool { return true }

type brokenMatcher struct{}

func (brokenMatcher) Error() string { panic("unprintable") }
func (brokenMatcher) Is(error) bool { panic("broken provider") }

func TestFailureProjectsOnlyRecognizedCategories(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want transport.Result
	}{
		{"absent", nil, transport.Unclassified},
		{"ordinary", errors.New("synthetic private message"), transport.DependencyFailure},
		{"explicit refusal", errors.Join(proofRejection{}, nil), transport.BusinessFailure},
		{"shorter child budget", proofRejection{context.DeadlineExceeded}, transport.TimedOut},
		{"child canceled", errors.Join(nil, context.Canceled), transport.Canceled},
		{"malformed provider", brokenMatcher{}, transport.DependencyFailure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := transport.Failure(tc.err); got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
}

func TestCompletionPriorityAcrossFailures(t *testing.T) {
	ordered := []transport.Result{transport.Succeeded, transport.Degraded, transport.BusinessFailure, transport.DependencyFailure, transport.Canceled, transport.TimedOut, transport.EncodingFailure, transport.ResponseWriteFailure, transport.RecoveredPanic}
	for i, higher := range ordered {
		ctx := transport.BeginRequest(t.Context(), operation.Info{})
		transport.ReportResult(ctx, higher)
		for _, lower := range ordered[:i] {
			transport.ReportResult(ctx, lower)
		}
		transport.ReportResult(ctx, transport.Result(1000))
		if got, _ := transport.RequestResult(ctx); got != higher {
			t.Fatalf("got %d after reporting higher priority %d", got, higher)
		}
	}
}
