// Package host runs an explicitly ordered plan and owns its tasks and resources.
package host

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/kernel/graph"
)

type StopFunc func(context.Context) error
type ResourceScope interface {
	Defer(name string, close StopFunc) error
}
type TaskScope interface {
	Go(name string, critical bool, run func(context.Context) error) error
}
type Step func(context.Context, ResourceScope, TaskScope) error
type Unit struct {
	ID string
	// InitBudget is the preparation time reserved by this owner. A delivery
	// can include these reservations when setting its overall Start deadline.
	InitBudget  time.Duration
	Init, Start Step
	Quiesce     StopFunc
}
type Edge = graph.Edge
type Plan struct {
	Units []Unit
	Edges []Edge
}
type Options struct {
	// ShutdownTimeout bounds the whole drain; CallbackTimeout optionally limits each quiesce and release.
	ShutdownTimeout, CallbackTimeout time.Duration
	// RollbackContext supplies a bounded cleanup window shared with the caller after a failed Start.
	// When nil, rollback uses ShutdownTimeout independently of the failed startup context.
	RollbackContext func(context.Context) (context.Context, context.CancelFunc)
	// Owners maps a split execution node to the extension that declared it.
	Owners map[string]string
}

// ErrCleanupIncomplete marks a drain that failed to quiesce work or release resources.
var ErrCleanupIncomplete = errors.New("host: cleanup incomplete")

type Snapshot struct{ ID, State, Health string }
type View interface {
	Snapshot() []Snapshot
	Done() <-chan struct{}
}
type node struct {
	unit           Unit
	owner          string
	state, health  string
	attemptedStart bool
	pending        <-chan error
	resourceNames  map[string]bool
	taskNames      map[string]bool
}
type App struct {
	mu                    sync.Mutex
	options               Options
	order                 []*node
	nodes                 map[string]*node
	after, before         map[string][]string
	state                 string
	done, fault           chan struct{}
	fatal, result         error
	stopping              bool
	taskErrors            []error
	startCancel           context.CancelCauseFunc
	runCtx, taskCtx       context.Context
	runCancel, taskCancel context.CancelCauseFunc
	resources             []*resource
	tasks                 map[taskID]bool
	idle                  chan struct{}
}

func New(plan Plan, options Options) (*App, error) {
	if options.ShutdownTimeout < 0 || options.CallbackTimeout < 0 {
		return nil, errors.New("host: negative budget")
	}
	if options.ShutdownTimeout == 0 {
		options.ShutdownTimeout = 25 * time.Second
	}
	ids := make([]string, 0, len(plan.Units))
	for _, u := range plan.Units {
		ids = append(ids, u.ID)
	}
	sorted, err := graph.Sort(ids, plan.Edges)
	if err != nil {
		return nil, err
	}
	a := &App{options: options, nodes: map[string]*node{}, after: map[string][]string{}, before: map[string][]string{}, state: "Bound",
		done: make(chan struct{}), fault: make(chan struct{}), tasks: map[taskID]bool{}, idle: make(chan struct{})}
	close(a.idle)
	for _, u := range plan.Units {
		owner := u.ID
		if o, ok := options.Owners[u.ID]; ok {
			owner = o
		}
		a.nodes[u.ID] = &node{unit: u, owner: owner, state: "Bound", health: "pending", resourceNames: map[string]bool{}, taskNames: map[string]bool{}}
	}
	for _, key := range slices.Sorted(maps.Keys(options.Owners)) {
		if a.nodes[key] == nil {
			return nil, fmt.Errorf("host: owner for unknown node %s", key)
		}
		if options.Owners[key] == "" {
			return nil, fmt.Errorf("host: empty owner for %s", key)
		}
	}
	a.options.Owners = nil
	for _, id := range sorted {
		a.order = append(a.order, a.nodes[id])
	}
	for _, e := range plan.Edges {
		a.after[e.From] = append(a.after[e.From], e.To)
		a.before[e.To] = append(a.before[e.To], e.From)
	}
	for _, m := range []map[string][]string{a.after, a.before} {
		for k, v := range m {
			slices.Sort(v)
			m[k] = slices.Compact(v)
		}
	}
	a.runCtx, a.runCancel = context.WithCancelCause(context.Background())
	a.taskCtx, a.taskCancel = context.WithCancelCause(a.runCtx)
	return a, nil
}

