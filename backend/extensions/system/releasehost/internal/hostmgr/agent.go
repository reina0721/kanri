package hostmgr

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/release"
)

type Agent struct {
	settings AgentSettings
	clock    clock.Source
	mu       sync.Mutex
	staging  bool
}

func NewAgent(s AgentSettings, clk clock.Source) *Agent {
	return &Agent{settings: s, clock: clk}
}

func (a *Agent) now() time.Time {
	if a.clock != nil {
		return a.clock.Now().UTC()
	}
	return time.Now().UTC()
}

func (a *Agent) resolveMode() release.HostMode {
	switch a.settings.Mode {
	case "disabled":
		return release.ModeDisabled
	case "advisory":
		return release.ModeAdvisory
	case "managed":
		return release.ModeManaged
	default:
		if a.settings.RootDir == "" {
			return release.ModeAdvisory
		}
		if _, err := readState(a.settings.RootDir); err == nil {
			return release.ModeManaged
		}
		return release.ModeAdvisory
	}
}

func (a *Agent) Status(ctx context.Context) (release.HostStatus, error) {
	if err := ctx.Err(); err != nil {
		return release.HostStatus{}, err
	}
	stamp := release.CurrentStamp()
	mode := a.resolveMode()
	status := release.HostStatus{
		Mode:           mode,
		Stamp:          stamp,
		ActiveVersion:  stamp.Version,
		Phase:          release.PhaseIdle,
		CachedVersions: []string{},
	}
	if mode != release.ModeManaged || a.settings.RootDir == "" {
		return status, nil
	}
	st, err := readState(a.settings.RootDir)
	if err == nil {
		if st.ActiveVersion != "" {
			status.ActiveVersion = st.ActiveVersion
		}
		status.ActiveMinRollback = st.ActiveMinRollback
		status.PreviousVersion = st.PreviousVersion
		if st.Phase != "" {
			status.Phase = st.Phase
		}
		status.PendingVersion = st.PendingVersion
		status.PendingOperationID = st.PendingOperationID
		status.LastTransitionAt = st.LastTransitionAt
		status.LastRolledBackFrom = st.LastRolledBackFrom
		status.LastFailureReason = st.LastFailureReason
	}
	a.mu.Lock()
	isStaging := a.staging
	a.mu.Unlock()
	if isStaging && status.Phase == release.PhaseIdle {
		status.Phase = release.PhaseStaging
	}
	if _, err := os.Stat(filepath.Join(a.settings.RootDir, "intents", "pending.json")); err == nil && status.Phase != release.PhaseVerifyingHealth {
		status.Phase = release.PhasePendingSwitch
	}
	status.CachedVersions = listCachedGenerations(a.settings.RootDir, a.settings.TrustedKeys)
	return status, nil
}

func (a *Agent) HasCachedRelease(ctx context.Context, version string) (release.ReleaseManifest, bool, error) {
	if err := ctx.Err(); err != nil {
		return release.ReleaseManifest{}, false, err
	}
	sv, err := release.ParseSemVer(version)
	if err != nil {
		return release.ReleaseManifest{}, false, release.NewError(release.ErrInvalidContract, "invalid target semantic version")
	}
	canon := sv.CoreString()
	if a.resolveMode() != release.ModeManaged || a.settings.RootDir == "" {
		return release.ReleaseManifest{}, false, nil
	}
	genDir := filepath.Join(a.settings.RootDir, "releases", canon)
	m, err := verifyInstalledGeneration(genDir, canon, a.settings.TrustedKeys, false)
	if err != nil {
		return release.ReleaseManifest{}, false, nil
	}
	return m, true, nil
}

