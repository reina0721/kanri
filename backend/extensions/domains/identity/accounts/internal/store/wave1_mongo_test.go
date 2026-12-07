package store_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/store"
	"github.com/reina0721/kanri/backend/tests/compat/testdata/mongoadapters"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
)

type staticClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *staticClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *staticClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func TestWave1StoreMongoPoliciesSessionsLifecycleAndMemorial(t *testing.T) {
	ctx, db := mongotest.MongoDatabase(t, 45*time.Second)
	native := mongoadapters.Database{DB: db}
	if err := store.Ensure(ctx, db, mongoadapters.ForDatabase(db)); err != nil {
		t.Fatalf("ensure indexes: %v", err)
	}
	clk := &staticClock{now: time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)}
	st, err := store.NewWithCache(native.Connection(), native, nil, clk)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Default registration policy is invite_only.
	policy, err := st.GetRegistrationPolicy(ctx)
	if err != nil || policy.Mode != api.RegistrationModeInviteOnly {
		t.Fatalf("expected default invite_only policy, got %+v err=%v", policy, err)
	}
	updatedPolicy, err := st.SetRegistrationPolicy(ctx, api.RegistrationModeQuizPass, "admin-1", clk.Now().UnixMilli())
	if err != nil || updatedPolicy.Mode != api.RegistrationModeQuizPass {
		t.Fatalf("set policy failed: %+v err=%v", updatedPolicy, err)
	}

	// 2. Entrance quiz bank fallback + admin replacement + atomic CAS pass consume race.
	defaults, err := st.ListQuizQuestions(ctx, true)
	if err != nil || len(defaults) < 5 {
		t.Fatalf("expected >=5 default quiz questions, got %d err=%v", len(defaults), err)
	}
	custom := []api.QuizQuestion{
		{QuestionID: "q1", Prompt: "2+2=?", Options: []string{"3", "4"}, CorrectIndex: 1, Active: true},
		{QuestionID: "q2", Prompt: "Hidden", Options: []string{"A", "B"}, CorrectIndex: 0, Active: false},
	}
	if _, err := st.ReplaceQuizQuestions(ctx, custom, "admin-1", clk.Now().UnixMilli()); err != nil {
		t.Fatalf("replace quiz bank: %v", err)
	}
	activeQs, err := st.ListQuizQuestions(ctx, true)
	if err != nil || len(activeQs) != 1 || activeQs[0].QuestionID != "q1" {
		t.Fatalf("expected 1 active custom question, got %+v err=%v", activeQs, err)
	}
	passHash := credentials.HashSessionToken("raw-pass-token-1")
	now := clk.Now().UnixMilli()
	if err := st.CreateQuizPass(ctx, passHash, 100, true, now, now+(30*time.Minute).Milliseconds()); err != nil {
		t.Fatalf("create quiz pass: %v", err)
	}
	ok, err := st.CheckQuizPass(ctx, passHash, now)
	if err != nil || !ok {
		t.Fatalf("expected valid quiz pass: ok=%v err=%v", ok, err)
	}
	var passWins atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			consumed, cerr := st.ConsumeQuizPass(ctx, passHash, now)
			if cerr != nil {
				t.Errorf("consume quiz pass error: %v", cerr)
				return
			}
			if consumed {
				passWins.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	if passWins.Load() != 1 {
		t.Fatalf("expected exactly 1 atomic CAS quiz pass consume, got %d", passWins.Load())
	}

	// 3. Seed an account, test ByUID, enriched sessions, trust toggle, and LifecycleState hydration.
	uid := int64(42)
	err = native.Within(ctx, func(tx context.Context) error {
		return st.InsertAccount(tx, api.Credentials{
			UUID:       "acct-42",
			UID:        &uid,
			Email:      "User42@example.test",
			EmailLower: "user42@example.test",
			Password:   "argon2-placeholder",
			Token:      "legacy-tok",
			Roles:      []string{"user"},
			Factor:     "none",
			Created:    now,
			Edited:     now,
		})
	})
	if err != nil {
		t.Fatalf("insert account: %v", err)
	}
	byUID, err := st.ByUID(ctx, 42)
	if err != nil || byUID.UUID != "acct-42" {
		t.Fatalf("ByUID mismatch: %+v err=%v", byUID, err)
	}

	sid, err := st.CreateSessionWithMeta(ctx, "acct-42", 42, "sess-raw-1", api.SessionMeta{
		UserAgent:         "DokiBrowser/1.0",
		MaskedIP:          "203.0.113.0/24",
		IPHash:            credentials.HashSessionToken("203.0.113.55"),
		GeoCountry:        "JP",
		GeoRegion:         "Tokyo",
		GeoCity:           "Shibuya",
		DeviceFingerprint: "fp-device-1",
	}, now, now+(24*time.Hour).Milliseconds())
	if err != nil {
		t.Fatalf("CreateSessionWithMeta: %v", err)
	}
	matched, err := st.SetSessionTrusted(ctx, "acct-42", sid, true, now+1000)
	if err != nil || !matched {
		t.Fatalf("SetSessionTrusted(true) failed: matched=%v err=%v", matched, err)
	}
	listed, err := st.ListActiveSessions(ctx, "acct-42", now+2000)
	if err != nil || len(listed) != 1 || listed[0].MaskedIP != "203.0.113.0/24" || listed[0].GeoRegion != "Tokyo" || !listed[0].Trusted || listed[0].TrustedAt == nil {
		t.Fatalf("unexpected listed sessions: %+v err=%v", listed, err)
	}
	signals, err := st.ListRecentSessionSignals(ctx, "acct-42", 10)
	if err != nil || len(signals) != 1 || signals[0].DeviceFingerprint != "fp-device-1" {
		t.Fatalf("unexpected session signals: %+v err=%v", signals, err)
	}

	// 4. Memorialize revokes all sessions & exposes accounts.lifecycle@1.0.0.
	memRec, err := st.SetMemorialized(ctx, 42, "In loving memory", api.MemorialCommentsFollowersOnly, "admin-1", now+3000)
	if err != nil || memRec.LifecycleState != access.LifecycleMemorialized || memRec.MemorialCommentPolicy != api.MemorialCommentsFollowersOnly {
		t.Fatalf("SetMemorialized failed: %+v err=%v", memRec, err)
	}
	if _, valid, err := st.ResolveSessionDirect(ctx, "sess-raw-1"); err != nil || valid {
		t.Fatalf("expected session revoked on memorialize: valid=%v err=%v", valid, err)
	}
	lc, found, err := st.Lifecycle().GetLifecycle(ctx, "acct-42")
	if err != nil || !found || lc.State != access.LifecycleMemorialized || lc.MemorialCommentPolicy != api.MemorialCommentsFollowersOnly || lc.MemorializedAt == 0 {
		t.Fatalf("unexpected lifecycle projection: %+v found=%v err=%v", lc, found, err)
	}
	batchLC, err := st.Lifecycle().BatchLifecycle(ctx, []string{"acct-42", "missing"})
	if err != nil || len(batchLC) != 1 || batchLC["acct-42"].State != access.LifecycleMemorialized {
		t.Fatalf("unexpected batch lifecycle: %+v err=%v", batchLC, err)
	}
	if _, err := st.ClearMemorialized(ctx, 42, "admin-1", now+4000); err != nil {
		t.Fatalf("ClearMemorialized: %v", err)
	}

	// 5. Deactivation cooling-off -> cancel -> re-request -> due sweep -> anonymization.
	delAt := now + (14 * 24 * time.Hour).Milliseconds()
	deactRec, err := st.RequestDeactivation(ctx, "acct-42", 14, now+5000, delAt)
	if err != nil || deactRec.LifecycleState != access.LifecycleDeactivating || deactRec.CoolingOffDays != 14 {
		t.Fatalf("RequestDeactivation failed: %+v err=%v", deactRec, err)
	}
	// If a session existed while deactivating (e.g. direct row), ResolveSessionDirect hydrates LifecycleState.
	if _, err := st.CreateSession(ctx, "acct-42", 42, "sess-frozen-check", "ua", now+5000, delAt); err != nil {
		t.Fatal(err)
	}
	p, valid, err := st.ResolveSessionDirect(ctx, "sess-frozen-check")
	if err != nil || !valid || p.LifecycleState != access.LifecycleDeactivating || !p.IsFrozen() {
		t.Fatalf("expected Principal.LifecycleState=deactivating, got %+v valid=%v err=%v", p, valid, err)
	}

	canceled, err := st.CancelDeactivation(ctx, "acct-42", now+6000)
	if err != nil || !canceled {
		t.Fatalf("CancelDeactivation failed: canceled=%v err=%v", canceled, err)
	}
	if _, err := st.RequestDeactivation(ctx, "acct-42", 7, now+7000, now+7000+(7*24*time.Hour).Milliseconds()); err != nil {
		t.Fatalf("second RequestDeactivation: %v", err)
	}
	dueBefore, err := st.ListDueDeactivations(ctx, now+8000, 10)
	if err != nil || len(dueBefore) != 0 {
		t.Fatalf("expected 0 due before cooling-off expires, got %v err=%v", dueBefore, err)
	}
	afterDue := now + 7000 + (8 * 24 * time.Hour).Milliseconds()
	dueAfter, err := st.ListDueDeactivations(ctx, afterDue, 10)
	if err != nil || len(dueAfter) != 1 || dueAfter[0] != "acct-42" {
		t.Fatalf("expected acct-42 due, got %v err=%v", dueAfter, err)
	}
	fin, err := st.FinalizeDeactivation(ctx, "acct-42", afterDue)
	if err != nil || !fin {
		t.Fatalf("FinalizeDeactivation failed: fin=%v err=%v", fin, err)
	}
	anon, err := st.ByAccountID(ctx, "acct-42")
	if err != nil || anon.LifecycleState != access.LifecycleAnonymized || anon.Password != "" || anon.Token != "" || anon.Email != "deleted-acct-42@anonymized.invalid" {
		t.Fatalf("expected anonymized scrubbed account, got %+v err=%v", anon, err)
	}
}
