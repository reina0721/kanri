package store

import (
	"errors"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
)

func TestAnalyticsSecurityPostureAndOrgSessionsGovernance(t *testing.T) {
	ctx := t.Context()
	ms := memstore.New("accounts-analytics")
	if err := Ensure(ctx, ms); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	router := memstore.NewRouter(ms, nil)
	st := New(router.For(OwnerID))
	now := time.Date(2026, 6, 15, 14, 0, 0, 0, time.UTC).UnixMilli()
	exp := now + int64(24*time.Hour/time.Millisecond)
	lockedUntil := now + int64(15*time.Minute/time.Millisecond)

	// Seed 3 accounts: 1 TOTP, 1 Email MFA (locked), 1 No MFA.
	u1, u2, u3 := int64(101), int64(102), int64(103)
	authCol := ms.Collection(ColUserAuths)
	for _, d := range []document{
		{UUID: "acct-1", UID: &u1, Email: "alice@example.com", EmailLower: "alice@example.com", Factor: "totp", Created: now},
		{UUID: "acct-2", UID: &u2, Email: "bob@example.com", EmailLower: "bob@example.com", Factor: "email", LockedUntil: &lockedUntil, Created: now},
		{UUID: "acct-3", UID: &u3, Email: "carol@example.com", EmailLower: "carol@example.com", Factor: "none", Created: now},
	} {
		if err := authCol.Insert(ctx, d); err != nil {
			t.Fatalf("Insert user %s: %v", d.UUID, err)
		}
	}

	// Create 3 sessions across 2 users (also queues daily activity!).
	s1, err := st.CreateSessionWithMeta(ctx, "acct-1", u1, "tok-1", api.SessionMeta{UserAgent: "Chrome", GeoCountry: "JP"}, now, exp)
	if err != nil {
		t.Fatal(err)
	}
	s2, err := st.CreateSessionWithMeta(ctx, "acct-2", u2, "tok-2", api.SessionMeta{UserAgent: "Firefox", GeoCountry: "US"}, now-3600_000, exp)
	if err != nil {
		t.Fatal(err)
	}
	s3, err := st.CreateSessionWithMeta(ctx, "acct-2", u2, "tok-3", api.SessionMeta{UserAgent: "Safari", GeoCountry: "US"}, now-7200_000, exp)
	if err != nil {
		t.Fatal(err)
	}

	// Record login failures and lockout.
	st.RecordSecurityMetric(ctx, "loginSuccesses", now)
	st.RecordSecurityMetric(ctx, "loginFailures", now)
	st.RecordSecurityMetric(ctx, "loginFailures", now)
	st.RecordSecurityMetric(ctx, "lockoutsTriggered", now)

	// 1. Activity analytics (DAU/MAU).
	act, err := st.GetActivityAnalytics(ctx, 7, now)
	if err != nil {
		t.Fatalf("GetActivityAnalytics: %v", err)
	}
	if act.TodayDAU != 2 || act.MAU30d != 2 || act.TotalAccounts != 3 || act.ActiveSessionsCount != 3 || len(act.Series) != 7 {
		t.Fatalf("unexpected ActivityAnalytics = %+v", act)
	}

	// 2. Security posture + MFA coverage & batch MFA lookup.
	posture, err := st.GetSecurityPosture(ctx, 7, now)
	if err != nil {
		t.Fatalf("GetSecurityPosture: %v", err)
	}
	if posture.TotalAccounts != 3 || posture.MFAEnabledCount != 2 || posture.MFATOTPCount != 1 || posture.MFAEmailCount != 1 || posture.CurrentlyLockedCount != 1 || posture.MFACoveragePercent < 66.0 {
		t.Fatalf("unexpected SecurityPosture = %+v", posture)
	}
	todayMetric := posture.DailyMetrics[len(posture.DailyMetrics)-1]
	if todayMetric.LoginSuccesses != 1 || todayMetric.LoginFailures != 2 || todayMetric.LockoutsTriggered != 1 {
		t.Fatalf("unexpected today security metric = %+v", todayMetric)
	}
	sd := st.StatusDirectory().(statusDirectoryView)
	mfaMap, err := sd.BatchMFAByAccountIDs(ctx, []string{"acct-1", "acct-2", "acct-3"})
	if err != nil || mfaMap["acct-1"] != "totp" || mfaMap["acct-2"] != "email" || mfaMap["acct-3"] != "none" {
		t.Fatalf("BatchMFAByAccountIDs = %+v, err=%v", mfaMap, err)
	}
	mfaEnabledIDs, err := sd.MatchAccountIDs(ctx, "", "mfa_enabled", now)
	if err != nil || len(mfaEnabledIDs) != 2 {
		t.Fatalf("MatchAccountIDs(mfa_enabled) = %v, err=%v", mfaEnabledIDs, err)
	}

	// 3. Org-wide active sessions listing & filtering.
	list, err := st.ListOrgSessions(ctx, api.OrgSessionFilter{EmailQuery: "bob@", Page: 1, PageSize: 10}, now)
	if err != nil || list.Total != 2 || len(list.Items) != 2 {
		t.Fatalf("ListOrgSessions(bob@) = %+v, err=%v", list, err)
	}

	// 4. Protecting caller's current session on single & bulk revoke.
	if _, err := st.AdminRevokeSession(ctx, s1, s1, now); !errors.Is(err, api.ErrCannotRevokeCurrentSession) {
		t.Fatalf("expected ErrCannotRevokeCurrentSession, got %v", err)
	}
	if targetAcct, err := st.AdminRevokeSession(ctx, s2, s1, now); err != nil || targetAcct != "acct-2" {
		t.Fatalf("AdminRevokeSession(s2) = %q, err=%v", targetAcct, err)
	}
	// Bulk revoke targeting s1 (caller) + s3 -> only s3 is revoked!
	bulk, err := st.AdminBulkRevokeSessions(ctx, api.BulkRevokeSessionsInput{
		SessionIDs:       []string{s1, s3},
		ExcludeSessionID: s1,
		Now:              now,
	})
	if err != nil || bulk.RevokedCount != 1 {
		t.Fatalf("AdminBulkRevokeSessions = %+v, err=%v", bulk, err)
	}
	rem, _ := ms.Collection(ColUserSessions).Count(ctx, activeSession(datastore.All(), now))
	if rem != 1 {
		t.Fatalf("expected 1 remaining active session (caller s1), got %d", rem)
	}
}
