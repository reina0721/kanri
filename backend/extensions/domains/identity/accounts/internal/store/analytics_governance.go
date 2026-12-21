package store

import (
	"context"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
)

type dailyActivityDoc struct {
	BucketKey    string `ds:"bucketKey"` // YYYY-MM-DD|accountId
	Date         string `ds:"date"`      // YYYY-MM-DD UTC
	AccountID    string `ds:"accountId"`
	LastActiveAt int64  `ds:"lastActiveAt"`
}

type securityDailyMetricDoc struct {
	Date              string `ds:"date"` // YYYY-MM-DD UTC
	LoginSuccesses    int64  `ds:"loginSuccesses"`
	LoginFailures     int64  `ds:"loginFailures"`
	LockoutsTriggered int64  `ds:"lockoutsTriggered"`
	UpdatedAt         int64  `ds:"updatedAt"`
}

func (s *Store) queueDailyActive(accountID string, now int64) {
	if s == nil || accountID == "" {
		return
	}
	date := time.UnixMilli(now).UTC().Format("2006-01-02")
	key := date + "|" + accountID
	s.lastSeenMu.Lock()
	if s.pendingDailyActive == nil {
		s.pendingDailyActive = map[string]int64{}
	}
	if len(s.pendingDailyActive) < 8192 || s.pendingDailyActive[key] != 0 {
		if now > s.pendingDailyActive[key] {
			s.pendingDailyActive[key] = now
		}
	}
	s.lastSeenMu.Unlock()
}

func (s *Store) flushPendingDailyActive(ctx context.Context) {
	s.lastSeenMu.Lock()
	if len(s.pendingDailyActive) == 0 {
		s.lastSeenMu.Unlock()
		return
	}
	batch := s.pendingDailyActive
	s.pendingDailyActive = map[string]int64{}
	s.lastSeenMu.Unlock()

	col, err := s.col(ColUserDailyActivity)
	if err != nil {
		return
	}
	// rtt-guard:bounded 30s background coalesced DAU marker flush bounded by 8192 map cap
	for key, ts := range batch {
		date, accountID, ok := strings.Cut(key, "|")
		if !ok || date == "" || accountID == "" {
			continue
		}
		// Best-effort coalesced daily active user marker.
		_, _ = col.UpdateOne(ctx,
			datastore.Eq("bucketKey", key),
			datastore.NewUpdate().
				SetOnInsert("bucketKey", key).
				SetOnInsert("date", date).
				SetOnInsert("accountId", accountID).
				Set("lastActiveAt", ts),
			datastore.WithUpsert(true),
		)
	}
}

// RecordSecurityMetric increments one daily counter ("loginSuccesses", "loginFailures", or "lockoutsTriggered").
func (s *Store) RecordSecurityMetric(ctx context.Context, field string, now int64) {
	if s == nil {
		return
	}
	switch field {
	case "loginSuccesses", "loginFailures", "lockoutsTriggered":
	default:
		return
	}
	col, err := s.col(ColSecurityDailyMetrics)
	if err != nil {
		return
	}
	if now <= 0 {
		now = s.nowMillis()
	}
	date := time.UnixMilli(now).UTC().Format("2006-01-02")
	// Best-effort daily security counter increment.
	_, _ = col.UpdateOne(ctx,
		datastore.Eq("date", date),
		datastore.NewUpdate().
			SetOnInsert("date", date).
			Inc(field, int64(1)).
			Set("updatedAt", now),
		datastore.WithUpsert(true),
	)
}

