package host

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// timed bounds the wait, never pretending a callback that ignored cancellation has completed.
func timed(ctx context.Context, limit time.Duration, fn StopFunc) (err error, pending bool) {
	if err := ctx.Err(); err != nil {
		return err, true
	}
	if limit > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, limit)
		defer cancel()
	}
	result := make(chan error, 1)
	go func() { result <- protected(func() error { return fn(ctx) }) }()
	select {
	case err := <-result:
		return err, false
	case <-ctx.Done():
		select {
		case err := <-result:
			return err, false
		default:
			return context.Cause(ctx), true
		}
	}
}

func (a *App) drainContext(source context.Context, rollback bool) (context.Context, context.CancelFunc) {
	if rollback && a.options.RollbackContext != nil {
		return a.options.RollbackContext(source)
	}
	deadline := time.Now().Add(a.options.ShutdownTimeout)
	if d, ok := source.Deadline(); ok && !rollback && d.Before(deadline) {
		deadline = d
	}
	return context.WithDeadline(context.WithoutCancel(source), deadline)
}

func (a *App) drain(source context.Context, primary error, rollback bool) {
	ctx, cancel := a.drainContext(source, rollback)
	defer cancel()
	var errs []error
	if primary != nil {
		errs = append(errs, primary)
	}
	blocked := map[string]bool{}
	var releaseFailed bool
	a.mu.Lock()
	a.stopping = true
	for _, n := range a.order {
		n.state = "Quiescing"
	}
	a.mu.Unlock()
	for i := len(a.order) - 1; i >= 0; i-- {
		n := a.order[i]
		if n.pending != nil {
			select {
			case err := <-n.pending:
				if err != nil {
					errs = append(errs, fmt.Errorf("host: owner %s node %s interrupted callback: %w", n.owner, n.unit.ID, err))
				}
			case <-ctx.Done():
				errs = append(errs, fmt.Errorf("host: owner %s node %s startup callback still active: %w", n.owner, n.unit.ID, context.Cause(ctx)))
				a.mark(n.unit.ID, a.before, blocked)
			}
		}
		if !n.attemptedStart || n.unit.Quiesce == nil {
			continue
		}
		err, _ := timed(ctx, a.options.CallbackTimeout, n.unit.Quiesce)
		if err != nil {
			errs = append(errs, fmt.Errorf("host: owner %s node %s Quiesce: %w", n.owner, n.unit.ID, err))
			a.mu.Lock()
			n.health = fmt.Sprintf("failed: owner %s Quiesce %s", n.owner, failureCategory(err))
			a.mu.Unlock()
			// A returned error also leaves the state of previously accepted work unknown.
			// Continue quiescing the other nodes, but retain this node's prerequisites.
			a.mark(n.unit.ID, a.before, blocked)
		}
	}
	a.taskCancel(context.Canceled)
	a.mu.Lock()
	idle := a.idle
	a.state = "Stopping"
	a.mu.Unlock()
	select {
	case <-idle:
	case <-ctx.Done():
	}
	a.mu.Lock()
	active := slices.SortedFunc(maps.Keys(a.tasks), func(a, b taskID) int {
		if a.node != b.node {
			return strings.Compare(a.node, b.node)
		}
		return strings.Compare(a.name, b.name)
	})
	for _, task := range active {
		a.mark(task.node, a.before, blocked)
		errs = append(errs, fmt.Errorf("host: owner %s node %s task %s still active: %w", a.nodes[task.node].owner, task.node, task.name, context.Cause(ctx)))
	}
	a.mu.Unlock()
	// All Start entries were appended after the global initialization barrier. Reversing
	// acquisition order therefore walks Start, then Init, reverse-topologically and LIFO.
	for i := len(a.resources) - 1; i >= 0; i-- {
		r := a.resources[i]
		meta := r.record
		if blocked[meta.Node] || ctx.Err() != nil {
			releaseFailed = true
			a.mu.Lock()
			r.record.Status = "retained"
			a.mu.Unlock()
			err := ctx.Err()
			if err == nil {
				err = errors.New("dependent still active")
			}
			errs = append(errs, fmt.Errorf("host: owner %s node %s %s resource %s retained: %w", meta.Owner, meta.Node, meta.Phase, meta.Name, err))
			continue
		}
		a.mu.Lock()
		r.record.Status = "releasing"
		a.mu.Unlock()
		err, active := timed(ctx, a.options.CallbackTimeout, r.close)
		status := "released"
		if err != nil {
			status = "failed"
			releaseFailed = true
			errs = append(errs, fmt.Errorf("host: owner %s node %s %s close %s: %w", meta.Owner, meta.Node, meta.Phase, meta.Name, err))
		}
		if active {
			status = "outstanding"
			a.mark(meta.Node, a.before, blocked)
		}
		a.mu.Lock()
		r.record.Status = status
		if err != nil {
			a.nodes[meta.Node].health = fmt.Sprintf("failed: owner %s %s close %s %s", meta.Owner, meta.Phase, meta.Name, failureCategory(err))
		}
		r.close = nil
		a.mu.Unlock()
	}
	a.runCancel(context.Canceled)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.fatal != nil && !errors.Is(primary, a.fatal) {
		errs = append([]error{a.fatal}, errs...)
	}
	errs = append(errs, a.taskErrors...)
	if releaseFailed || len(blocked) > 0 {
		errs = append(errs, ErrCleanupIncomplete)
	}
	a.result = errors.Join(errs...)
	a.state = "Stopped"
	for _, n := range a.order {
		n.state = "Stopped"
		if blocked[n.unit.ID] {
			if n.health == "ready" || n.health == "pending" {
				n.health = fmt.Sprintf("unresolved: owner %s Stop active user", n.owner)
			}
		} else if n.health == "ready" || n.health == "pending" {
			n.health = "stopped"
		}
	}
	close(a.done)
}
