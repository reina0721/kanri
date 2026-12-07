package setup_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/setup"
)

func TestLoopbackAndTokenEnforcement(t *testing.T) {
	coord, err := setup.NewSetupCoordinator(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	if coord.Mode() != setup.ModeSetup || len(coord.SetupToken()) != 32 {
		t.Fatalf("unexpected coordinator init: mode=%s tokenLen=%d", coord.Mode(), len(coord.SetupToken()))
	}

	reqLocal := httptest.NewRequest(http.MethodPost, "/api/v1/system/setup/apply", nil)
	reqLocal.RemoteAddr = "127.0.0.1:54321"
	if !setup.IsLoopbackRequest(reqLocal) || coord.RequiresToken(reqLocal) {
		t.Fatal("direct 127.0.0.1 request should skip setup token")
	}

	reqLocalIPv6 := httptest.NewRequest(http.MethodPost, "/api/v1/system/setup/apply", nil)
	reqLocalIPv6.RemoteAddr = "[::1]:54321"
	if !setup.IsLoopbackRequest(reqLocalIPv6) || coord.RequiresToken(reqLocalIPv6) {
		t.Fatal("direct ::1 request should skip setup token")
	}

	reqProxiedRemote := httptest.NewRequest(http.MethodPost, "/api/v1/system/setup/apply", nil)
	reqProxiedRemote.RemoteAddr = "127.0.0.1:54321"
	reqProxiedRemote.Header.Set("X-Forwarded-For", "203.0.113.10")
	if setup.IsLoopbackRequest(reqProxiedRemote) || !coord.RequiresToken(reqProxiedRemote) {
		t.Fatal("reverse-proxied remote request must require setup token")
	}

	reqLAN := httptest.NewRequest(http.MethodPost, "/api/v1/system/setup/apply", nil)
	reqLAN.RemoteAddr = "192.168.1.50:54321"
	if setup.IsLoopbackRequest(reqLAN) || !coord.RequiresToken(reqLAN) {
		t.Fatal("LAN request must require setup token")
	}

	if !coord.ValidateToken(coord.SetupToken()) || coord.ValidateToken("wrong-token") || coord.ValidateToken("") {
		t.Fatal("token validation failed")
	}

	forced, err := setup.NewSetupCoordinator(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	if !forced.RequiresToken(reqLocal) {
		t.Fatal("forced mode must require setup token even on loopback")
	}
}

func TestSwitchboardHotSwapAndStopOwnership(t *testing.T) {
	sb := setup.NewSwitchboard()
	stopped := 0
	setupH := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	runH := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })

	if !sb.ClaimBind(setupH, "127.0.0.1:30000", func(context.Context) error { stopped++; return nil }) {
		t.Fatal("first ClaimBind must succeed")
	}
	if sb.ClaimBind(runH, "127.0.0.1:30000", nil) {
		t.Fatal("second ClaimBind must fail")
	}

	rec1 := httptest.NewRecorder()
	sb.Dispatch().ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec1.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected setup handler 503, got %d", rec1.Code)
	}

	if err := sb.StageRunning(runH); err != nil {
		t.Fatal(err)
	}
	if err := sb.Commit(); err != nil {
		t.Fatal(err)
	}

	rec2 := httptest.NewRecorder()
	sb.Dispatch().ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected running handler 200 after commit, got %d", rec2.Code)
	}

	// Setup-side stop must NOT close the live socket after Commit.
	if err := sb.StopOwned(t.Context(), false); err != nil || stopped != 0 {
		t.Fatalf("setup stop closed committed listener: stopped=%d err=%v", stopped, err)
	}
	// Running-side stop MUST close the socket once.
	if err := sb.StopOwned(t.Context(), true); err != nil || stopped != 1 {
		t.Fatalf("running stop did not close committed listener: stopped=%d err=%v", stopped, err)
	}
}
