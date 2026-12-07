package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"github.com/reina0721/kanri/backend/tests/support/testcheckout"
)

type captureSamples struct {
	telemetry.Observer
	mu   sync.Mutex
	seen map[string]int
}

func (c *captureSamples) Record(_ context.Context, s telemetry.Sample) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seen[s.Signal+"/"+s.Operation+"/"+s.Outcome]++
}
func TestJournalCapacityConcurrentAndNoReceiptOnDoubleFailure(t *testing.T) {
	cfg := Settings{Database: "audit", Journal: filepath.Join(mongotest.PrivateDir(t), "journal.db"), Capacity: 4, Days: 30}
	var output bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&output, &slog.HandlerOptions{Level: slog.LevelError}))
	s := local(t, cfg, unavailable{}, log)
	samples := &captureSamples{seen: map[string]int{}}
	s.observer = samples
	ctx := t.Context()
	var confirmed, refused atomic.Int32
	var group sync.WaitGroup
	for i := range 25 {
		group.Go(func() {
			err := s.Store(ctx, fact(i+1))
			if err == nil {
				confirmed.Add(1)
			} else if errors.Is(err, audit.ErrUnconfirmed) {
				refused.Add(1)
			}
		})
	}
	group.Wait()
	if confirmed.Load() != 4 || refused.Load() != 21 || samples.seen["audit.delivery/persist/queued"] != 4 || samples.seen["audit.delivery/persist/capacity"] != 21 || len(samples.seen) != 2 || strings.Count(output.String(), "audit journal full") != 1 {
		t.Fatal("capacity refused or confirmed an incorrect number of facts")
	}
	rows, err := s.journal.batch("", 32)
	if err != nil || len(rows) != 4 {
		t.Fatal("lost durable receipts")
	}
	if _, err := s.replay(ctx, ""); err == nil || samples.seen["audit.replay/replay/error"] != 1 {
		t.Fatal("failed replay did not count one attempted record")
	}
	if err := s.journal.db.Close(); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if !errors.Is(s.Store(ctx, fact(71)), audit.ErrUnconfirmed) {
			t.Fatal("unconfirmed dual failure returned success")
		}
	}
	if samples.seen["audit.delivery/persist/unconfirmed"] != 3 || strings.Count(output.String(), "audit persistence unavailable") != 1 || strings.Contains(output.String(), "synthetic secret") {
		t.Fatal("dual outage was silent or leaked")
	}
}

