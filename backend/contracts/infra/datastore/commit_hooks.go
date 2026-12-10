package datastore

import (
	"context"
	"sync"
)

type commitHooksKey struct{}

type commitHooks struct {
	mu  sync.Mutex
	fns []func()
}

// CommitScope tracks post-commit callbacks for an outermost WithinTx boundary.
// Nested transactions reuse the outer scope (owned == false) so callbacks only
// execute once the outermost transaction commits cleanly.
type CommitScope struct {
	hooks *commitHooks
	owned bool
}

// BeginCommitScope ensures ctx carries a post-commit hook collector.
// Drivers should call BeginCommitScope at the outermost WithinTx boundary,
// invoke Reset before retrying a transaction attempt, and invoke Commit strictly
// after the underlying database commit succeeds and any transaction lock is released.
func BeginCommitScope(ctx context.Context) (context.Context, CommitScope) {
	if ctx != nil {
		if existing, ok := ctx.Value(commitHooksKey{}).(*commitHooks); ok && existing != nil {
			return ctx, CommitScope{hooks: existing, owned: false}
		}
	}
	h := &commitHooks{}
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, commitHooksKey{}, h), CommitScope{hooks: h, owned: true}
}

// Reset discards callbacks queued during a failed attempt before retrying a transaction.
func (s CommitScope) Reset() {
	if !s.owned || s.hooks == nil {
		return
	}
	s.hooks.mu.Lock()
	s.hooks.fns = s.hooks.fns[:0]
	s.hooks.mu.Unlock()
}

// Commit invokes all queued callbacks in FIFO order when this scope owns the
// outermost transaction boundary.
func (s CommitScope) Commit() {
	if !s.owned || s.hooks == nil {
		return
	}
	s.hooks.mu.Lock()
	fns := append([]func(){}, s.hooks.fns...)
	s.hooks.fns = nil
	s.hooks.mu.Unlock()
	for _, fn := range fns {
		if fn != nil {
			fn()
		}
	}
}

// AfterCommit runs fn immediately when ctx is not inside a transaction, or defers
// execution until the outermost WithinTx commits successfully. Callbacks are
// discarded if the transaction rolls back.
func AfterCommit(ctx context.Context, fn func()) {
	if fn == nil {
		return
	}
	if ctx != nil {
		if h, ok := ctx.Value(commitHooksKey{}).(*commitHooks); ok && h != nil {
			h.mu.Lock()
			h.fns = append(h.fns, fn)
			h.mu.Unlock()
			return
		}
	}
	fn()
}
