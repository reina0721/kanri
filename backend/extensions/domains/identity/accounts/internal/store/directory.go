package store

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
)

func uidCacheKey(uid int64) string {
	return "uid:" + strconv.FormatInt(uid, 10)
}

type cachedAccountSummary struct {
	found   bool
	summary api.AccountSummary
}

type summaryDoc struct {
	UUID    string   `json:"UUID"`
	UID     int64    `json:"uid"`
	Email   string   `json:"email"`
	Roles   []string `json:"roles"`
	Created int64    `json:"userCreateDateTime"`
}

func (d summaryDoc) toSummary() api.AccountSummary {
	return api.AccountSummary{
		AccountID: d.UUID,
		UID:       d.UID,
		Email:     d.Email,
		Roles:     d.Roles,
		CreatedAt: d.Created,
	}
}

func (s *Store) ByAccountID(ctx context.Context, accountID string) (api.Credentials, error) {
	if accountID == "" {
		return api.Credentials{}, absentAccount{datastore.ErrNotFound}
	}
	col, err := s.col(ColUserAuths)
	if err != nil {
		return api.Credentials{}, err
	}
	var account document
	found, err := col.FindOne(ctx, datastore.Eq("UUID", accountID), &account)
	if err != nil {
		return api.Credentials{}, normalizeMissing(err)
	}
	if !found {
		return api.Credentials{}, absentAccount{datastore.ErrNotFound}
	}
	return api.Credentials(account), nil
}

// ListAccountsPaginated returns a deterministic paginated slice of accounts for SCIM 2.0 listing.
func (s *Store) ListAccountsPaginated(ctx context.Context, offset, limit int) ([]api.Credentials, int64, error) {
	col, err := s.col(ColUserAuths)
	if err != nil {
		return nil, 0, err
	}
	filter := datastore.Nin("lifecycleState", access.LifecycleAnonymized)
	total, err := col.Count(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := datastore.FindAll[document](
		ctx,
		col,
		filter,
		datastore.WithSort(datastore.SortKey{Field: "uid"}),
		datastore.WithSkip(int64(offset)),
		datastore.WithLimit(int64(limit)),
	)
	if err != nil {
		return nil, 0, err
	}
	out := make([]api.Credentials, 0, len(rows))
	for _, r := range rows {
		out = append(out, api.Credentials(r))
	}
	return out, total, nil
}

type directoryView struct{ store *Store }

func (s *Store) Directory() api.Directory { return directoryView{store: s} }

func (d directoryView) ByAccountID(ctx context.Context, accountID string) (api.AccountSummary, bool, error) {
	if accountID == "" {
		return api.AccountSummary{}, false, nil
	}
	load := func(loadCtx context.Context) (cachedAccountSummary, time.Duration, error) {
		col, err := d.store.col(ColUserAuths)
		if err != nil {
			return cachedAccountSummary{}, -1, err
		}
		var row summaryDoc
		found, err := col.FindOne(loadCtx, datastore.Eq("UUID", accountID), &row,
			datastore.WithOnePrimaryRead(),
			datastore.WithOneProjection("UUID", "uid", "email", "roles", "userCreateDateTime"))
		if err != nil {
			return cachedAccountSummary{}, -1, err
		}
		if !found {
			// Do not negatively cache missing accounts so freshly created accounts are visible immediately.
			return cachedAccountSummary{found: false}, -1, nil
		}
		return cachedAccountSummary{found: true, summary: row.toSummary()}, 0, nil
	}
	if d.store.directoryCache == nil {
		entry, _, err := load(ctx)
		return entry.summary, entry.found, err
	}
	entry, err := hotcache.GetOrLoadWithTTL(ctx, d.store.directoryCache, "id:"+accountID, load)
	if err != nil || !entry.found {
		return api.AccountSummary{}, false, err
	}
	return entry.summary, true, nil
}

func (d directoryView) ByUID(ctx context.Context, uid int64) (api.AccountSummary, bool, error) {
	if uid <= 0 {
		return api.AccountSummary{}, false, nil
	}
	load := func(loadCtx context.Context) (cachedAccountSummary, time.Duration, error) {
		col, err := d.store.col(ColUserAuths)
		if err != nil {
			return cachedAccountSummary{}, -1, err
		}
		var row summaryDoc
		found, err := col.FindOne(loadCtx, datastore.Eq("uid", uid), &row,
			datastore.WithOnePrimaryRead(),
			datastore.WithOneProjection("UUID", "uid", "email", "roles", "userCreateDateTime"))
		if err != nil {
			return cachedAccountSummary{}, -1, err
		}
		if !found {
			// Do not negatively cache missing UIDs so freshly created/swapped UIDs resolve immediately.
			return cachedAccountSummary{found: false}, -1, nil
		}
		return cachedAccountSummary{found: true, summary: row.toSummary()}, 0, nil
	}
	if d.store.directoryCache == nil {
		entry, _, err := load(ctx)
		return entry.summary, entry.found, err
	}
	entry, err := hotcache.GetOrLoadWithTTL(ctx, d.store.directoryCache, uidCacheKey(uid), load)
	if err != nil || !entry.found {
		return api.AccountSummary{}, false, err
	}
	return entry.summary, true, nil
}

func (d directoryView) BatchByAccountIDs(ctx context.Context, accountIDs []string) (map[string]api.AccountSummary, error) {
	out := make(map[string]api.AccountSummary, len(accountIDs))
	if len(accountIDs) == 0 {
		return out, nil
	}
	col, err := d.store.col(ColUserAuths)
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[summaryDoc](ctx, col, datastore.In("UUID", accountIDs...),
		datastore.WithProjection("UUID", "uid", "email", "roles", "userCreateDateTime"))
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.UUID] = row.toSummary()
	}
	return out, nil
}

