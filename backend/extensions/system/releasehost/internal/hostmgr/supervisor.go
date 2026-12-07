package hostmgr

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/release"
	"github.com/reina0721/kanri/backend/kernel/host"
)

const consecutiveReadyProbes = 3

type managedProc struct {
	name   string
	cmd    *exec.Cmd
	doneCh chan error
}

type Supervisor struct {
	settings    SupervisorSettings
	clock       clock.Source
	probeClient *http.Client

	mu       sync.Mutex
	state    PersistedState
	children []*managedProc
}

func NewSupervisorUnit(s SupervisorSettings, clk clock.Source) (host.Unit, error) {
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: s.TLSInsecureLoopback, // Loopback-only, validated in LoadSupervisor.
		},
	}
	sup := &Supervisor{
		settings: s,
		clock:    clk,
		probeClient: &http.Client{
			Transport: tr,
			Timeout:   2 * time.Second,
		},
	}
	return host.Unit{
		ID:      "system.releasehost.supervisor",
		Init:    sup.prepare,
		Start:   sup.start,
		Quiesce: sup.quiesce,
	}, nil
}

func (s *Supervisor) now() time.Time {
	if s.clock != nil {
		return s.clock.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Supervisor) prepare(ctx context.Context, res host.ResourceScope, _ host.TaskScope) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if res != nil {
		if err := res.Defer("probe-client", func(context.Context) error {
			s.probeClient.CloseIdleConnections()
			return nil
		}); err != nil {
			return err
		}
	}
	for _, sub := range []string{"releases", "intents", "staging"} {
		if err := os.MkdirAll(filepath.Join(s.settings.RootDir, sub), 0755); err != nil {
			return err
		}
	}
	// Clean any leftover transient staging artifacts from interrupted downloads.
	if entries, err := os.ReadDir(filepath.Join(s.settings.RootDir, "staging")); err == nil {
		for _, e := range entries {
			if err := os.RemoveAll(filepath.Join(s.settings.RootDir, "staging", e.Name())); err != nil {
				return err
			}
		}
	}

	st, err := readState(s.settings.RootDir)
	if err != nil {
		cached := listCachedGenerations(s.settings.RootDir, s.settings.TrustedKeys)
		if len(cached) == 0 {
			return errors.New("no verified release generation installed under UPDATE_ROOT_DIR/releases")
		}
		st = PersistedState{
			Format:        stateFormat,
			ActiveVersion: cached[0],
			Phase:         release.PhaseIdle,
		}
	}
	m, err := verifyInstalledGeneration(
		filepath.Join(s.settings.RootDir, "releases", st.ActiveVersion),
		st.ActiveVersion,
		s.settings.TrustedKeys,
		true,
	)
	if err != nil {
		return err
	}
	st.Format = stateFormat
	st.ActiveMinRollback = m.MinRollbackVersion
	if st.Phase == "" || st.Phase == release.PhaseVerifyingHealth || st.Phase == release.PhasePendingSwitch {
		st.Phase = release.PhaseIdle
	}
	st.SupervisorHeartbeat = s.now()
	s.state = st
	return writeAtomicJSON(filepath.Join(s.settings.RootDir, "state.json"), st)
}

func (s *Supervisor) start(_ context.Context, _ host.ResourceScope, tasks host.TaskScope) error {
	return tasks.Go("supervisor-loop", true, s.loop)
}

func (s *Supervisor) quiesce(ctx context.Context) error {
	s.stopCurrentChildren(ctx)
	return nil
}

func (s *Supervisor) loop(ctx context.Context) error {
	if _, err := s.bootGeneration(s.state.ActiveVersion); err != nil {
		return err
	}
	if err := s.waitUntilHealthy(ctx, s.settings.HealthTimeout); err != nil {
		s.stopCurrentChildren(context.Background())
		return err
	}
	_ = s.persistState(func(st *PersistedState) {
		st.SupervisorHeartbeat = s.now()
	})

	ticker := time.NewTicker(s.settings.PollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			_ = s.persistState(func(st *PersistedState) {
				st.SupervisorHeartbeat = s.now()
			})
			intent, ok := s.readPendingIntent()
			if ok {
				s.executeSwitch(ctx, intent)
				continue
			}
			// If an active child exited unexpectedly outside a switch, terminate supervisor so OS service manager records failure or restarts cleanly.
			if exited := s.anyChildExited(); exited != nil {
				return exited
			}
		}
	}
}

