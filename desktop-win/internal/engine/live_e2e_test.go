package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/desktop-win/internal/config"
	"github.com/reina0721/kanri/desktop-win/internal/credstore"
	"github.com/reina0721/kanri/desktop-win/internal/state"
)

// TestLiveServerDualAuthSmoke exercises the real Engine PAT login and Browser PKCE loopback login
// against a live Kanri server when KANRI_LIVE_E2E_URL, KANRI_LIVE_E2E_USER, and KANRI_LIVE_E2E_PASS
// are provided via environment variables. Skipped by default in unit/CI runs.
func TestLiveServerDualAuthSmoke(t *testing.T) {
	serverURL := strings.TrimSpace(os.Getenv("KANRI_LIVE_E2E_URL"))
	user := strings.TrimSpace(os.Getenv("KANRI_LIVE_E2E_USER"))
	pass := strings.TrimSpace(os.Getenv("KANRI_LIVE_E2E_PASS"))
	pat := strings.TrimSpace(os.Getenv("KANRI_LIVE_E2E_PAT"))
	if serverURL == "" || user == "" || pass == "" {
		t.Skip("set KANRI_LIVE_E2E_URL, KANRI_LIVE_E2E_USER, KANRI_LIVE_E2E_PASS to run live E2E smoke test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	// 1. Live Browser PKCE Loopback Login (including pre-seeded stale revoked clientId)
	eng, err := New(Options{
		DataDir: t.TempDir(),
		Creds:   credstore.NewInMemory(),
	})
	if err != nil {
		t.Fatalf("New engine: %v", err)
	}
	defer func() { _ = eng.Stop() }()

	// Seed a stale revoked clientId to prove fresh login never gets poisoned by prior revocations.
	_ = eng.DB().SaveAccount(ctx, state.Account{
		ServerURL: serverURL,
		ClientID:  "cli_01a2807c097f6d086a19da7e869f5a2f",
		AccountID: "01a2807a-f602-7e36-b300-1df6b119b897",
	})

	flow, err := eng.StartBrowserLogin(ctx, serverURL, "Kanri-Live-PKCE-Verify")
	if err != nil {
		t.Fatalf("StartBrowserLogin: %v", err)
	}

	// Authenticate browser session and approve the PKCE session
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar, Timeout: 15 * time.Second}
	loginBody, _ := json.Marshal(map[string]string{"identifier": user, "password": pass})
	resp, err := browser.Post(strings.TrimRight(serverURL, "/")+"/api/v1/auth/login", "application/json", bytes.NewReader(loginBody))
	if err != nil {
		t.Fatalf("browser login: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		t.Fatalf("browser login HTTP %d", resp.StatusCode)
	}

	approveResp, err := browser.Post(strings.TrimRight(serverURL, "/")+"/api/v1/sync/auth/sessions/"+flow.SessionID+"/approve", "application/json", bytes.NewReader([]byte("{}")))
	if err != nil {
		t.Fatalf("approve session: %v", err)
	}
	var approveEnv struct {
		Data struct {
			RedirectURL string `json:"redirectUrl"`
			ManualCode  string `json:"manualCode"`
		} `json:"data"`
	}
	_ = json.NewDecoder(approveResp.Body).Decode(&approveEnv)
	_ = approveResp.Body.Close()
	if approveResp.StatusCode >= 400 || approveEnv.Data.RedirectURL == "" {
		t.Fatalf("approve failed: status=%d redirect=%q", approveResp.StatusCode, approveEnv.Data.RedirectURL)
	}

	// Hit the local loopback callback exactly as the browser redirect does!
	cbResp, err := http.Get(approveEnv.Data.RedirectURL)
	if err != nil {
		t.Fatalf("loopback callback: %v", err)
	}
	_ = cbResp.Body.Close()
	if cbResp.StatusCode != http.StatusOK {
		t.Fatalf("loopback callback HTTP %d", cbResp.StatusCode)
	}

	// Wait for Engine background goroutine to finish exchange + registerClient + emitSnapshot
	deadline := time.Now().Add(15 * time.Second)
	var snap StatusSnapshot
	for time.Now().Before(deadline) {
		snap = eng.Snapshot(ctx)
		if snap.SignedIn {
			break
		}
		if snap.AuthFlow != nil && snap.AuthFlow.State == "failed" {
			t.Fatalf("browser PKCE login failed: %s", snap.AuthFlow.Error)
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !snap.SignedIn || snap.Account == nil || snap.Account.ClientID == "" {
		t.Fatalf("timed out waiting for SignedIn=true, authFlow=%+v", snap.AuthFlow)
	}
	spaces, err := eng.ListAvailableSpaces(ctx)
	if err != nil {
		t.Fatalf("ListAvailableSpaces after PKCE: %v", err)
	}
	t.Logf("LIVE PKCE OK: user=%s clientId=%s spaces=%d", snap.Account.Username, snap.Account.ClientID, len(spaces))
	_ = eng.Logout(ctx, true)

	// 2. Live PAT Login (uses KANRI_LIVE_E2E_PAT if provided, otherwise mints and cleans up a 1-day test PAT)
	var tempPATID string
	if pat == "" {
		patReqBody, _ := json.Marshal(map[string]any{
			"name":          "kanri-live-e2e-temp",
			"scopes":        []string{"profile:read", "spaces:read", "files:preview", "files:download", "files:write", "files:delete", "sync:pull", "sync:push"},
			"expiresInDays": 1,
		})
		patResp, err := browser.Post(strings.TrimRight(serverURL, "/")+"/api/v1/me/tokens", "application/json", bytes.NewReader(patReqBody))
		if err != nil {
			t.Fatalf("create temp PAT: %v", err)
		}
		var patEnv struct {
			Data struct {
				Token string `json:"token"`
				Item  struct {
					ID string `json:"id"`
				} `json:"item"`
			} `json:"data"`
		}
		_ = json.NewDecoder(patResp.Body).Decode(&patEnv)
		_ = patResp.Body.Close()
		if patResp.StatusCode >= 400 || patEnv.Data.Token == "" {
			t.Fatalf("create temp PAT failed: status=%d", patResp.StatusCode)
		}
		pat = patEnv.Data.Token
		tempPATID = patEnv.Data.Item.ID
		defer func() {
			if tempPATID == "" {
				return
			}
			delReq, _ := http.NewRequest(http.MethodDelete, strings.TrimRight(serverURL, "/")+"/api/v1/me/tokens/"+tempPATID, nil)
			if resp, err := browser.Do(delReq); err == nil {
				_ = resp.Body.Close()
			}
		}()
	}

	engPat, err := New(Options{
		DataDir: t.TempDir(),
		Creds:   credstore.NewInMemory(),
	})
	if err != nil {
		t.Fatalf("New PAT engine: %v", err)
	}
	defer func() { _ = engPat.Stop() }()

	// Seed a stale revoked clientId here too, AND pass whitespace/quotes around the PAT to test sanitization.
	_ = engPat.DB().SaveAccount(ctx, state.Account{
		ServerURL: serverURL,
		ClientID:  "cli_01a2807c097f6d086a19da7e869f5a2f",
		AccountID: "01a2807a-f602-7e36-b300-1df6b119b897",
	})

	acc, err := engPat.LoginWithPAT(ctx, serverURL, "  \""+pat+"\"\n", "Kanri-Live-PAT-Verify")
	if err != nil {
		t.Fatalf("LoginWithPAT failed: %v", err)
	}
	patSpaces, err := engPat.ListAvailableSpaces(ctx)
	if err != nil {
		t.Fatalf("ListAvailableSpaces after PAT: %v", err)
	}
	t.Logf("LIVE PAT OK: user=%s clientId=%s spaces=%d", acc.Username, acc.ClientID, len(patSpaces))

	// 3. Live Full-Mode Mount + Real File Pull (non-empty space) + Bidirectional SyncSpace
	if mountSpaceID := strings.TrimSpace(os.Getenv("KANRI_LIVE_E2E_SPACE_ID")); mountSpaceID != "" {
		mountDir := filepath.Join(t.TempDir(), "LiveFullSpace")
		mounted, mErr := engPat.MountSpace(ctx, MountSpaceRequest{
			SpaceID:       mountSpaceID,
			SpaceName:     "LiveE2ESpace",
			LocalPath:     mountDir,
			SyncMode:      config.SyncModeManual,
			HydrationMode: config.HydrationModeFull,
		})
		if mErr != nil {
			t.Fatalf("MountSpace(full) on live non-empty space failed: %v", mErr)
		}
		syncedNodes, _ := engPat.DB().ListSyncedNodes(ctx, mountSpaceID)
		if len(syncedNodes) == 0 {
			t.Fatalf("expected non-empty synced nodes for space %s", mountSpaceID)
		}
		// Verify we can directly open and read the local directory and a downloaded file as pure NTFS!
		entries, rErr := os.ReadDir(mountDir)
		if rErr != nil {
			t.Fatalf("os.ReadDir(%s) failed: %v", mountDir, rErr)
		}
		// Verify manual SyncSpace detects a local file without auto-pushing
		probeFile := filepath.Join(mountDir, "kanri-live-e2e-check.txt")
		if wErr := os.WriteFile(probeFile, []byte("live-e2e-ok"), 0o644); wErr != nil {
			t.Fatalf("WriteFile in mounted full-mode folder failed: %v", wErr)
		}
		syncRes, sErr := engPat.SyncSpace(ctx, mountSpaceID)
		if sErr != nil {
			t.Fatalf("SyncSpace(manual) failed: %v", sErr)
		}
		if syncRes.PendingLocal != 1 || syncRes.Pushed != 0 {
			t.Fatalf("expected PendingLocal=1 Pushed=0 in manual mode, got %+v", syncRes)
		}
		_ = os.Remove(probeFile)
		_ = engPat.UnmountSpace(ctx, mountSpaceID, false)
		t.Logf("LIVE FULL MOUNT + SYNC OK: space=%s rev=%d nodes=%d rootEntries=%d", mounted.SpaceID, mounted.HeadRevision, len(syncedNodes), len(entries))
	}

	_ = engPat.Logout(ctx, true)
}
