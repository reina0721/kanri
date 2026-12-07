// Package credentialtest exercises an isolated old/new deployment and simulated
// upstream revocation. It never accepts credentials from the environment.
package credentialtest

import (
	"crypto/rand"
	"sync/atomic"
	"testing"
)

type Window struct {
	Old, New string
	phase    atomic.Int32
}

func New() *Window { return &Window{Old: rand.Text(), New: rand.Text()} }
func (w *Window) Accept(key string) bool {
	stage := w.phase.Load()
	return key == w.Old && stage < 2 || key == w.New && stage > 0
}

func (w *Window) Exercise(t *testing.T, oldCall, newCall func() error) {
	t.Helper()
	for _, step := range []struct {
		phase   int32
		call    func() error
		allowed bool
	}{
		{0, oldCall, true}, {0, newCall, false}, {1, oldCall, true}, {1, newCall, true}, {2, oldCall, false}, {2, newCall, true},
	} {
		w.phase.Store(step.phase)
		if (step.call() == nil) != step.allowed {
			t.Fatalf("credential transition did not match phase %d", step.phase)
		}
	}
}