func (s *Supervisor) readPendingIntent() (release.SwitchIntent, bool) {
	p := filepath.Join(s.settings.RootDir, "intents", "pending.json")
	data, err := os.ReadFile(p)
	if err != nil {
		return release.SwitchIntent{}, false
	}
	var intent release.SwitchIntent
	if err := json.Unmarshal(data, &intent); err != nil || intent.TargetVersion == "" {
		// Removing a corrupt intent file prevents repeating the invalid parse on subsequent ticks.
		_ = os.Remove(p)
		_ = s.persistState(func(st *PersistedState) {
			st.Phase = release.PhaseFailed
			st.LastFailureReason = "malformed_switch_intent"
		})
		return release.SwitchIntent{}, false
	}
	return intent, true
}

func (s *Supervisor) executeSwitch(ctx context.Context, intent release.SwitchIntent) {
	pendingPath := filepath.Join(s.settings.RootDir, "intents", "pending.json")
	previousActive := s.state.ActiveVersion
	previousMinRollback := s.state.ActiveMinRollback

	_ = s.persistState(func(st *PersistedState) {
		st.Phase = release.PhasePendingSwitch
		st.PendingVersion = intent.TargetVersion
		st.PendingOperationID = intent.OperationID
	})

	targetDir := filepath.Join(s.settings.RootDir, "releases", intent.TargetVersion)
	candManifest, err := verifyInstalledGeneration(targetDir, intent.TargetVersion, s.settings.TrustedKeys, true)
	if err != nil {
		// Clearing pending.json acknowledges that this switch intent was rejected before draining children.
		_ = os.Remove(pendingPath)
		_ = s.persistState(func(st *PersistedState) {
			st.Phase = release.PhaseFailed
			st.PendingVersion = ""
			st.PendingOperationID = ""
			st.LastFailureReason = "signature_or_checksum_verification_failed"
		})
		return
	}

	// 1. Drain current active generation to quiescence.
	drainCtx, cancelDrain := context.WithTimeout(ctx, s.settings.DrainTimeout)
	s.stopCurrentChildren(drainCtx)
	cancelDrain()
	if ctx.Err() != nil {
		return
	}

	// 2. Boot candidate generation and run health-gated readiness checks.
	_ = s.persistState(func(st *PersistedState) {
		st.Phase = release.PhaseVerifyingHealth
	})

	_, bootErr := s.bootGeneration(intent.TargetVersion)
	var healthErr error
	if bootErr == nil {
		healthErr = s.waitUntilHealthy(ctx, s.settings.HealthTimeout)
	} else {
		healthErr = bootErr
	}

	now := s.now()
	if healthErr == nil {
		// Clearing pending.json marks the switch intent settled after readiness succeeds.
		_ = os.Remove(pendingPath)
		_ = s.persistState(func(st *PersistedState) {
			if previousActive != intent.TargetVersion {
				st.PreviousVersion = previousActive
			}
			st.ActiveVersion = intent.TargetVersion
			st.ActiveMinRollback = candManifest.MinRollbackVersion
			st.Phase = release.PhaseSucceeded
			st.PendingVersion = ""
			st.PendingOperationID = ""
			st.LastTransitionAt = &now
			st.LastRolledBackFrom = ""
			st.LastFailureReason = ""
		})
		pruneGenerations(s.settings.RootDir, s.settings.RetainGenerations, intent.TargetVersion, previousActive)
		return
	}

	// 3. Automatic Self-Healing Rollback: stop broken candidate and restore previous generation!
	rollbackDrainCtx, cancelRbDrain := context.WithTimeout(context.Background(), 5*time.Second)
	s.stopCurrentChildren(rollbackDrainCtx)
	cancelRbDrain()

	reason := "readiness_probe_timeout"
	if bootErr != nil {
		reason = "candidate_spawn_failed"
	} else if errors.Is(healthErr, errChildExitedEarly) {
		reason = "candidate_exited_early"
	}

	// Clearing pending.json prevents re-triggering the failed candidate after rollback completes.
	_ = os.Remove(pendingPath)
	_, _ = s.bootGeneration(previousActive)
	_ = s.waitUntilHealthy(ctx, s.settings.HealthTimeout)
	_ = s.persistState(func(st *PersistedState) {
		st.ActiveVersion = previousActive
		st.ActiveMinRollback = previousMinRollback
		st.Phase = release.PhaseRolledBack
		st.PendingVersion = ""
		st.PendingOperationID = ""
		st.LastTransitionAt = &now
		st.LastRolledBackFrom = intent.TargetVersion
		st.LastFailureReason = reason
	})
}