func (s *Store) GetActivityAnalytics(ctx context.Context, days int, now int64) (api.ActivityAnalytics, error) {
	if days < 1 || days > 365 {
		days = 30
	}
	if now <= 0 {
		now = s.nowMillis()
	}
	// Flush buffered in-memory activity first so today's reading is fresh.
	s.flushPendingDailyActive(ctx)

	actCol, err := s.col(ColUserDailyActivity)
	if err != nil {
		return api.ActivityAnalytics{}, err
	}
	authCol, err := s.col(ColUserAuths)
	if err != nil {
		return api.ActivityAnalytics{}, err
	}
	sessCol, err := s.col(ColUserSessions)
	if err != nil {
		return api.ActivityAnalytics{}, err
	}

	nowUTC := time.UnixMilli(now).UTC()
	startScan := nowUTC.AddDate(0, 0, -(days + 30)).Format("2006-01-02")
	rows, err := datastore.FindAll[dailyActivityDoc](ctx, actCol, datastore.Gte("date", startScan))
	if err != nil {
		return api.ActivityAnalytics{}, err
	}
	byDate := make(map[string]map[string]struct{})
	for _, r := range rows {
		m := byDate[r.Date]
		if m == nil {
			m = make(map[string]struct{})
			byDate[r.Date] = m
		}
		m[r.AccountID] = struct{}{}
	}

	series := make([]api.DailyActivityPoint, 0, days)
	for i := days - 1; i >= 0; i-- {
		day := nowUTC.AddDate(0, 0, -i)
		dayStr := day.Format("2006-01-02")
		dau := int64(len(byDate[dayStr]))

		mauSet := make(map[string]struct{})
		for j := 0; j < 30; j++ {
			d := day.AddDate(0, 0, -j).Format("2006-01-02")
			for aid := range byDate[d] {
				mauSet[aid] = struct{}{}
			}
		}
		series = append(series, api.DailyActivityPoint{
			Date:          dayStr,
			DAU:           dau,
			MAURolling30d: int64(len(mauSet)),
		})
	}

	wauSet := make(map[string]struct{})
	for j := 0; j < 7; j++ {
		d := nowUTC.AddDate(0, 0, -j).Format("2006-01-02")
		for aid := range byDate[d] {
			wauSet[aid] = struct{}{}
		}
	}
	var todayDAU, mau30 int64
	if len(series) > 0 {
		last := series[len(series)-1]
		todayDAU = last.DAU
		mau30 = last.MAURolling30d
	}
	totalAccounts, _ := authCol.Count(ctx, datastore.Nin("lifecycleState", "anonymized", "soft_deleted"))
	activeSessions, _ := sessCol.Count(ctx, activeSession(datastore.All(), now))

	return api.ActivityAnalytics{
		Days:                days,
		TodayDAU:            todayDAU,
		WAU7d:               int64(len(wauSet)),
		MAU30d:              mau30,
		TotalAccounts:       totalAccounts,
		ActiveSessionsCount: activeSessions,
		Series:              series,
	}, nil
}

func (s *Store) GetSecurityPosture(ctx context.Context, days int, now int64) (api.SecurityPosture, error) {
	if days < 1 || days > 365 {
		days = 30
	}
	if now <= 0 {
		now = s.nowMillis()
	}
	authCol, err := s.col(ColUserAuths)
	if err != nil {
		return api.SecurityPosture{}, err
	}
	sessCol, err := s.col(ColUserSessions)
	if err != nil {
		return api.SecurityPosture{}, err
	}
	secCol, err := s.col(ColSecurityDailyMetrics)
	if err != nil {
		return api.SecurityPosture{}, err
	}

	activeAcctFilter := datastore.Nin("lifecycleState", "anonymized", "soft_deleted")
	totalAccounts, err := authCol.Count(ctx, activeAcctFilter)
	if err != nil {
		return api.SecurityPosture{}, err
	}
	totpCount, _ := authCol.Count(ctx, datastore.And(activeAcctFilter, datastore.Eq("authenticatorType", "totp")))
	emailCount, _ := authCol.Count(ctx, datastore.And(activeAcctFilter, datastore.Eq("authenticatorType", "email")))
	mfaEnabled := totpCount + emailCount
	var pct float64
	if totalAccounts > 0 {
		pct = math.Round(float64(mfaEnabled)*1000.0/float64(totalAccounts)) / 10.0
	}
	lockedCount, _ := authCol.Count(ctx, datastore.Gt("lockedUntil", now))
	activeSessions, _ := sessCol.Count(ctx, activeSession(datastore.All(), now))

	nowUTC := time.UnixMilli(now).UTC()
	cutoff := nowUTC.AddDate(0, 0, -(days - 1)).Format("2006-01-02")
	rows, err := datastore.FindAll[securityDailyMetricDoc](ctx, secCol, datastore.Gte("date", cutoff), datastore.WithSort(datastore.Asc("date")))
	if err != nil {
		return api.SecurityPosture{}, err
	}
	byDate := make(map[string]securityDailyMetricDoc, len(rows))
	for _, r := range rows {
		byDate[r.Date] = r
	}
	metrics := make([]api.SecurityDailyMetric, 0, days)
	for i := days - 1; i >= 0; i-- {
		d := nowUTC.AddDate(0, 0, -i).Format("2006-01-02")
		row := byDate[d]
		metrics = append(metrics, api.SecurityDailyMetric{
			Date:              d,
			LoginSuccesses:    row.LoginSuccesses,
			LoginFailures:     row.LoginFailures,
			LockoutsTriggered: row.LockoutsTriggered,
		})
	}
	return api.SecurityPosture{
		Days:                 days,
		TotalAccounts:        totalAccounts,
		MFAEnabledCount:      mfaEnabled,
		MFATOTPCount:         totpCount,
		MFAEmailCount:        emailCount,
		MFACoveragePercent:   pct,
		CurrentlyLockedCount: lockedCount,
		ActiveSessionsCount:  activeSessions,
		DailyMetrics:         metrics,
	}, nil
}

