package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/reina0721/kanri/desktop-win/internal/config"
	"github.com/reina0721/kanri/desktop-win/internal/credstore"
	"github.com/reina0721/kanri/desktop-win/internal/state"
	"github.com/reina0721/kanri/desktop-win/internal/winint"
)

type fakeOnDemandCFAPI struct {
	registeredOnDemand map[string]bool
	unregistered       []string
	connected          map[string]winint.FetchDataCallback
	placeholders       []string
	hydrated           []string
	dehydrated         []string
}

func newFakeOnDemandCFAPI() *fakeOnDemandCFAPI {
	return &fakeOnDemandCFAPI{
		registeredOnDemand: map[string]bool{},
		connected:          map[string]winint.FetchDataCallback{},
	}
}

func (f *fakeOnDemandCFAPI) Available() bool                   { return true }
func (f *fakeOnDemandCFAPI) RegisterRoot(_, _, _ string) error { return nil }
func (f *fakeOnDemandCFAPI) UnregisterRoot(p string) error {
	f.unregistered = append(f.unregistered, p)
	delete(f.registeredOnDemand, p)
	return nil
}
func (f *fakeOnDemandCFAPI) SetInSync(_ string, _ bool) error                      { return nil }
func (f *fakeOnDemandCFAPI) SupportsOnDemand() bool                                { return true }
func (f *fakeOnDemandCFAPI) RegisterRootWithHydration(_, _, p string, od bool) error {
	f.registeredOnDemand[p] = od
	return nil
}
func (f *fakeOnDemandCFAPI) ConnectSyncRoot(p string, cb winint.FetchDataCallback) error {
	f.connected[p] = cb
	return nil
}
func (f *fakeOnDemandCFAPI) DisconnectSyncRoot(p string) error {
	delete(f.connected, p)
	return nil
}
func (f *fakeOnDemandCFAPI) CreatePlaceholder(_, rel, _ string, _, _ int64) error {
	f.placeholders = append(f.placeholders, rel)
	return nil
}
func (f *fakeOnDemandCFAPI) HydrateFile(p string) error {
	f.hydrated = append(f.hydrated, p)
	return nil
}
func (f *fakeOnDemandCFAPI) DehydrateFile(p string) error {
	f.dehydrated = append(f.dehydrated, p)
	return nil
}

func TestHydrationPolicyEnforcementAndDehydrateHydrate(t *testing.T) {
	dir := t.TempDir()
	fakeCF := newFakeOnDemandCFAPI()
	eng, err := New(Options{
		DataDir: dir,
		Creds:   credstore.NewInMemory(),
		CFAPI:   fakeCF,
		HelloPrompter: func(_, _ string) (bool, error) {
			return true, nil
		},
	})
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	defer eng.Stop()

	ctx := context.Background()
	localSpaceDir := filepath.Join(dir, "space-1")
	_ = os.MkdirAll(localSpaceDir, 0o755)
	_ = os.WriteFile(filepath.Join(localSpaceDir, "guide.md"), []byte("# Hello"), 0o644)

	_ = eng.DB().UpsertMountedSpace(ctx, state.MountedSpace{
		SpaceID:       "sp-1",
		SpaceName:     "Engineering",
		LocalPath:     localSpaceDir,
		SyncMode:      config.SyncModeManual,
		HydrationMode: config.HydrationModeFull,
	})
	_ = eng.DB().ReplaceSyncedNodes(ctx, "sp-1", []state.SyncedNode{
		{
			SpaceID:   "sp-1",
			NodeID:    "node-1",
			RelPath:   "guide.md",
			Kind:      "file",
			BlobHash:  "sha-1",
			SizeBytes: 7,
		},
	})

	// Negative control: Admin Console disables On-Demand Hydration -> mode switch and dehydrate must be rejected
	pol := config.DefaultServerPolicy()
	pol.AllowOnDemandHydration = false
	eng.Config().SetServerPolicy(pol)

	if err := eng.SetSpaceHydrationMode(ctx, "sp-1", config.HydrationModeOnDemand); err == nil {
		t.Fatalf("expected error switching to on_demand when admin policy disallows it")
	}
	if _, err := eng.DehydrateSpace(ctx, "sp-1"); err == nil {
		t.Fatalf("expected error dehydrating space when admin policy disallows it")
	}

	// Enable On-Demand Hydration -> switch succeeds, connects callback, dehydrate + hydrate invoke cfapi
	pol.AllowOnDemandHydration = true
	eng.Config().SetServerPolicy(pol)

	if err := eng.SetSpaceHydrationMode(ctx, "sp-1", config.HydrationModeOnDemand); err != nil {
		t.Fatalf("SetSpaceHydrationMode: %v", err)
	}
	if !fakeCF.registeredOnDemand[localSpaceDir] || fakeCF.connected[localSpaceDir] == nil {
		t.Fatalf("expected progressive registration and fetch callback connected")
	}
	dRes, err := eng.DehydrateSpace(ctx, "sp-1")
	if err != nil || dRes.Processed != 1 || len(fakeCF.dehydrated) != 1 {
		t.Fatalf("expected 1 dehydrated file, got res=%+v err=%v", dRes, err)
	}
	hRes, err := eng.HydrateSpace(ctx, "sp-1")
	if err != nil || hRes.Processed != 1 || len(fakeCF.hydrated) != 1 {
		t.Fatalf("expected 1 hydrated file, got res=%+v err=%v", hRes, err)
	}

	// Switching back to Full mode must hydrate, disconnect, and unregister CFAPI so folder returns to pure NTFS.
	if err := eng.SetSpaceHydrationMode(ctx, "sp-1", config.HydrationModeFull); err != nil {
		t.Fatalf("SetSpaceHydrationMode back to full: %v", err)
	}
	if fakeCF.connected[localSpaceDir] != nil {
		t.Fatalf("expected sync root disconnected in full mode")
	}
	if len(fakeCF.unregistered) == 0 {
		t.Fatalf("expected UnregisterRoot called when switching back to full mode")
	}
	if _, stillReg := fakeCF.registeredOnDemand[localSpaceDir]; stillReg {
		t.Fatalf("expected full mode never to remain registered as CFAPI sync root")
	}
}
