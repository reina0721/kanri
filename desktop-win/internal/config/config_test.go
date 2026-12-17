package config

import "testing"

func TestResolveEffectiveEnforcesAdminConsoleCaps(t *testing.T) {
	server := DefaultServerPolicy()
	server.AllowAutoSync = false
	server.MaxUploadRateKbps = 512
	server.MaxDownloadRateKbps = 2048
	server.AllowExplorerIntegration = false

	prefs := DefaultUserPrefs()
	prefs.DefaultSyncMode = SyncModeAuto
	prefs.UploadRateKbps = 0       // user asked unlimited -> must clamp to 512
	prefs.DownloadRateKbps = 10000 // user asked 10000 -> must clamp to 2048
	prefs.ExplorerIntegration = true

	eff := ResolveEffective(prefs, server)
	if eff.EffectiveSyncMode != SyncModeManual {
		t.Fatalf("expected manual mode when AllowAutoSync=false, got %s", eff.EffectiveSyncMode)
	}
	if eff.EffectiveUploadRateKbps != 512 {
		t.Fatalf("expected upload cap 512, got %d", eff.EffectiveUploadRateKbps)
	}
	if eff.EffectiveDownloadRateKbps != 2048 {
		t.Fatalf("expected download cap 2048, got %d", eff.EffectiveDownloadRateKbps)
	}
	if eff.EffectiveExplorerIntegration {
		t.Fatalf("expected explorer integration forced false by admin policy")
	}

	// Lower local limit than server cap is respected
	prefs.UploadRateKbps = 256
	eff2 := ResolveEffective(prefs, server)
	if eff2.EffectiveUploadRateKbps != 256 {
		t.Fatalf("expected lower local rate 256 preserved, got %d", eff2.EffectiveUploadRateKbps)
	}
}

func TestResolveEffectiveEnforcesHydrationMultiAccountAndHelloPolicy(t *testing.T) {
	server := DefaultServerPolicy()
	server.AllowOnDemandHydration = false
	server.DefaultHydrationMode = HydrationModeOnDemand
	server.AllowMultiAccount = false
	server.AllowWindowsHelloUnlock = false
	server.WindowsHelloCacheMinutes = 999 // exceeds 240 max cap

	eff := ResolveEffective(DefaultUserPrefs(), server)
	if eff.EffectiveHydrationMode != HydrationModeFull {
		t.Fatalf("expected full hydration when AllowOnDemandHydration=false, got %s", eff.EffectiveHydrationMode)
	}
	if eff.EffectiveMultiAccountAllowed {
		t.Fatalf("expected multi-account disabled when AllowMultiAccount=false")
	}
	if eff.EffectiveWindowsHelloAllowed {
		t.Fatalf("expected Windows Hello disabled when AllowWindowsHelloUnlock=false")
	}
	if eff.EffectiveHelloCacheMinutes != 240 {
		t.Fatalf("expected Hello cache clamped to 240, got %d", eff.EffectiveHelloCacheMinutes)
	}

	server.AllowOnDemandHydration = true
	server.DefaultHydrationMode = HydrationModeOnDemand
	server.WindowsHelloCacheMinutes = 0
	eff2 := ResolveEffective(DefaultUserPrefs(), server)
	if eff2.EffectiveHydrationMode != HydrationModeOnDemand {
		t.Fatalf("expected on_demand hydration when enabled, got %s", eff2.EffectiveHydrationMode)
	}
	if eff2.EffectiveHelloCacheMinutes != 15 {
		t.Fatalf("expected default Hello cache 15 when <= 0, got %d", eff2.EffectiveHelloCacheMinutes)
	}
}

func TestManagerPersistRoundTrip(t *testing.T) {
	dir := t.TempDir()
	mgr, err := NewManager(dir)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	if err := mgr.UpdatePrefs(func(p *UserPrefs) {
		p.Language = "ja"
		p.UploadRateKbps = 1024
	}); err != nil {
		t.Fatalf("UpdatePrefs: %v", err)
	}

	reloaded, err := NewManager(dir)
	if err != nil {
		t.Fatalf("reload NewManager: %v", err)
	}
	if reloaded.Prefs().Language != "ja" || reloaded.Prefs().UploadRateKbps != 1024 {
		t.Fatalf("persisted prefs mismatch: %+v", reloaded.Prefs())
	}
	if reloaded.Prefs().InstallationID == "" || reloaded.Prefs().InstallationID != mgr.Prefs().InstallationID {
		t.Fatalf("expected stable auto-generated InstallationID across reload, got %q vs %q", reloaded.Prefs().InstallationID, mgr.Prefs().InstallationID)
	}
}

func TestResolveEffectivePreservesBooleansWhenTTLZero(t *testing.T) {
	// Regression test for ISS-038: older or partial /api/v1/site/config responses that omit
	// authSessionTtlSeconds must NOT wipe server boolean policies!
	server := ServerPolicy{
		DesktopSyncEnabled:       false,
		AllowBrowserAuth:         false,
		AllowAutoSync:            false,
		AllowExplorerIntegration: false,
		AllowOnDemandHydration:   false,
		AllowMultiAccount:        false,
		AllowWindowsHelloUnlock:  false,
		AuthSessionTTLSeconds:    0,
		DesktopDownloadURL:       "https://example.com/KanriDesktop-Setup.exe",
	}
	eff := ResolveEffective(DefaultUserPrefs(), server)
	if eff.DesktopSyncEnabled || eff.AllowBrowserAuth || eff.AllowAutoSync || eff.EffectiveExplorerIntegration || eff.EffectiveNavPaneIntegration || eff.EffectiveMultiAccountAllowed || eff.EffectiveWindowsHelloAllowed {
		t.Fatalf("expected false server booleans to be preserved even when AuthSessionTTLSeconds==0, got %+v", eff)
	}
	if eff.AuthSessionTTLSeconds != 300 || eff.PlanTTLMinutes != 60 {
		t.Fatalf("expected missing numeric TTLs filled with safe defaults, got authTTL=%d planTTL=%d", eff.AuthSessionTTLSeconds, eff.PlanTTLMinutes)
	}
	if eff.DesktopDownloadURL != "https://example.com/KanriDesktop-Setup.exe" {
		t.Fatalf("expected DesktopDownloadURL preserved, got %q", eff.DesktopDownloadURL)
	}
}
