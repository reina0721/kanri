package app

import (
	"bytes"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/reina0721/kanri/desktop-win/internal/credstore"
	"github.com/reina0721/kanri/desktop-win/internal/engine"
	"github.com/reina0721/kanri/desktop-win/internal/updater"
)

func TestBuildTrayIconsProducesValidPNGsForAllStates(t *testing.T) {
	icons := BuildTrayIcons()
	states := []engine.TrayState{
		engine.TrayStateSignedOut,
		engine.TrayStateSynced,
		engine.TrayStateSyncing,
		engine.TrayStatePending,
		engine.TrayStateAttention,
	}
	for _, st := range states {
		raw := icons.ForState(st, 1)
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("state %s produced invalid PNG: %v", st, err)
		}
		if img.Bounds().Dx() != 32 || img.Bounds().Dy() != 32 {
			t.Fatalf("state %s icon bounds = %v, want 32x32", st, img.Bounds())
		}
	}
}

func TestAPIHandlerSnapshotAndSystemLocale(t *testing.T) {
	eng, err := engine.New(engine.Options{
		DataDir: t.TempDir(),
		Creds:   credstore.NewInMemory(),
	})
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	defer func() { _ = eng.Stop() }()

	h := NewAPIHandler(eng, updater.New(engine.AppVersion, ""), func() (string, error) {
		return `C:\Kanri\Picked`, nil
	})

	// 1. /api/desktop/snapshot
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/desktop/snapshot", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("snapshot HTTP %d", rec.Code)
	}
	var snap engine.StatusSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	if snap.TrayState != engine.TrayStateSignedOut || snap.AppVersion != engine.AppVersion {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}

	// 2. /api/desktop/pick-folder
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, httptest.NewRequest(http.MethodPost, "/api/desktop/pick-folder", bytes.NewReader([]byte(`{}`))))
	if rec2.Code != http.StatusOK {
		t.Fatalf("pick-folder HTTP %d", rec2.Code)
	}
	var picked struct {
		Path string `json:"path"`
	}
	_ = json.Unmarshal(rec2.Body.Bytes(), &picked)
	if picked.Path != `C:\Kanri\Picked` {
		t.Fatalf("picked path = %q", picked.Path)
	}
}