var errChildExitedEarly = errors.New("candidate process exited during health gate")

func (s *Supervisor) bootGeneration(version string) (release.ReleaseManifest, error) {
	genDir := filepath.Join(s.settings.RootDir, "releases", version)
	m, err := verifyInstalledGeneration(genDir, version, s.settings.TrustedKeys, false)
	if err != nil {
		return release.ReleaseManifest{}, err
	}
	var serverFile, workerFile string
	for _, b := range m.Binaries {
		switch b.Command {
		case "server":
			serverFile = b.File
		case "video-index-worker":
			workerFile = b.File
		}
	}
	if serverFile == "" {
		return release.ReleaseManifest{}, errors.New("server binary missing in generation")
	}

	var spawned []*managedProc
	srvProc, err := spawnChild("server", filepath.Join(genDir, serverFile))
	if err != nil {
		return release.ReleaseManifest{}, err
	}
	spawned = append(spawned, srvProc)

	if s.settings.EnableIndexWorker && workerFile != "" {
		wProc, err := spawnChild("video-index-worker", filepath.Join(genDir, workerFile))
		if err != nil {
			stopProcs(context.Background(), spawned)
			return release.ReleaseManifest{}, err
		}
		spawned = append(spawned, wProc)
	}

	s.mu.Lock()
	s.children = spawned
	s.mu.Unlock()
	return m, nil
}

func spawnChild(name, exePath string) (*managedProc, error) {
	cmd := exec.Command(exePath)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
		close(done)
	}()
	return &managedProc{name: name, cmd: cmd, doneCh: done}, nil
}

func (s *Supervisor) waitUntilHealthy(ctx context.Context, timeout time.Duration) error {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	streaks := 0
	for {
		if exited := s.anyChildExited(); exited != nil {
			return errChildExitedEarly
		}
		if s.probeReady(ctx) {
			streaks++
			if streaks >= consecutiveReadyProbes {
				return nil
			}
		} else {
			streaks = 0
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errors.New("readiness probe timed out")
		case <-ticker.C:
		}
	}
}

func (s *Supervisor) probeReady(ctx context.Context) bool {
	reqCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, s.settings.ReadyURL, nil)
	if err != nil {
		return false
	}
	resp, err := s.probeClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var payload struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&payload); err != nil {
		return false
	}
	return payload.Status == "ready"
}

func (s *Supervisor) anyChildExited() error {
	s.mu.Lock()
	children := s.children
	s.mu.Unlock()
	for _, ch := range children {
		select {
		case err := <-ch.doneCh:
			if err != nil {
				return err
			}
			return errors.New("managed daemon exited prematurely with code 0")
		default:
		}
	}
	return nil
}

func (s *Supervisor) stopCurrentChildren(ctx context.Context) {
	s.mu.Lock()
	children := s.children
	s.children = nil
	s.mu.Unlock()
	stopProcs(ctx, children)
}

func stopProcs(ctx context.Context, children []*managedProc) {
	for _, ch := range children {
		if ch.cmd != nil && ch.cmd.Process != nil {
			_ = sendGracefulStop(ch.cmd.Process)
		}
	}
	for _, ch := range children {
		select {
		case <-ch.doneCh:
		case <-ctx.Done():
			if ch.cmd != nil && ch.cmd.Process != nil {
				// Drain deadline expired; force-kill remaining child process before awaiting Wait() reap.
				_ = ch.cmd.Process.Kill()
			}
			<-ch.doneCh
		}
	}
}

func (s *Supervisor) persistState(mutate func(*PersistedState)) error {
	s.mu.Lock()
	mutate(&s.state)
	snapshot := s.state
	s.mu.Unlock()
	return writeAtomicJSON(filepath.Join(s.settings.RootDir, "state.json"), snapshot)
}