func (d directoryView) BatchByUIDs(ctx context.Context, uids []int64) (map[int64]api.AccountSummary, error) {
	out := make(map[int64]api.AccountSummary, len(uids))
	if len(uids) == 0 {
		return out, nil
	}
	col, err := d.store.col(ColUserAuths)
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[summaryDoc](ctx, col, datastore.In("uid", uids...),
		datastore.WithProjection("UUID", "uid", "email", "roles", "userCreateDateTime"))
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.UID] = row.toSummary()
	}
	return out, nil
}

// BatchActiveAccountIDsByRoles returns non-deleted, non-anonymized account IDs holding each requested role.
func (d directoryView) BatchActiveAccountIDsByRoles(ctx context.Context, roleNames []string) (map[string][]string, error) {
	out := make(map[string][]string, len(roleNames))
	want := make(map[string]struct{}, len(roleNames))
	clauses := make([]datastore.Filter, 0, len(roleNames))
	for _, raw := range roleNames {
		rn := strings.TrimSpace(raw)
		if rn == "" {
			continue
		}
		if _, dup := want[rn]; dup {
			continue
		}
		want[rn] = struct{}{}
		clauses = append(clauses, datastore.ArrayContains("roles", rn))
	}
	if len(clauses) == 0 {
		return out, nil
	}
	col, err := d.store.col(ColUserAuths)
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[summaryDoc](
		ctx,
		col,
		datastore.And(
			datastore.Or(clauses...),
			datastore.Nin("lifecycleState", access.LifecycleSoftDeleted, access.LifecycleAnonymized),
		),
		datastore.WithProjection("UUID", "roles"),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.UUID == "" {
			continue
		}
		for _, rn := range row.Roles {
			if _, ok := want[rn]; ok && !slices.Contains(out[rn], row.UUID) {
				out[rn] = append(out[rn], row.UUID)
			}
		}
	}
	return out, nil
}

