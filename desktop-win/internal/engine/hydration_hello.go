package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/reina0721/kanri/desktop-win/internal/config"
	"github.com/reina0721/kanri/desktop-win/internal/state"
	"github.com/reina0721/kanri/desktop-win/internal/winint"
	"github.com/reina0721/kanri/desktop-win/internal/winpath"
)

// HydrationActionResult summarizes an explicit Hydrate ("Always Keep on Device")
// or Dehydrate ("Free Up Space") batch operation on a mounted space.
type HydrationActionResult struct {
	SpaceID   string `json:"spaceId"`
	Action    string `json:"action"` // "hydrate" | "dehydrate"
	Processed int    `json:"processed"`
	Skipped   int    `json:"skipped"`
	Message   string `json:"message,omitempty"`
}

func (e *Engine) onDemandRegistrar() (winint.OnDemandRegistrar, bool) {
	reg, ok := e.cfapi.(winint.OnDemandRegistrar)
	if !ok || !reg.SupportsOnDemand() {
		return nil, false
	}
	return reg, true
}

func (e *Engine) registerAndConnectSpaceCFAPI(sp state.MountedSpace) {
	eff := e.cfg.Effective()
	useOnDemand := eff.EffectiveExplorerIntegration &&
		sp.HydrationMode == config.HydrationModeOnDemand &&
		eff.AllowOnDemandHydration

	// Full local mode MUST stay a pure native NTFS directory (zero Cloud Filter reparse point),
	// so users can always open/edit files even when Kanri Desktop is closed or restarting.
	if !useOnDemand {
		if reg, ok := e.onDemandRegistrar(); ok {
			_ = reg.DisconnectSyncRoot(sp.LocalPath)
		}
		_ = e.cfapi.UnregisterRoot(sp.LocalPath)
		return
	}

	reg, ok := e.onDemandRegistrar()
	if !ok {
		return
	}
	if err := reg.RegisterRootWithHydration("kanri-"+sp.SpaceID, sp.SpaceName, sp.LocalPath, true); err != nil {
		_ = e.cfapi.UnregisterRoot(sp.LocalPath)
		return
	}
	spaceID := sp.SpaceID
	if err := reg.ConnectSyncRoot(sp.LocalPath, func(fileIdentity string, offset, length int64) ([]byte, error) {
		return e.fetchOnDemandRange(spaceID, fileIdentity, offset, length)
	}); err != nil {
		// Never leave an unconnected CFAPI root that would lock Explorer out with
		// ERROR_CLOUD_FILE_PROVIDER_NOT_RUNNING.
		_ = e.cfapi.UnregisterRoot(sp.LocalPath)
	}
}

// reconcileAllCFAPIRoots runs on Engine.Start to reconnect active on-demand sync roots
// and self-heal any full-mode folders that still carry legacy Cloud Filter reparse points.
func (e *Engine) reconcileAllCFAPIRoots(ctx context.Context) {
	spaces, err := e.db.ListMountedSpaces(ctx)
	if err != nil {
		return
	}
	for _, sp := range spaces {
		e.registerAndConnectSpaceCFAPI(sp)
	}
}

func (e *Engine) disconnectAllCFAPIRoots(ctx context.Context) {
	reg, ok := e.onDemandRegistrar()
	if !ok {
		return
	}
	spaces, _ := e.db.ListMountedSpaces(ctx)
	for _, sp := range spaces {
		_ = reg.DisconnectSyncRoot(sp.LocalPath)
	}
}

func (e *Engine) fetchOnDemandRange(spaceID, fileIdentity string, offset, length int64) ([]byte, error) {
	parts := strings.SplitN(strings.TrimSpace(fileIdentity), ":", 2)
	if len(parts) < 2 {
		return nil, errors.New("invalid cloud placeholder file identity")
	}
	nodeID := parts[0]
	relPath := parts[1]

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	node, err := e.db.GetSyncedNodeByRelPath(ctx, spaceID, relPath)
	if err != nil {
		return nil, err
	}
	tmpDir := os.TempDir()
	tmpPath := filepath.Join(tmpDir, fmt.Sprintf("kanri-hydrate-%s-%d", nodeID, time.Now().UnixNano()))
	defer os.Remove(tmpPath)

	if err := e.transfers.DownloadFile(ctx, spaceID, node.NodeID, relPath, tmpPath, node.BlobHash, node.SizeBytes); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(tmpPath)
	if err != nil {
		return nil, err
	}
	if offset < 0 {
		offset = 0
	}
	if offset >= int64(len(raw)) {
		return nil, nil
	}
	end := int64(len(raw))
	if length > 0 && offset+length < end {
		end = offset + length
	}
	return raw[offset:end], nil
}