// A separate executable exits without Close after the durable acknowledgement.
func TestAbruptWriterExitPreservesDurableReceipt(t *testing.T) {
	if nonce := os.Getenv("KANRI_AUDIT_FIXTURE_CHILD"); nonce != "" {
		// Keep the subprocess scoped to the parent-provisioned private working directory.
		dir, err := os.Getwd()
		if err != nil {
			t.Fatal("missing private work directory")
		}
		rel, err := filepath.Rel(os.TempDir(), dir)
		if err != nil || rel == "." || !filepath.IsLocal(rel) {
			t.Fatalf("child directory %q outside temporary root %q", dir, os.TempDir())
		}
		marker, err := os.ReadFile(filepath.Join(dir, "fixture.id"))
		if err != nil || string(marker) != nonce {
			t.Fatal("not the parent fixture")
		}
		s := local(t, Settings{Database: "isolated", Journal: filepath.Join(dir, "retry.db"), Capacity: 2, Days: 30}, unavailable{}, nil)
		if err := s.Store(t.Context(), fact(7)); err != nil {
			t.Fatal("receipt not acknowledged")
		}
		os.Exit(39)
	}
	dir := mongotest.PrivateDir(t)
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestAbruptWriterExitPreservesDurableReceipt$")
	cmd.Dir = dir
	nonce := rand.Text()
	if err := os.WriteFile(filepath.Join(dir, "fixture.id"), []byte(nonce), 0600); err != nil {
		t.Fatal(err)
	}
	cmd.Env = append(testcheckout.BuildEnv(), "KANRI_AUDIT_FIXTURE_CHILD="+nonce)
	output, err := cmd.CombinedOutput()
	var status *exec.ExitError
	if !errors.As(err, &status) || status.ExitCode() != 39 {
		t.Fatalf("receipt subprocess: %v: %s", err, output)
	}
	cfg := Settings{Database: "isolated", Journal: filepath.Join(dir, "retry.db"), Capacity: 2, Days: 30}
	s := local(t, cfg, unavailable{}, nil)
	batch, err := s.journal.batch("", 2)
	if err != nil || len(batch) != 1 || !batch[0].valid || batch[0].fact.ID != fact(7).ID {
		t.Fatal("process exit lost the acknowledged record")
	}
	locked, err := openJournal(cfg)
	if err == nil {
		locked.db.Close()
		t.Fatal("two processes may write the same spool")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	cfg.Database = "other"
	if reopened, err := openJournal(cfg); err == nil {
		reopened.db.Close()
		t.Fatal("retry journal accepted an unrelated deployment")
	}
}

func TestReplayDoesNotCountIdleDrain(t *testing.T) {
	cfg := Settings{Database: "empty", Journal: filepath.Join(mongotest.PrivateDir(t), "audit.db"), Capacity: 1, Days: 30}
	s := local(t, cfg, unavailable{}, nil)
	s.observer = &captureSamples{seen: map[string]int{}}
	if _, err := s.replay(t.Context(), ""); err != nil || len(s.observer.(*captureSamples).seen) != 0 {
		t.Fatal("empty replay was observed")
	}
}

type brokenObserver struct{ telemetry.Observer }

func (brokenObserver) Record(context.Context, telemetry.Sample) {
	panic("injected observation failure")
}

type accepted struct{}

func (accepted) put(context.Context, audit.Fact) error { return nil }

func TestObservationCannotRevokeDurableAcknowledgement(t *testing.T) {
	cfg := Settings{Database: "private", Journal: filepath.Join(mongotest.PrivateDir(t), "journal.db"), Capacity: 2, Days: 30}
	s := local(t, cfg, unavailable{}, nil)
	s.observer = brokenObserver{}
	if err := s.Store(t.Context(), fact(1)); err != nil {
		t.Fatal(err)
	}
	s.primary = accepted{}
	if _, err := s.replay(t.Context(), ""); err != nil {
		t.Fatal("observer stopped replay")
	}
	if rows, err := s.journal.batch("", 10); err != nil || len(rows) != 0 {
		t.Fatal("confirmed replay remained pending")
	}
	if err := s.Store(t.Context(), fact(2)); err != nil {
		t.Fatal("observer revoked primary receipt")
	}
}

func TestSlowJournalNeverExtendsRequestOrPersistsAbandonedWaiters(t *testing.T) {
	cfg := Settings{Database: "private", Journal: filepath.Join(mongotest.PrivateDir(t), "journal.db"), Capacity: 100, Days: 30}
	j, err := openJournal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	s := New(cfg, nil, nil)
	s.journal, s.primary = j, unavailable{}
	t.Cleanup(func() { _ = s.Close() })
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	worker, cancelWorker := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = s.runWriter(worker, func(req journalRequest) error {
			if calls.Add(1) == 1 {
				close(started)
			}
			select {
			case <-release:
			case <-worker.Done():
				return errJournal
			}
			return j.add(req.fact)
		})
	}()
	defer func() { cancelWorker(); <-done }()
	first := make(chan error, 1)
	go func() { first <- s.Store(t.Context(), fact(1)) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("journal writer did not receive first request")
	}
	begin := time.Now()
	var callers sync.WaitGroup
	var refused atomic.Int32
	for i := range 80 {
		callers.Go(func() {
			ctx, cancel := context.WithTimeout(t.Context(), 75*time.Millisecond)
			defer cancel()
			if errors.Is(s.Store(ctx, fact(i+2)), audit.ErrUnconfirmed) {
				refused.Add(1)
			}
		})
	}
	callers.Wait()
	if time.Since(begin) > 500*time.Millisecond || refused.Load() != 80 || calls.Load() != 1 {
		t.Fatal("blocked filesystem extended request budgets or admitted additional writes")
	}
	select {
	case err := <-first:
		if !errors.Is(err, audit.ErrUnconfirmed) {
			t.Fatal("timed out fsync was acknowledged")
		}
	case <-time.After(time.Second):
		t.Fatal("journal exceeded its own deadline")
	}
	close(release)
	select {
	case <-s.wake:
	case <-time.After(time.Second):
		t.Fatal("late durable receipt did not wake replay")
	}
	rows, err := j.batch("", 100)
	if err != nil || len(rows) != 1 || rows[0].id != fact(1).ID || calls.Load() != 1 {
		t.Fatal("expired waiters wrote additional facts")
	}
}