// ListActiveByRole returns all non-deleted, non-anonymized accounts holding roleName in user_auths.roles.
func (d directoryView) ListActiveByRole(ctx context.Context, roleName string) ([]api.AccountSummary, error) {
	rn := strings.TrimSpace(roleName)
	if rn == "" {
		return []api.AccountSummary{}, nil
	}
	col, err := d.store.col(ColUserAuths)
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[summaryDoc](
		ctx,
		col,
		datastore.And(
			datastore.ArrayContains("roles", rn),
			datastore.Nin("lifecycleState", access.LifecycleSoftDeleted, access.LifecycleAnonymized),
		),
		datastore.WithProjection("UUID", "uid", "email", "roles", "userCreateDateTime"),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.AccountSummary, 0, len(rows))
	for _, row := range rows {
		if row.UUID != "" {
			out = append(out, row.toSummary())
		}
	}
	return out, nil
}

type statusDirectoryView struct{ store *Store }

func (s *Store) StatusDirectory() api.StatusDirectory { return statusDirectoryView{store: s} }

func toAdminStatus(doc document) api.AccountAdminStatus {
	var uid int64
	if doc.UID != nil {
		uid = *doc.UID
	}
	state := doc.RestrictionState
	if state == "" {
		state = "active"
	}
	lifecycle := doc.LifecycleState
	if lifecycle == "" {
		lifecycle = "active"
	}
	return api.AccountAdminStatus{
		AccountID:         doc.UUID,
		UID:               uid,
		Email:             doc.Email,
		RestrictionState:  state,
		MutedUntil:        doc.MutedUntil,
		BannedUntil:       doc.BannedUntil,
		RestrictionReason: doc.RestrictionReason,
		LockedUntil:       doc.LockedUntil,
		FailedLoginCount:  doc.FailedLoginCount,
		LifecycleState:    lifecycle,
	}
}

func (d statusDirectoryView) BatchStatusByAccountIDs(ctx context.Context, accountIDs []string) (map[string]api.AccountAdminStatus, error) {
	out := make(map[string]api.AccountAdminStatus, len(accountIDs))
	if len(accountIDs) == 0 {
		return out, nil
	}
	col, err := d.store.col(ColUserAuths)
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[document](ctx, col, datastore.In("UUID", accountIDs...),
		datastore.WithPrimaryRead(),
		datastore.WithProjection("UUID", "uid", "email", "restrictionState", "mutedUntil", "bannedUntil", "restrictionReason", "lockedUntil", "failedLoginCount", "lifecycleState"))
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.UUID] = toAdminStatus(row)
	}
	return out, nil
}

func (d statusDirectoryView) MatchAccountIDs(ctx context.Context, emailQuery, status string, nowMillis int64) ([]string, error) {
	col, err := d.store.col(ColUserAuths)
	if err != nil {
		return nil, err
	}
	var clauses []datastore.Filter
	if q := strings.ToLower(strings.TrimSpace(emailQuery)); q != "" {
		clauses = append(clauses, datastore.ContainsFold("emailLowerCase", q))
	}
	activeBan := datastore.And(
		datastore.Eq("restrictionState", "banned"),
		datastore.Or(
			datastore.Eq("bannedUntil", nil),
			datastore.Lte("bannedUntil", int64(0)),
			datastore.Gt("bannedUntil", nowMillis),
		),
	)
	activeMute := datastore.And(
		datastore.Eq("restrictionState", "muted"),
		datastore.Or(
			datastore.Eq("mutedUntil", nil),
			datastore.Lte("mutedUntil", int64(0)),
			datastore.Gt("mutedUntil", nowMillis),
		),
	)
	activeLock := datastore.Gt("lockedUntil", nowMillis)
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "banned":
		clauses = append(clauses, activeBan, datastore.Nin("lifecycleState", "anonymized", "soft_deleted"))
	case "muted":
		clauses = append(clauses, activeMute, datastore.Nin("lifecycleState", "anonymized", "soft_deleted"))
	case "locked":
		clauses = append(clauses, activeLock, datastore.Nin("lifecycleState", "anonymized", "soft_deleted"))
	case "active":
		clauses = append(clauses, datastore.Nin("lifecycleState", "anonymized", "memorialized", "deactivating", "soft_deleted"))
	case "non_deleted":
		clauses = append(clauses, datastore.Nin("lifecycleState", "anonymized", "soft_deleted"))
	case "soft_deleted":
		clauses = append(clauses, datastore.Eq("lifecycleState", "soft_deleted"))
	case "deactivating":
		clauses = append(clauses, datastore.Eq("lifecycleState", "deactivating"))
	case "memorialized":
		clauses = append(clauses, datastore.Eq("lifecycleState", "memorialized"))
	case "anonymized":
		clauses = append(clauses, datastore.Eq("lifecycleState", "anonymized"))
	case "mfa_enabled":
		clauses = append(clauses, datastore.In("authenticatorType", "totp", "email"), datastore.Nin("lifecycleState", "anonymized", "soft_deleted"))
	case "mfa_disabled":
		clauses = append(clauses, datastore.Nin("authenticatorType", "totp", "email"), datastore.Nin("lifecycleState", "anonymized", "soft_deleted"))
	}
	filter := datastore.And(clauses...)
	rows, err := datastore.FindAll[document](ctx, col, filter,
		datastore.WithProjection("UUID", "restrictionState", "mutedUntil", "bannedUntil", "lockedUntil", "lifecycleState"))
	if err != nil {
		return nil, err
	}
	wantActive := strings.ToLower(strings.TrimSpace(status)) == "active"
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		if wantActive {
			cred := api.Credentials(row)
			if cred.IsBanned(nowMillis) || cred.IsMuted(nowMillis) || cred.IsLocked(nowMillis) || cred.IsAnonymized() || cred.IsMemorialized() || cred.IsDeactivating() || cred.IsSoftDeleted() {
				continue
			}
		}
		out = append(out, row.UUID)
	}
	return out, nil
}