func (s *Store) DashboardSecuritySummary(ctx context.Context) (api.SecurityDashboardSummary, error) {
	now := s.nowMillis()
	authCol, err := s.col(ColUserAuths)
	if err != nil {
		return api.SecurityDashboardSummary{}, err
	}
	sessCol, err := s.col(ColUserSessions)
	if err != nil {
		return api.SecurityDashboardSummary{}, err
	}
	activeAcctFilter := datastore.Nin("lifecycleState", "anonymized", "soft_deleted")
	total, _ := authCol.Count(ctx, activeAcctFilter)
	mfa, _ := authCol.Count(ctx, datastore.And(activeAcctFilter, datastore.In("authenticatorType", "totp", "email")))
	locked, _ := authCol.Count(ctx, datastore.Gt("lockedUntil", now))
	activeSessions, _ := sessCol.Count(ctx, activeSession(datastore.All(), now))
	var pct float64
	if total > 0 {
		pct = math.Round(float64(mfa)*1000.0/float64(total)) / 10.0
	}
	return api.SecurityDashboardSummary{
		MFACoveragePercent:   pct,
		ActiveSessionsCount:  activeSessions,
		CurrentlyLockedCount: locked,
	}, nil
}

func (s *Store) ListOrgSessions(ctx context.Context, filter api.OrgSessionFilter, now int64) (api.OrgSessionList, error) {
	if now <= 0 {
		now = s.nowMillis()
	}
	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize < 1 || pageSize > 200 {
		pageSize = 30
	}
	sessCol, err := s.col(ColUserSessions)
	if err != nil {
		return api.OrgSessionList{}, err
	}
	authCol, err := s.col(ColUserAuths)
	if err != nil {
		return api.OrgSessionList{}, err
	}

	clauses := []datastore.Filter{
		datastore.Eq("revokedAt", nil),
		datastore.Gt("expiresAt", now),
	}
	if aid := strings.TrimSpace(filter.AccountID); aid != "" {
		clauses = append(clauses, datastore.Eq("accountId", aid))
	}
	if filter.UID > 0 {
		clauses = append(clauses, datastore.Eq("uid", filter.UID))
	}
	if country := strings.TrimSpace(filter.GeoCountry); country != "" {
		clauses = append(clauses, datastore.Eq("geoCountry", country))
	}
	if filter.Trusted != nil {
		clauses = append(clauses, datastore.Eq("trusted", *filter.Trusted))
	}
	if eq := strings.ToLower(strings.TrimSpace(filter.EmailQuery)); eq != "" {
		accts, aErr := datastore.FindAll[document](ctx, authCol,
			datastore.ContainsFold("emailLowerCase", eq),
			datastore.WithProjection("UUID"),
			datastore.WithLimit(500),
		)
		if aErr != nil {
			return api.OrgSessionList{}, aErr
		}
		if len(accts) == 0 {
			return api.OrgSessionList{Items: []api.OrgSessionInfo{}, Total: 0}, nil
		}
		matchedIDs := make([]string, 0, len(accts))
		for _, a := range accts {
			matchedIDs = append(matchedIDs, a.UUID)
		}
		clauses = append(clauses, datastore.In("accountId", matchedIDs...))
	}

	q := datastore.And(clauses...)
	total, err := sessCol.Count(ctx, q)
	if err != nil {
		return api.OrgSessionList{}, err
	}
	skip := int64((page - 1) * pageSize)
	rows, err := datastore.FindAll[sessionDoc](ctx, sessCol, q,
		datastore.WithSort(datastore.Desc("lastSeenAt"), datastore.Desc("createdAt")),
		datastore.WithSkip(skip),
		datastore.WithLimit(int64(pageSize)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.OrgSessionList{}, err
	}
	acctIDs := make([]string, 0, len(rows))
	for _, r := range rows {
		if r.AccountID != "" && !slices.Contains(acctIDs, r.AccountID) {
			acctIDs = append(acctIDs, r.AccountID)
		}
	}
	emails := make(map[string]string, len(acctIDs))
	if len(acctIDs) > 0 {
		if accts, aErr := datastore.FindAll[document](ctx, authCol, datastore.In("UUID", acctIDs...), datastore.WithProjection("UUID", "email")); aErr == nil {
			for _, a := range accts {
				emails[a.UUID] = a.Email
			}
		}
	}
	out := make([]api.OrgSessionInfo, 0, len(rows))
	for _, r := range rows {
		out = append(out, api.OrgSessionInfo{
			SessionID:  r.SessionID,
			AccountID:  r.AccountID,
			UID:        r.UID,
			Email:      emails[r.AccountID],
			UserAgent:  r.UserAgent,
			MaskedIP:   r.MaskedIP,
			GeoCountry: r.GeoCountry,
			GeoRegion:  r.GeoRegion,
			GeoCity:    r.GeoCity,
			Trusted:    r.Trusted,
			TrustedAt:  r.TrustedAt,
			CreatedAt:  r.CreatedAt,
			LastSeenAt: r.LastSeenAt,
			ExpiresAt:  r.ExpiresAt,
		})
	}
	return api.OrgSessionList{Items: out, Total: total}, nil
}

// AdminRevokeSession revokes one active session across the organization, protecting actorSessionID.
func (s *Store) AdminRevokeSession(ctx context.Context, sessionID, actorSessionID string, now int64) (string, error) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return "", api.ErrSessionNotFound
	}
	if actorSessionID != "" && sid == actorSessionID {
		return "", api.ErrCannotRevokeCurrentSession
	}
	col, err := s.col(ColUserSessions)
	if err != nil {
		return "", err
	}
	if now <= 0 {
		now = s.nowMillis()
	}
	var prev sessionDoc
	found, err := col.FindOneAndUpdate(ctx,
		datastore.And(datastore.Eq("sessionId", sid), datastore.Eq("revokedAt", nil)),
		datastore.NewUpdate().Set("revokedAt", now),
		&prev,
	)
	if err != nil {
		return "", err
	}
	if !found {
		return "", api.ErrSessionNotFound
	}
	if prev.TokenHash != "" {
		s.evictAndBroadcastSessionsWithDisconnect(prev.AccountID, []string{prev.TokenHash}, false, true)
	}
	return prev.AccountID, nil
}