// SetSpaceHydrationMode switches a mounted space between Full local sync and Files On-Demand.
func (e *Engine) SetSpaceHydrationMode(ctx context.Context, spaceID, mode string) error {
	if mode != config.HydrationModeFull && mode != config.HydrationModeOnDemand {
		return errors.New("invalid hydration mode")
	}
	eff := e.cfg.Effective()
	if mode == config.HydrationModeOnDemand && !eff.AllowOnDemandHydration {
		return errors.New("on-demand cloud files hydration is disabled by administrator policy")
	}
	prevSp, _ := e.db.GetMountedSpace(ctx, spaceID)
	// When returning from On-Demand back to Full local mode, materialize placeholders first
	// while the cloud provider is still connected, then disconnect & unregister CFAPI cleanly.
	if mode == config.HydrationModeFull && prevSp.HydrationMode == config.HydrationModeOnDemand {
		_, _ = e.HydrateSpace(ctx, spaceID)
	}
	if err := e.db.SetSpaceHydrationMode(ctx, spaceID, mode); err != nil {
		return err
	}
	if sp, err := e.db.GetMountedSpace(ctx, spaceID); err == nil {
		e.registerAndConnectSpaceCFAPI(sp)
	}
	e.emitSnapshot()
	return nil
}

// HydrateSpace downloads/pins all files in a mounted space ("Always Keep on This Device").
func (e *Engine) HydrateSpace(ctx context.Context, spaceID string) (HydrationActionResult, error) {
	lock := e.spaceMutex(spaceID)
	lock.Lock()
	defer lock.Unlock()

	sp, err := e.db.GetMountedSpace(ctx, spaceID)
	if err != nil {
		return HydrationActionResult{}, err
	}
	nodes, err := e.db.ListSyncedNodes(ctx, spaceID)
	if err != nil {
		return HydrationActionResult{}, err
	}
	reg, hasOnDemand := e.onDemandRegistrar()
	res := HydrationActionResult{SpaceID: spaceID, Action: "hydrate"}
	for _, n := range nodes {
		if n.Kind != "file" {
			continue
		}
		osPath, pErr := winpath.ToOSPath(sp.LocalPath, n.RelPath)
		if pErr != nil {
			res.Skipped++
			continue
		}
		e.suppressor.Suppress(spaceID, n.RelPath, 5*time.Second)
		if hasOnDemand {
			if hErr := reg.HydrateFile(osPath); hErr == nil {
				res.Processed++
				continue
			}
		}
		if st, sErr := os.Stat(osPath); sErr != nil || st.Size() != n.SizeBytes {
			if dErr := e.transfers.DownloadFile(ctx, spaceID, n.NodeID, n.RelPath, osPath, n.BlobHash, n.SizeBytes); dErr != nil {
				res.Skipped++
				continue
			}
		}
		res.Processed++
	}
	e.emitSnapshot()
	return res, nil
}

// DehydrateSpace reclaims local disk space by converting synced files into cloud placeholders ("Free Up Space").
func (e *Engine) DehydrateSpace(ctx context.Context, spaceID string) (HydrationActionResult, error) {
	eff := e.cfg.Effective()
	if !eff.AllowOnDemandHydration {
		return HydrationActionResult{}, errors.New("on-demand cloud files hydration is disabled by administrator policy")
	}
	lock := e.spaceMutex(spaceID)
	lock.Lock()
	defer lock.Unlock()

	sp, err := e.db.GetMountedSpace(ctx, spaceID)
	if err != nil {
		return HydrationActionResult{}, err
	}
	nodes, err := e.db.ListSyncedNodes(ctx, spaceID)
	if err != nil {
		return HydrationActionResult{}, err
	}
	reg, hasOnDemand := e.onDemandRegistrar()
	res := HydrationActionResult{SpaceID: spaceID, Action: "dehydrate"}
	if !hasOnDemand {
		res.Message = "Windows Cloud Files On-Demand is not active for this folder"
	}
	var firstErr string
	for _, n := range nodes {
		if n.Kind != "file" {
			continue
		}
		osPath, pErr := winpath.ToOSPath(sp.LocalPath, n.RelPath)
		if pErr != nil {
			res.Skipped++
			continue
		}
		e.suppressor.Suppress(spaceID, n.RelPath, 5*time.Second)
		if hasOnDemand {
			dErr := reg.DehydrateFile(osPath)
			if dErr == nil {
				res.Processed++
				continue
			}
			if firstErr == "" {
				firstErr = dErr.Error()
			}
		}
		res.Skipped++
	}
	if res.Processed == 0 && firstErr != "" {
		res.Message = firstErr
	}
	e.emitSnapshot()
	return res, nil
}

// --- Windows Hello Biometric Step-Up Unlock ---

func (e *Engine) HelloStatus() winint.HelloStatus {
	eff := e.cfg.Effective()
	return e.helloLocker.Status(eff.EffectiveWindowsHelloAllowed, eff.EffectiveHelloCacheMinutes)
}

func (e *Engine) UnlockWithHello(title, message string) (winint.HelloStatus, error) {
	eff := e.cfg.Effective()
	st, err := e.helloLocker.Unlock(eff.EffectiveWindowsHelloAllowed, eff.EffectiveHelloCacheMinutes, title, message)
	e.emitSnapshot()
	return st, err
}

func (e *Engine) LockHello() winint.HelloStatus {
	e.helloLocker.Lock()
	st := e.HelloStatus()
	e.emitSnapshot()
	return st
}
