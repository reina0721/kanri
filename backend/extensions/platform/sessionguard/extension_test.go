package sessionguard_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/extensions/platform/sessionguard"
)

func TestBindProofsRequiresResolverAndPermissionCheck(t *testing.T) {
	if _, err := sessionguard.BindProofs(sessionguard.ProofInputs{}); err == nil {
		t.Fatal("expected error when proofs are missing")
	}
	res := sessionguard.NewSessionResolvers()
	perms := sessionguard.NewPermissionChecks()
	if err := res.AddResolver(func(_ context.Context, raw string) (access.Principal, bool, error) {
		if raw == "tok" {
			return access.Principal{AccountID: "acct-1", UID: 7, SessionID: "sess-1"}, true, nil
		}
		return access.Principal{}, false, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := perms.AddPermissionCheck(func(_ context.Context, p access.Principal, code string) (bool, error) {
		return p.AccountID == "acct-1" && code == "admin.test", nil
	}); err != nil {
		t.Fatal(err)
	}
	auth, err := sessionguard.BindProofs(sessionguard.ProofInputs{
		SessionResolvers: res,
		PermissionChecks: perms,
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer tok")
	w := httptest.NewRecorder()
	var called bool
	auth.RequirePermission("admin.test", func(w http.ResponseWriter, _ *http.Request, p access.Principal) {
		called = p.AccountID == "acct-1" && p.AuthMethod == access.AuthBearer
		w.WriteHeader(http.StatusOK)
	}).ServeHTTP(w, req)
	if !called || w.Code != http.StatusOK {
		t.Fatalf("expected authorized pass, got called=%v code=%d", called, w.Code)
	}
}

func TestBindProofsOptionalPATAndRiskGuardSlots(t *testing.T) {
	res := sessionguard.NewSessionResolvers()
	perms := sessionguard.NewPermissionChecks()
	_ = res.AddResolver(func(context.Context, string) (access.Principal, bool, error) { return access.Principal{}, false, nil })
	_ = perms.AddPermissionCheck(func(context.Context, access.Principal, string) (bool, error) { return true, nil })

	pats := sessionguard.NewPATResolvers()
	if err := pats.AddPATResolver(nil); err == nil {
		t.Fatal("nil PATResolver must fail")
	}
	if err := pats.AddPATResolver(func(_ context.Context, tok string) (access.Principal, bool, error) {
		if tok == "kr_pat_demo" {
			return access.Principal{AccountID: "acct-9", UID: 9, ScopeList: "read"}, true, nil
		}
		return access.Principal{}, false, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := pats.AddPATResolver(func(context.Context, string) (access.Principal, bool, error) { return access.Principal{}, false, nil }); err == nil {
		t.Fatal("duplicate PATResolver must fail")
	}

	caps := sessionguard.NewCapabilityGuards()
	if err := caps.AddCapabilityGuard(func(context.Context, string, string) (access.CapabilityDecision, error) {
		return access.CapabilityDecision{Allowed: false}, nil
	}); err != nil {
		t.Fatal(err)
	}
	captchas := sessionguard.NewCaptchaGuards()
	if err := captchas.AddCaptchaGuard(func(context.Context, string, string, string, string) (bool, bool, error) {
		return false, true, nil
	}); err != nil {
		t.Fatal(err)
	}
	levels := sessionguard.NewLevelGuards()
	if err := levels.AddLevelGuard(func(context.Context, string, string) (bool, int, int, error) {
		return false, 2, 0, nil
	}); err != nil {
		t.Fatal(err)
	}

	auth, err := sessionguard.BindProofs(sessionguard.ProofInputs{
		SessionResolvers: res,
		PermissionChecks: perms,
		PATResolvers:     pats,
		CapabilityGuards: caps,
		CaptchaGuards:    captchas,
		LevelGuards:      levels,
	})
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/pat", nil)
	req.Header.Set("Authorization", "Bearer kr_pat_demo")
	w := httptest.NewRecorder()
	var got access.Principal
	auth.RequireSession(func(w http.ResponseWriter, r *http.Request, p access.Principal) {
		got = p
		if !auth.RequireScope(w, r, p, "read") {
			t.Error("expected read scope to pass")
		}
		w.WriteHeader(http.StatusOK)
	}).ServeHTTP(w, req)
	if w.Code != http.StatusOK || got.AuthMethod != access.AuthPAT || got.AccountID != "acct-9" {
		t.Fatalf("PAT binding failed: code=%d p=%+v", w.Code, got)
	}
	if auth.RequireCapability(httptest.NewRecorder(), req, got, "dm") {
		t.Fatal("expected wired CapabilityGuard to deny")
	}
	if auth.RequireCaptcha(httptest.NewRecorder(), req, "login", "127.0.0.1", got.AccountID) {
		t.Fatal("expected wired CaptchaGuard to deny")
	}
	if auth.RequireLevel(httptest.NewRecorder(), req, got, "upload") {
		t.Fatal("expected wired LevelGuard to deny")
	}
}