// BatchDeletionMetaByAccountIDs hydrates soft-delete timestamps, actor, reason, and scheduled purge
// time for admin user listings without changing the accounts.status-directory@1 core signature.
func (d statusDirectoryView) BatchDeletionMetaByAccountIDs(ctx context.Context, accountIDs []string) (map[string]api.AccountDeletionMeta, error) {
	out := make(map[string]api.AccountDeletionMeta, len(accountIDs))
	if len(accountIDs) == 0 {
		return out, nil
	}
	col, err := d.store.col(ColUserAuths)
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[document](ctx, col, datastore.In("UUID", accountIDs...),
		datastore.WithPrimaryRead(),
		datastore.WithProjection("UUID", "deletedAt", "deletedBy", "deleteReason", "scheduledPurgeAt"))
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.UUID] = api.AccountDeletionMeta{
			DeletedAt:        row.DeletedAt,
			DeletedBy:        row.DeletedBy,
			DeleteReason:     row.DeleteReason,
			ScheduledPurgeAt: row.ScheduledPurgeAt,
		}
	}
	return out, nil
}

// BatchMFAByAccountIDs returns the configured authenticatorType ("none" | "totp" | "email") per account.
func (d statusDirectoryView) BatchMFAByAccountIDs(ctx context.Context, accountIDs []string) (map[string]string, error) {
	out := make(map[string]string, len(accountIDs))
	if len(accountIDs) == 0 {
		return out, nil
	}
	col, err := d.store.col(ColUserAuths)
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[document](ctx, col, datastore.In("UUID", accountIDs...),
		datastore.WithPrimaryRead(),
		datastore.WithProjection("UUID", "authenticatorType"))
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		factor := strings.TrimSpace(row.Factor)
		if factor == "" {
			factor = "none"
		}
		out[row.UUID] = factor
	}
	return out, nil
}

// DashboardSecuritySummary exposes lightweight MFA coverage, active session, and lockout counts for admin dashboard.
func (d statusDirectoryView) DashboardSecuritySummary(ctx context.Context) (api.SecurityDashboardSummary, error) {
	return d.store.DashboardSecuritySummary(ctx)
}

// ExcludedDeletedAccountIDs returns UUIDs of soft-deleted and anonymized accounts so
// default admin directory listings can exclude them via Nin instead of materializing all active UUIDs.
func (d statusDirectoryView) ExcludedDeletedAccountIDs(ctx context.Context) ([]string, error) {
	col, err := d.store.col(ColUserAuths)
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[struct {
		UUID string `ds:"UUID"`
	}](ctx, col,
		datastore.In("lifecycleState", "soft_deleted", "anonymized"),
		datastore.WithProjection("UUID"),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.UUID != "" {
			out = append(out, row.UUID)
		}
	}
	return out, nil
}