func (a *App) Start(ctx context.Context) error {
	a.mu.Lock()
	if a.state != "Bound" {
		s := a.state
		a.mu.Unlock()
		return fmt.Errorf("host: cannot start in %s", s)
	}
	startup, cancel := context.WithCancelCause(ctx)
	a.startCancel = cancel
	a.state = "Initializing"
	a.mu.Unlock()
	defer cancel(nil)
	var err error
	for _, phase := range []string{"Init", "Start"} {
		if err != nil {
			break
		}
		for _, n := range a.order {
			err = a.step(startup, n, phase)
			if err != nil {
				break
			}
		}
	}
	a.mu.Lock()
	if err == nil {
		err = context.Cause(startup)
	}
	if err == nil {
		err = a.fatal
	}
	if err == nil {
		a.state = "Ready"
		for _, n := range a.order {
			n.state = "Ready"
			if n.health == "pending" {
				n.health = "ready"
			} else {
				a.state = "Degraded"
			}
		}
		a.mu.Unlock()
		return nil
	}
	a.state = "RollingBack"
	a.stopping = true
	a.mu.Unlock()
	a.drain(ctx, err, true)
	return a.final()
}

func (a *App) step(ctx context.Context, n *node, phase string) error {
	fn := n.unit.Init
	a.mu.Lock()
	if err := context.Cause(ctx); err != nil {
		a.mu.Unlock()
		return fmt.Errorf("host: owner %s node %s before %s: %w", n.owner, n.unit.ID, phase, err)
	}
	if phase == "Start" {
		fn = n.unit.Start
		n.attemptedStart = true
		n.state = "Starting"
		a.state = "Starting"
	} else {
		n.state = "Initializing"
	}
	scope := &resourceScope{app: a, node: n, phase: phase, done: ctx.Done()}
	a.mu.Unlock()
	var err error
	var pending <-chan error
	if fn != nil {
		done := make(chan error, 1)
		go func() { done <- protected(func() error { return fn(ctx, scope, unitTasks{a, n}) }) }()
		select {
		case err = <-done:
		case <-ctx.Done():
			err = context.Cause(ctx)
			pending = done
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	n.pending = pending
	scope.sealed = true
	if err == nil {
		err = context.Cause(ctx)
	}
	if err != nil {
		n.state = "Failed"
		n.health = fmt.Sprintf("failed: owner %s %s %s", n.owner, phase, failureCategory(err))
		return fmt.Errorf("host: owner %s node %s %s: %w", n.owner, n.unit.ID, phase, err)
	}
	if phase == "Init" {
		n.state = "Initialized"
	}
	return nil
}

type callbackPanic struct{ kind string }

func (p callbackPanic) Error() string { return "panic (" + p.kind + ")" }

func failureCategory(err error) string {
	var panicError callbackPanic
	switch {
	case errors.As(err, &panicError):
		return "panic"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline"
	case errors.Is(err, context.Canceled):
		return "canceled"
	default:
		return "error"
	}
}

func protected(f func() error) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = callbackPanic{fmt.Sprintf("%T", v)}
		}
	}()
	return f()
}

func (a *App) final() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.result
}

// Wait wakes immediately on a fatal task. Caller cancellation requests a normal stop.
func (a *App) Wait(ctx context.Context) error {
	select {
	case <-a.fault:
	case <-a.done:
	case <-ctx.Done():
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.state != "Stopped" && a.fatal != nil {
		return a.fatal
	}
	return a.result
}

func (a *App) Stop(ctx context.Context) error {
	a.mu.Lock()
	switch a.state {
	case "Stopped":
		err := a.result
		a.mu.Unlock()
		return err
	case "Bound", "Ready", "Degraded":
		a.state = "Quiescing"
		a.stopping = true
		a.mu.Unlock()
		a.drain(ctx, nil, false)
		return a.final()
	case "Initializing", "Starting":
		a.stopping = true
		a.startCancel(errors.New("stop requested during startup"))
	}
	a.mu.Unlock()
	select {
	case <-a.done:
		return a.final()
	case <-ctx.Done():
		select {
		case <-a.done:
			return a.final()
		default:
			return context.Cause(ctx)
		}
	}
}
