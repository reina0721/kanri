package credentials

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
)

type passwordSamples struct {
	telemetry.Observer
	mu            sync.Mutex
	peak, current int64
	results       map[string]int
}

func (s *passwordSamples) Active(_ context.Context, signal string, n int64) {
	if signal != "password.work" {
		panic("unexpected signal")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.current += n
	s.peak = max(s.peak, s.current)
}

func (s *passwordSamples) Record(_ context.Context, m telemetry.Sample) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.results[m.Operation+"/"+m.Outcome]++
}

func TestArgon2idParametersSurvivePolicyChanges(t *testing.T) {
	ctx := t.Context()
	light, err := NewPasswords(PasswordSettings{MemoryKiB: 1024, Time: 1, Threads: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	stronger, err := NewPasswords(PasswordSettings{MemoryKiB: 2048, Time: 2, Threads: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	prefix := strings.Repeat("p", 80) + "界"
	for _, tc := range []struct {
		engine *Passwords
		want   string
	}{
		{light, "m=1024,t=1,p=1"},
		{stronger, "m=2048,t=2,p=1"},
	} {
		hash, err := tc.engine.Hash(ctx, prefix+"tail")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(hash, tc.want) {
			t.Fatalf("expected params %s in %s", tc.want, hash)
		}
		for _, view := range []*Passwords{light, stronger, nil} {
			if err := view.Compare(ctx, hash, prefix+"tail"); err != nil {
				t.Fatalf("cross-parameter verify failed: %v", err)
			}
			if err := view.Compare(ctx, hash, prefix+"different"); err != ErrPasswordMismatch {
				t.Fatalf("expected ErrPasswordMismatch, got %v", err)
			}
		}
	}
}

func TestPasswordBudgetRetainsSlotUntilSynchronousWorkEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	samples := &passwordSamples{results: map[string]int{}}
	p, err := NewPasswords(PasswordSettings{MemoryKiB: 1024, Time: 1, Threads: 1, MaxInFlight: 1}, samples)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := NewPasswords(PasswordSettings{MemoryKiB: 1024, Time: 1, Threads: 1, MaxInFlight: 1}, nil)
	entered, finish := make(chan struct{}), make(chan struct{})
	worker := make(chan error, 1)
	go func() { worker <- p.work(ctx, "compare", func() error { close(entered); <-finish; return nil }) }()
	<-entered
	cancel()
	before := 0
	for range 12 {
		if _, err := p.Hash(t.Context(), "input"); !errors.Is(err, errBusy) {
			t.Fatal("active round released a permit early")
		}
		before++
	}
	if _, err := other.Hash(t.Context(), "input"); err != nil {
		t.Fatal("other instance inherited pressure")
	}
	close(finish)
	if err := <-worker; err != context.Canceled {
		t.Fatal("canceled proof was usable")
	}
	if _, err := p.Hash(ctx, "input"); err != context.Canceled {
		t.Fatal("canceled work started")
	}
	if _, err := p.Hash(t.Context(), "input"); err != nil {
		t.Fatal("capacity leaked after exit")
	}
	if samples.current != 0 || samples.peak != 1 || samples.results["hash/busy"] != before || samples.results["compare/canceled"] != 1 || samples.results["hash/canceled"] != 1 || samples.results["hash/ok"] != 1 {
		t.Fatal("incorrect admission telemetry", samples.results)
	}
}