// MatchAccountIDsByRole returns account UUIDs holding the specified role name (optionally including deleted accounts).
func (d statusDirectoryView) MatchAccountIDsByRole(ctx context.Context, roleName string, includeDeleted bool) ([]string, error) {
	rn := strings.TrimSpace(roleName)
	if rn == "" {
		return nil, nil
	}
	col, err := d.store.col(ColUserAuths)
	if err != nil {
		return nil, err
	}
	clauses := []datastore.Filter{datastore.ArrayContains("roles", rn)}
	if !includeDeleted {
		clauses = append(clauses, datastore.Nin("lifecycleState", "soft_deleted", "anonymized"))
	}
	rows, err := datastore.FindAll[struct {
		UUID string `ds:"UUID"`
	}](ctx, col, datastore.And(clauses...), datastore.WithProjection("UUID"), datastore.WithPrimaryRead())
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.UUID != "" {
			out = append(out, row.UUID)
		}
	}
	return out, nil
}

// BatchMustChangePasswordByAccountIDs returns whether each account has a pending forced password change.
func (d statusDirectoryView) BatchMustChangePasswordByAccountIDs(ctx context.Context, accountIDs []string) (map[string]bool, error) {
	out := make(map[string]bool, len(accountIDs))
	if len(accountIDs) == 0 {
		return out, nil
	}
	col, err := d.store.col(ColUserAuths)
	if err != nil {
		return nil, err
	}
	rows, err := datastore.FindAll[struct {
		UUID               string `ds:"UUID"`
		MustChangePassword bool   `ds:"mustChangePassword"`
	}](ctx, col, datastore.In("UUID", accountIDs...), datastore.WithProjection("UUID", "mustChangePassword"), datastore.WithPrimaryRead())
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.UUID != "" && row.MustChangePassword {
			out[row.UUID] = true
		}
	}
	return out, nil
}

// AccountLoginMeta holds optional login/session activity metadata hydrated into admin user listings.
type AccountLoginMeta = struct {
	LastLoginAt        *int64
	LastLoginIP        string
	ActiveSessionCount int
}

// BatchLoginMetaByAccountIDs returns last login timestamp/IP and active session counts for accountIDs
// derived from user_sessions without mutating user_auths during login.
func (d statusDirectoryView) BatchLoginMetaByAccountIDs(ctx context.Context, accountIDs []string) (map[string]AccountLoginMeta, error) {
	out := make(map[string]AccountLoginMeta, len(accountIDs))
	if len(accountIDs) == 0 {
		return out, nil
	}
	sessCol, err := d.store.col(ColUserSessions)
	if err != nil {
		return nil, err
	}
	now := time.Now().UnixMilli()
	sessRows, err := datastore.FindAll[struct {
		AccountID string `ds:"accountId"`
		MaskedIP  string `ds:"maskedIp"`
		CreatedAt int64  `ds:"createdAt"`
		ExpiresAt int64  `ds:"expiresAt"`
		RevokedAt *int64 `ds:"revokedAt"`
	}](ctx, sessCol, datastore.In("accountId", accountIDs...), datastore.WithProjection("accountId", "maskedIp", "createdAt", "expiresAt", "revokedAt"))
	if err != nil {
		return nil, err
	}
	for _, s := range sessRows {
		if s.AccountID == "" {
			continue
		}
		meta := out[s.AccountID]
		if s.CreatedAt > 0 && (meta.LastLoginAt == nil || s.CreatedAt > *meta.LastLoginAt) {
			ts := s.CreatedAt
			meta.LastLoginAt = &ts
			meta.LastLoginIP = s.MaskedIP
		}
		if s.RevokedAt == nil && s.ExpiresAt > now {
			meta.ActiveSessionCount++
		}
		out[s.AccountID] = meta
	}
	return out, nil
}
