package host

import "context"

func (a *App) Done() <-chan struct{} { return a.done }

func (a *App) State() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.state
}

func (a *App) Ready() bool {
	state := a.State()
	return state == "Ready" || state == "Degraded"
}

// Readiness binds an instance's current readiness during Init. The returned
// function remains valid through shutdown. A foreign, closed or non-Init
// scope returns nil.
func Readiness(scope ResourceScope) func() bool {
	s, ok := scope.(*resourceScope)
	if !ok || s == nil || s.phase != "Init" {
		return nil
	}
	a := s.app
	a.mu.Lock()
	defer a.mu.Unlock()
	if s.sealed || a.stopping {
		return nil
	}
	select {
	case <-s.done:
		return nil
	default:
		return a.Ready
	}
}

// RuntimeContext is independent of startup deadlines and remains live while accepted work drains.
func (a *App) RuntimeContext() context.Context { return a.runCtx }

func (a *App) Snapshot() []Snapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	values := make([]Snapshot, 0, len(a.order))
	for _, n := range a.order {
		values = append(values, Snapshot{n.unit.ID, n.state, n.health})
	}
	return values
}

type ResourceRecord struct {
	Owner, Node, Phase, Name, Status string
	Sequence                         int
}

func (a *App) Resources() []ResourceRecord {
	a.mu.Lock()
	defer a.mu.Unlock()
	records := make([]ResourceRecord, 0, len(a.resources))
	for _, r := range a.resources {
		records = append(records, r.record)
	}
	return records
}
