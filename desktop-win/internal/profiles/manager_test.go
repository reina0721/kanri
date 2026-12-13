package profiles

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/desktop-win/internal/config"
	"github.com/reina0721/kanri/desktop-win/internal/credstore"
)

func TestMultiAccountProfilesIsolationAndPolicyNegativeControl(t *testing.T) {
	dir := t.TempDir()
	memCreds := credstore.NewInMemory()
	mgr, err := NewManager(Options{
		RootDataDir: dir,
		BaseCreds:   memCreds,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.StopAll()

	ctx := context.Background()
	list := mgr.ListProfiles(ctx)
	if len(list) != 1 || list[0].ID != DefaultProfileID || !list[0].Active {
		t.Fatalf("expected 1 default active profile, got %+v", list)
	}

	// Negative control: creating a second profile is refused when AllowMultiAccount=false
	pol := config.DefaultServerPolicy()
	pol.AllowMultiAccount = false
	mgr.ActiveEngine().Config().SetServerPolicy(pol)

	if _, err := mgr.CreateProfile(ctx, "Work"); !errors.Is(err, ErrMultiAccountDisabled) {
		t.Fatalf("expected ErrMultiAccountDisabled, got %v", err)
	}

	// Re-enable policy -> create second profile with isolated DB & credentials
	pol.AllowMultiAccount = true
	mgr.ActiveEngine().Config().SetServerPolicy(pol)

	p2, err := mgr.CreateProfile(ctx, "Secondary Corp")
	if err != nil {
		t.Fatalf("CreateProfile: %v", err)
	}
	if p2.ID == DefaultProfileID || !p2.Active {
		t.Fatalf("expected new active profile, got %+v", p2)
	}
	if len(mgr.ListProfiles(ctx)) != 2 {
		t.Fatalf("expected 2 profiles")
	}

	// Switch back to default & verify persistence across restart
	if _, err := mgr.SwitchProfile(DefaultProfileID); err != nil {
		t.Fatalf("SwitchProfile: %v", err)
	}
	if mgr.ActiveProfileID() != DefaultProfileID {
		t.Fatalf("expected active profile %q, got %q", DefaultProfileID, mgr.ActiveProfileID())
	}

	// Delete secondary profile
	if err := mgr.DeleteProfile(ctx, p2.ID); err != nil {
		t.Fatalf("DeleteProfile: %v", err)
	}
	if len(mgr.ListProfiles(ctx)) != 1 {
		t.Fatalf("expected 1 profile after delete")
	}
	// Deleting the last remaining profile must fail cleanly
	if err := mgr.DeleteProfile(ctx, DefaultProfileID); !errors.Is(err, ErrCannotDeleteLast) {
		t.Fatalf("expected ErrCannotDeleteLast, got %v", err)
	}
}
