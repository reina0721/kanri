package host

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/kernel/operation"
)

type taskID struct{ node, name string }
type unitTasks struct {
	app  *App
	node *node
}

func (t unitTasks) Go(name string, critical bool, run func(context.Context) error) error {
	return t.launch(name, critical, false, run)
}

// Once registers finite work; a nil return is a successful completion, even for critical work.
func Once(tasks TaskScope, name string, critical bool, run func(context.Context) error) error {
	t, ok := tasks.(unitTasks)
	if !ok {
		return errors.New("host: invalid task scope")
	}
	return t.launch(name, critical, true, run)
}

func (t unitTasks) launch(name string, critical, once bool, run func(context.Context) error) error {
	a, n := t.app, t.node
	a.mu.Lock()
	defer a.mu.Unlock()
	if strings.TrimSpace(name) == "" || run == nil {
		return fmt.Errorf("host: %s invalid task %q", n.unit.ID, name)
	}
	if a.stopping || a.state == "Stopped" || n.state == "Bound" {
		return fmt.Errorf("host: %s task %s rejected in %s", n.unit.ID, name, a.state)
	}
	if n.taskNames[name] {
		return fmt.Errorf("host: %s duplicate task %q", n.unit.ID, name)
	}
	n.taskNames[name] = true
	key := taskID{n.unit.ID, name}
	if len(a.tasks) == 0 {
		a.idle = make(chan struct{})
	}
	a.tasks[key] = true
	go func() {
		// A supervised worker belongs to the host lifetime, even if the
		// caller's Start context carried a request operation.
		ctx := operation.With(a.taskCtx, operation.Info{Owner: n.owner, Name: name, CorrelationID: operation.NewCorrelationID()})
		err := protected(func() error { return run(ctx) })
		a.taskExit(n, key, critical, once, err)
	}()
	return nil
}

func (a *App) taskExit(n *node, key taskID, critical, once bool, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.tasks, key)
	if len(a.tasks) == 0 {
		close(a.idle)
	}
	if a.stopping {
		if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.Cause(a.taskCtx)) {
			a.taskErrors = append(a.taskErrors, fmt.Errorf("host: owner %s node %s stopping task %s: %w", n.owner, n.unit.ID, key.name, err))
		}
		return
	}
	if err == nil {
		if once {
			return
		}
		err = errors.New("unexpected worker exit")
	}
	problem := fmt.Errorf("host: owner %s node %s task %s: %w", n.owner, n.unit.ID, key.name, err)
	reason := fmt.Sprintf("owner %s task %s %s", n.owner, key.name, failureCategory(err))
	if !critical {
		n.health = "degraded: " + reason
		if a.state == "Ready" {
			a.state = "Degraded"
		}
		return
	}
	n.health = "failed: " + reason
	n.state = "Failed"
	invalid := map[string]bool{}
	a.mark(n.unit.ID, a.after, invalid)
	for id := range invalid {
		if id != n.unit.ID {
			a.nodes[id].health = "unavailable: dependency " + n.unit.ID
		}
	}
	a.fatal = problem
	a.stopping = true
	close(a.fault)
	switch a.state {
	case "Initializing", "Starting":
		a.startCancel(problem)
	case "Ready", "Degraded":
		a.state = "Quiescing"
		go a.drain(context.Background(), nil, false)
	}
}

// ActiveTasks reports identifiers only; it never exposes task contexts.
func (a *App) ActiveTasks() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	names := make([]string, 0, len(a.tasks))
	for k := range a.tasks {
		names = append(names, k.node+"/"+k.name)
	}
	slices.Sort(names)
	return names
}

func (a *App) mark(id string, edges map[string][]string, marked map[string]bool) {
	if marked[id] {
		return
	}
	marked[id] = true
	for _, other := range edges[id] {
		a.mark(other, edges, marked)
	}
}
