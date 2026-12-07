package hostmgr

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/release"
	"github.com/reina0721/kanri/backend/kernel/host"
)

const helperChildEnv = "KANRI_TEST_RELEASEHOST_CHILD_VER"
const helperAddrEnv = "KANRI_TEST_RELEASEHOST_ADDR"

// TestHelperChildServer acts as a fake Kanri generation binary when invoked as a child process.
func TestHelperChildServer(t *testing.T) {
	ver := os.Getenv(helperChildEnv)
	if ver == "" {
		return
	}
	if ver == "1.2.0" {
		// Simulate startup crash (e.g. broken migration or panic before readiness).
		os.Exit(1)
	}
	addr := os.Getenv(helperAddrEnv)
	mux := http.NewServeMux()
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ready"}`))
	})
	mux.HandleFunc("/version", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(ver))
	})
	srv := &http.Server{Addr: addr, Handler: mux}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()
	_ = srv.ListenAndServe()
	os.Exit(0)
}

func buildWrapperTarGz(t *testing.T, ver string, priv ed25519.PrivateKey) release.StageCommit {
	t.Helper()
	testExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	tg := hostTarget()
	var binName string
	var binContent []byte
	if tg.OS == "windows" {
		t.Skip("POSIX wrapper script used in fast helper test")
	}
	binName = "kanri-" + tg.Name()
	script := "#!/bin/sh\nexec \"" + testExe + "\" -test.run=^TestHelperChildServer$ -ver=\"" + ver + "\"\n"
	// Pass child version via wrapper env export so no custom CLI flag is needed by testing package.
	script = "#!/bin/sh\nexport " + helperChildEnv + "=\"" + ver + "\"\nexec \"" + testExe + "\" -test.run=^TestHelperChildServer$\n"
	binContent = []byte(script)

	binSum := sha256.Sum256(binContent)
	binHash := hex.EncodeToString(binSum[:])

	var archiveBuf bytes.Buffer
	gz := gzip.NewWriter(&archiveBuf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{
		Name:   binName,
		Mode:   0755,
		Size:   int64(len(binContent)),
		Format: tar.FormatPAX,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(binContent); err != nil {
		t.Fatal(err)
	}
	_ = tw.Close()
	_ = gz.Close()

	archiveBytes := archiveBuf.Bytes()
	arcSum := sha256.Sum256(archiveBytes)
	arcHash := hex.EncodeToString(arcSum[:])

	rm := release.ReleaseManifest{
		Format:             1,
		Product:            "kanri",
		Version:            ver,
		Channel:            "stable",
		PublishedAt:        time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC),
		MinRollbackVersion: "1.0.0",
		Target:             tg,
		Archive: release.ArchiveSpec{
			Path:   "bundle-" + tg.Name() + ".tar.gz",
			Format: "tar.gz",
			SHA256: arcHash,
			Bytes:  int64(len(archiveBytes)),
		},
		Binaries: []release.BinarySpec{
			{Command: "server", Profile: "serverfull", File: binName, Role: "daemon", SHA256: binHash, Bytes: int64(len(binContent)), GoVersion: "go1.27.4"},
		},
	}
	rawRM, err := json.Marshal(rm)
	if err != nil {
		t.Fatal(err)
	}
	rawSig, err := release.SignPayloadSet([]ed25519.PrivateKey{priv}, rawRM)
	if err != nil {
		t.Fatal(err)
	}
	// Attach archiveBytes in closure via test map or return alongside commit.
	stagedTestArchives[ver] = archiveBytes
	return release.StageCommit{
		Manifest:    rm,
		RawManifest: rawRM,
		RawSig:      rawSig,
	}
}

var stagedTestArchives = map[string][]byte{}

func TestAgentAdvisoryModeAndSupervisorUpgradeAutoRollbackCycle(t *testing.T) {
	// 1. Verify container/unmanaged auto mode defaults safely to ModeAdvisory.
	advisory := NewAgent(AgentSettings{Mode: "auto"}, nil)
	st, err := advisory.Status(t.Context())
	if err != nil || st.Mode != release.ModeAdvisory {
		t.Fatalf("expected ModeAdvisory, got %+v (%v)", st, err)
	}
	if err := advisory.RequestSwitch(t.Context(), release.SwitchIntent{TargetVersion: "1.0.0"}); err == nil {
		t.Fatal("advisory agent allowed RequestSwitch")
	}

	// 2. Allocate free loopback port for supervised child generations.
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	addr := "127.0.0.1:" + strconv.Itoa(port)
	t.Setenv(helperAddrEnv, addr)

	rootDir := t.TempDir()
	pub, priv, err := release.GenerateSigningKey()
	if err != nil {
		t.Fatal(err)
	}
	trusted := []release.PublicKey{pub}

	agent := NewAgent(AgentSettings{
		Mode:              "managed",
		RootDir:           rootDir,
		TrustedKeys:       trusted,
		RetainGenerations: 3,
	}, nil)

	// Stage initial generation 1.0.0 before starting supervisor.
	c100 := buildWrapperTarGz(t, "1.0.0", priv)
	if err := agent.StageBundle(t.Context(), c100, func(dst io.Writer) error {
		_, err := dst.Write(stagedTestArchives["1.0.0"])
		return err
	}); err != nil {
		t.Fatalf("stage 1.0.0: %v", err)
	}

	supUnit, err := NewSupervisorUnit(SupervisorSettings{
		RootDir:           rootDir,
		TrustedKeys:       trusted,
		ReadyURL:          "http://" + addr + "/readyz",
		HealthTimeout:     2 * time.Second,
		DrainTimeout:      3 * time.Second,
		PollInterval:      80 * time.Millisecond,
		RetainGenerations: 3,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	app, err := host.New(host.Plan{Units: []host.Unit{supUnit}}, host.Options{ShutdownTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	startCtx, cancelStart := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancelStart()
	if err := app.Start(startCtx); err != nil {
		t.Fatalf("supervisor Start: %v", err)
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = app.Stop(stopCtx)
	}()

	waitForVersion(t, addr, "1.0.0")

	// 3. Stage & upgrade to healthy 1.1.0.
	c110 := buildWrapperTarGz(t, "1.1.0", priv)
	if err := agent.StageBundle(t.Context(), c110, func(dst io.Writer) error {
		_, err := dst.Write(stagedTestArchives["1.1.0"])
		return err
	}); err != nil {
		t.Fatalf("stage 1.1.0: %v", err)
	}
	if err := agent.RequestSwitch(t.Context(), release.SwitchIntent{
		OperationID:   "op-upgrade-110",
		Action:        release.ActionUpgrade,
		TargetVersion: "1.1.0",
	}); err != nil {
		t.Fatalf("RequestSwitch 1.1.0: %v", err)
	}
	waitForPhase(t, agent, release.PhaseSucceeded, "1.1.0")
	waitForVersion(t, addr, "1.1.0")

	// 4. Negative Control: Stage & switch to crashing 1.2.0 -> Supervisor MUST auto-rollback to 1.1.0!
	c120 := buildWrapperTarGz(t, "1.2.0", priv)
	if err := agent.StageBundle(t.Context(), c120, func(dst io.Writer) error {
		_, err := dst.Write(stagedTestArchives["1.2.0"])
		return err
	}); err != nil {
		t.Fatalf("stage 1.2.0: %v", err)
	}
	if err := agent.RequestSwitch(t.Context(), release.SwitchIntent{
		OperationID:   "op-broken-120",
		Action:        release.ActionUpgrade,
		TargetVersion: "1.2.0",
	}); err != nil {
		t.Fatalf("RequestSwitch 1.2.0: %v", err)
	}
	st = waitForPhase(t, agent, release.PhaseRolledBack, "1.1.0")
	if st.LastRolledBackFrom != "1.2.0" || st.LastFailureReason != "candidate_exited_early" {
		t.Fatalf("unexpected auto-rollback metadata: %+v", st)
	}
	waitForVersion(t, addr, "1.1.0")

	// 5. Manual offline rollback to cached 1.0.0.
	if err := agent.RequestSwitch(t.Context(), release.SwitchIntent{
		OperationID:   "op-rollback-100",
		Action:        release.ActionRollback,
		TargetVersion: "1.0.0",
	}); err != nil {
		t.Fatalf("RequestSwitch 1.0.0: %v", err)
	}
	waitForPhase(t, agent, release.PhaseSucceeded, "1.0.0")
	waitForVersion(t, addr, "1.0.0")
}

func waitForVersion(t *testing.T, addr, want string) {
	t.Helper()
	hc := &http.Client{Timeout: 500 * time.Millisecond}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := hc.Get("http://" + addr + "/version")
		if err == nil {
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK && string(body) == want {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for active HTTP server version %s", want)
}

func waitForPhase(t *testing.T, agent *Agent, wantPhase release.LifecyclePhase, wantActive string) release.HostStatus {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	var last release.HostStatus
	for time.Now().Before(deadline) {
		st, err := agent.Status(t.Context())
		if err == nil {
			last = st
			if st.Phase == wantPhase && st.ActiveVersion == wantActive {
				return st
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for phase=%s active=%s; last=%+v", wantPhase, wantActive, last)
	return last
}