func (a *Agent) StageBundle(ctx context.Context, commit release.StageCommit, stream func(dst io.Writer) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if a.resolveMode() != release.ModeManaged || a.settings.RootDir == "" {
		return release.NewError(release.ErrHostNotManaged, "host does not operate in managed generation mode")
	}
	if _, err := release.VerifyPayload(a.settings.TrustedKeys, commit.RawManifest, commit.RawSig); err != nil {
		return err
	}
	tg := hostTarget()
	m, err := release.ParseAndValidateReleaseManifest(commit.RawManifest, commit.Manifest.Version, tg)
	if err != nil {
		return err
	}
	sv, err := release.ParseSemVer(m.Version)
	if err != nil {
		return release.NewError(release.ErrInvalidContract, "invalid manifest version")
	}
	canonVer := sv.CoreString()

	a.mu.Lock()
	if a.staging {
		a.mu.Unlock()
		return release.NewError(release.ErrOperationBusy, "another staging operation is already running")
	}
	a.staging = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.staging = false
		a.mu.Unlock()
	}()

	// Idempotent fast-path if this exact verified generation is already staged on disk.
	finalDir := filepath.Join(a.settings.RootDir, "releases", canonVer)
	if _, err := verifyInstalledGeneration(finalDir, canonVer, a.settings.TrustedKeys, true); err == nil {
		return nil
	}

	stagingBase := filepath.Join(a.settings.RootDir, "staging")
	releasesBase := filepath.Join(a.settings.RootDir, "releases")
	if err := os.MkdirAll(stagingBase, 0700); err != nil {
		return err
	}
	if err := os.MkdirAll(releasesBase, 0755); err != nil {
		return err
	}

	workDir, err := os.MkdirTemp(stagingBase, "stage-"+canonVer+"-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(workDir)

	archivePath := filepath.Join(workDir, "bundle.archive")
	archiveFile, err := os.OpenFile(archivePath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	hasher := sha256.New()
	streamErr := stream(io.MultiWriter(archiveFile, hasher))
	syncErr := archiveFile.Sync()
	closeErr := archiveFile.Close()
	if streamErr != nil {
		return streamErr
	}
	if syncErr != nil || closeErr != nil {
		return release.NewError(release.ErrInvalidContract, "failed syncing staged bundle archive")
	}
	st, err := os.Stat(archivePath)
	if err != nil || st.Size() != m.Archive.Bytes || hex.EncodeToString(hasher.Sum(nil)) != m.Archive.SHA256 {
		return release.NewError(release.ErrInvalidContract, "staged archive size or SHA-256 mismatch")
	}

	unpackDir := filepath.Join(workDir, "unpacked")
	if err := os.Mkdir(unpackDir, 0755); err != nil {
		return err
	}
	if err := unpackAndVerifyBundle(archivePath, m, unpackDir); err != nil {
		return err
	}

	mFile := manifestFilename(tg)
	if err := os.WriteFile(filepath.Join(unpackDir, mFile), commit.RawManifest, 0644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(unpackDir, mFile+".sig"), commit.RawSig, 0644); err != nil {
		return err
	}

	if err := os.RemoveAll(finalDir); err != nil {
		return err
	}
	return os.Rename(unpackDir, finalDir)
}

func (a *Agent) RequestSwitch(ctx context.Context, intent release.SwitchIntent) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if a.resolveMode() != release.ModeManaged || a.settings.RootDir == "" {
		return release.NewError(release.ErrHostNotManaged, "host does not operate in managed generation mode")
	}
	sv, err := release.ParseSemVer(intent.TargetVersion)
	if err != nil {
		return release.NewError(release.ErrInvalidContract, "invalid switch target version")
	}
	canonVer := sv.CoreString()
	genDir := filepath.Join(a.settings.RootDir, "releases", canonVer)
	if _, err := verifyInstalledGeneration(genDir, canonVer, a.settings.TrustedKeys, true); err != nil {
		return release.NewError(release.ErrReleaseNotStaged, "target release is not verified on local disk")
	}

	intentsDir := filepath.Join(a.settings.RootDir, "intents")
	if err := os.MkdirAll(intentsDir, 0700); err != nil {
		return err
	}
	pendingPath := filepath.Join(intentsDir, "pending.json")
	if _, err := os.Stat(pendingPath); err == nil {
		return release.NewError(release.ErrOperationBusy, "a generation switch is already pending")
	}
	intent.TargetVersion = canonVer
	if intent.RequestedAt.IsZero() {
		intent.RequestedAt = a.now()
	}
	return writeAtomicJSON(pendingPath, intent)
}