// AdminBulkRevokeSessions revokes matching org-wide sessions while strictly protecting ExcludeSessionID.
func (s *Store) AdminBulkRevokeSessions(ctx context.Context, in api.BulkRevokeSessionsInput) (api.BulkRevokeSessionsResult, error) {
	col, err := s.col(ColUserSessions)
	if err != nil {
		return api.BulkRevokeSessionsResult{}, err
	}
	now := in.Now
	if now <= 0 {
		now = s.nowMillis()
	}
	clauses := []datastore.Filter{
		datastore.Eq("revokedAt", nil),
		datastore.Gt("expiresAt", now),
	}
	if in.ExcludeSessionID != "" {
		clauses = append(clauses, datastore.Ne("sessionId", in.ExcludeSessionID))
	}
	hasScope := false
	if len(in.SessionIDs) > 0 {
		clauses = append(clauses, datastore.In("sessionId", in.SessionIDs...))
		hasScope = true
	}
	if len(in.AccountIDs) > 0 {
		clauses = append(clauses, datastore.In("accountId", in.AccountIDs...))
		hasScope = true
	}
	if in.InactiveBeforeMs > 0 {
		clauses = append(clauses, datastore.Lt("lastSeenAt", in.InactiveBeforeMs))
		hasScope = true
	}
	if !hasScope {
		return api.BulkRevokeSessionsResult{}, nil
	}
	filter := datastore.And(clauses...)
	hashes, purgeAll := s.collectTokenHashes(ctx, filter)
	affectedDocs, _ := datastore.FindAll[sessionDoc](ctx, col, filter, datastore.WithLimit(1000))
	affectedAccounts := make(map[string]struct{}, len(affectedDocs))
	for _, doc := range affectedDocs {
		if doc.AccountID != "" {
			affectedAccounts[doc.AccountID] = struct{}{}
		}
	}
	for _, acctID := range in.AccountIDs {
		if acctID != "" {
			affectedAccounts[acctID] = struct{}{}
		}
	}
	revoked, err := col.UpdateMany(ctx, filter, datastore.NewUpdate().Set("revokedAt", now))
	if err != nil {
		return api.BulkRevokeSessionsResult{}, err
	}
	if revoked > 0 {
		s.evictAndBroadcastSessions("", hashes, purgeAll || len(hashes) == 0)
		for acctID := range affectedAccounts {
			s.evictAndBroadcastSessionsWithDisconnect(acctID, nil, false, true)
		}
	}
	return api.BulkRevokeSessionsResult{RevokedCount: revoked}, nil
}
