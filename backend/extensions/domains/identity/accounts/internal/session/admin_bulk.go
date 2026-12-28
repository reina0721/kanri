package session

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/compliance"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
)

const (
	MaxAdminExportRows = 50000
	profileCardChunkSz = 500
)

var (
	auditAdminBulkRestriction = audit.Define("accounts.admin.bulk_restriction")
	auditAdminBulkUnlock      = audit.Define("accounts.admin.bulk_unlock")
	auditAdminExport          = audit.Define("accounts.admin.export")

	ErrInvalidBulkInput = errors.New("invalid bulk user operation input")
)

// BatchLimitError reports that a bulk operation exceeded the configured maximum batch size.
type BatchLimitError struct {
	Max int
}

func (e BatchLimitError) Error() string {
	return fmt.Sprintf("bulk operation exceeds maximum batch size of %d", e.Max)
}

func hasSuperAdminRole(roles []string) bool {
	for _, r := range roles {
		if strings.EqualFold(strings.TrimSpace(r), "super_admin") {
			return true
		}
	}
	return false
}

func dedupePositiveUIDs(uids []int64) ([]int64, bool) {
	if len(uids) == 0 {
		return nil, false
	}
	seen := make(map[int64]struct{}, len(uids))
	out := make([]int64, 0, len(uids))
	for _, uid := range uids {
		if uid <= 0 {
			return nil, false
		}
		if _, dup := seen[uid]; dup {
			continue
		}
		seen[uid] = struct{}{}
		out = append(out, uid)
	}
	return out, len(out) > 0
}

// BulkRestriction applies ban/unban/mute/unmute across a bounded list of UIDs,
// protecting the caller's own account and any super_admin account.
func (s *Accounts) BulkRestriction(ctx context.Context, actor access.Principal, in api.BulkRestrictionInput) (api.BulkUserOpResult, error) {
	action := strings.ToLower(strings.TrimSpace(in.Action))
	switch action {
	case "ban", "unban", "mute", "unmute":
	default:
		return api.BulkUserOpResult{}, ErrInvalidBulkInput
	}
	reason := strings.TrimSpace(in.Reason)
	if utf8.RuneCountInString(reason) > 300 {
		return api.BulkUserOpResult{}, ErrInvalidBulkInput
	}
	uids, ok := dedupePositiveUIDs(in.UIDs)
	if !ok {
		return api.BulkUserOpResult{}, ErrInvalidBulkInput
	}
	policy := credentials.LoadLoginSecurityPolicy(ctx, s.RuntimeCfg)
	if len(uids) > policy.AdminBatchOpMaxUsers {
		return api.BulkUserOpResult{}, BatchLimitError{Max: policy.AdminBatchOpMaxUsers}
	}

	lookupStore, hasLookup := s.Store.(api.UIDAccountLookup)
	now := clock.Now(s.Clock).UnixMilli()
	res := api.BulkUserOpResult{
		SucceededUIDs: []int64{},
		Failed:        []api.BulkUserFailure{},
	}

	for _, uid := range uids {
		if actor.UID > 0 && uid == actor.UID {
			res.Failed = append(res.Failed, api.BulkUserFailure{
				UID:     uid,
				Code:    "accounts.cannot_restrict_self",
				Message: "cannot restrict your own account",
			})
			continue
		}
		if hasLookup {
			acct, err := lookupStore.ByUID(ctx, uid)
			if err != nil {
				if api.IsMissing(err) {
					res.Failed = append(res.Failed, api.BulkUserFailure{
						UID:     uid,
						Code:    "accounts.account_not_found",
						Message: "account not found",
					})
				} else {
					res.Failed = append(res.Failed, api.BulkUserFailure{
						UID:     uid,
						Code:    "accounts.service_unavailable",
						Message: "account lookup failed",
					})
				}
				continue
			}
			if actor.AccountID != "" && acct.UUID == actor.AccountID {
				res.Failed = append(res.Failed, api.BulkUserFailure{
					UID:     uid,
					Code:    "accounts.cannot_restrict_self",
					Message: "cannot restrict your own account",
				})
				continue
			}
			if hasSuperAdminRole(acct.Roles) {
				res.Failed = append(res.Failed, api.BulkUserFailure{
					UID:     uid,
					Code:    "accounts.cannot_restrict_super_admin",
					Message: "cannot restrict a super_admin account",
				})
				continue
			}
		}

		var opErr error
		switch action {
		case "ban":
			_, opErr = s.Store.SetRestriction(ctx, uid, "banned", in.ExpiresAt, reason, actor.AccountID, now)
		case "mute":
			_, opErr = s.Store.SetRestriction(ctx, uid, "muted", in.ExpiresAt, reason, actor.AccountID, now)
		case "unban", "unmute":
			_, opErr = s.Store.ClearRestriction(ctx, uid, actor.AccountID, now)
		}
		if opErr != nil {
			code := "accounts.service_unavailable"
			msg := "failed to update account restriction"
			if api.IsMissing(opErr) {
				code = "accounts.account_not_found"
				msg = "account not found"
			}
			res.Failed = append(res.Failed, api.BulkUserFailure{
				UID:     uid,
				Code:    code,
				Message: msg,
			})
			continue
		}
		res.SucceededUIDs = append(res.SucceededUIDs, uid)
	}

	outcome := audit.Succeeded
	if len(res.SucceededUIDs) == 0 && len(res.Failed) > 0 {
		outcome = audit.Denied
	}
	// Best-effort durable audit emission on bulk restriction operation.
	_ = audit.Emit(ctx, s.Audit, audit.Event{
		Action:  auditAdminBulkRestriction,
		Actor:   audit.UUID(actor.AccountID),
		Object:  audit.Ref("accounts", "bulk_restriction:"+action),
		Outcome: outcome,
	})
	return res, nil
}

// BulkUnlock clears temporary failed-login lockouts across a bounded list of UIDs.
func (s *Accounts) BulkUnlock(ctx context.Context, actor access.Principal, rawUIDs []int64) (api.BulkUserOpResult, error) {
	uids, ok := dedupePositiveUIDs(rawUIDs)
	if !ok {
		return api.BulkUserOpResult{}, ErrInvalidBulkInput
	}
	policy := credentials.LoadLoginSecurityPolicy(ctx, s.RuntimeCfg)
	if len(uids) > policy.AdminBatchOpMaxUsers {
		return api.BulkUserOpResult{}, BatchLimitError{Max: policy.AdminBatchOpMaxUsers}
	}
	lockStore, hasLock := s.Store.(api.AccountLockStore)
	if !hasLock {
		return api.BulkUserOpResult{}, errors.New("account lock store unavailable")
	}

	now := clock.Now(s.Clock).UnixMilli()
	res := api.BulkUserOpResult{
		SucceededUIDs: []int64{},
		Failed:        []api.BulkUserFailure{},
	}
	for _, uid := range uids {
		if _, err := lockStore.UnlockAccountByUID(ctx, uid, now); err != nil {
			code := "accounts.service_unavailable"
			msg := "failed to unlock account"
			if api.IsMissing(err) {
				code = "accounts.account_not_found"
				msg = "account not found"
			}
			res.Failed = append(res.Failed, api.BulkUserFailure{
				UID:     uid,
				Code:    code,
				Message: msg,
			})
			continue
		}
		res.SucceededUIDs = append(res.SucceededUIDs, uid)
	}

	outcome := audit.Succeeded
	if len(res.SucceededUIDs) == 0 && len(res.Failed) > 0 {
		outcome = audit.Denied
	}
	// Best-effort durable audit emission on bulk unlock operation.
	_ = audit.Emit(ctx, s.Audit, audit.Event{
		Action:  auditAdminBulkUnlock,
		Actor:   audit.UUID(actor.AccountID),
		Object:  audit.Ref("accounts", "bulk_unlock"),
		Outcome: outcome,
	})
	return res, nil
}

type filteredAdminUserExportStore interface {
	ExportAccountsFiltered(ctx context.Context, filter api.AdminUserExportFilter, now int64) ([]api.AdminUserExportRow, error)
}

// ExportUsers gathers bounded filtered accounts enriched with profile usernames and emits an export audit event.
func (s *Accounts) ExportUsers(ctx context.Context, actor access.Principal, filter api.AdminUserExportFilter) ([]api.AdminUserExportRow, error) {
	expStore, ok := s.Store.(api.AdminUserExportStore)
	if !ok {
		return nil, errors.New("admin user export store unavailable")
	}
	now := clock.Now(s.Clock).UnixMilli()
	if filter.Limit <= 0 || filter.Limit > MaxAdminExportRows {
		filter.Limit = MaxAdminExportRows
	}

	teamID := strings.TrimSpace(filter.TeamID)
	var teamAllowedSet map[string]struct{}
	useFallbackTeamResolve := false
	if teamID != "" && s.Teams != nil {
		if lister, ok := s.Teams.(teamMembersLister); ok {
			memberIDs, tErr := lister.ListTeamMemberAccountIDs(ctx, teamID, filter.IncludeSubteams)
			if tErr != nil {
				_ = audit.Emit(ctx, s.Audit, audit.Event{
					Action:  auditAdminExport,
					Actor:   audit.UUID(actor.AccountID),
					Object:  audit.Ref("accounts", "export"),
					Outcome: audit.Failed,
				})
				return nil, tErr
			}
			if len(memberIDs) == 0 {
				_ = audit.Emit(ctx, s.Audit, audit.Event{
					Action:  auditAdminExport,
					Actor:   audit.UUID(actor.AccountID),
					Object:  audit.Ref("accounts", "export"),
					Outcome: audit.Succeeded,
				})
				return []api.AdminUserExportRow{}, nil
			}
			filter.AccountIDs = memberIDs
			teamAllowedSet = make(map[string]struct{}, len(memberIDs))
			for _, id := range memberIDs {
				if id != "" {
					teamAllowedSet[id] = struct{}{}
				}
			}
		} else {
			useFallbackTeamResolve = true
		}
	}

	var (
		rows []api.AdminUserExportRow
		err  error
	)
	if filteredStore, ok := s.Store.(filteredAdminUserExportStore); ok {
		rows, err = filteredStore.ExportAccountsFiltered(ctx, filter, now)
	} else {
		rows, err = expStore.ExportAccounts(ctx, filter.Status, filter.Limit, now)
	}
	if err != nil {
		// Best-effort audit emission for failed export attempt.
		_ = audit.Emit(ctx, s.Audit, audit.Event{
			Action:  auditAdminExport,
			Actor:   audit.UUID(actor.AccountID),
			Object:  audit.Ref("accounts", "export"),
			Outcome: audit.Failed,
		})
		return nil, err
	}

	if s.ProfileCards != nil && len(rows) > 0 {
		ids := make([]string, 0, len(rows))
		for _, r := range rows {
			if r.AccountID != "" {
				ids = append(ids, r.AccountID)
			}
		}
		cardMap := make(map[string]ProfileCard, len(ids))
		// rtt-guard:bounded batched profile lookup (500 accounts per batch) for operator-triggered CSV export
		for start := 0; start < len(ids); start += profileCardChunkSz {
			end := min(start+profileCardChunkSz, len(ids))
			cards, cardErr := s.ProfileCards.BatchByAccountIDs(ctx, ids[start:end])
			if cardErr != nil {
				continue
			}
			for aid, card := range cards {
				cardMap[aid] = card
			}
		}
		for i := range rows {
			if card, ok := cardMap[rows[i].AccountID]; ok {
				rows[i].Username = card.Username
				rows[i].Nickname = card.Nickname
				rows[i].Department = card.Department
				rows[i].JobTitle = card.JobTitle
			}
		}
	}

	q := strings.ToLower(strings.TrimSpace(filter.Query))
	roleFilter := strings.TrimSpace(filter.Role)
	deptFilter := strings.ToLower(strings.TrimSpace(filter.Department))
	if q != "" || roleFilter != "" || deptFilter != "" || filter.CreatedAfter != nil || teamAllowedSet != nil || useFallbackTeamResolve {
		filtered := make([]api.AdminUserExportRow, 0, len(rows))
		for _, row := range rows {
			if filter.CreatedAfter != nil && row.CreatedAt < *filter.CreatedAfter {
				continue
			}
			if teamAllowedSet != nil {
				if _, ok := teamAllowedSet[row.AccountID]; !ok {
					continue
				}
			} else if useFallbackTeamResolve {
				direct, effective, tErr := s.Teams.ResolveAccountTeams(ctx, row.AccountID)
				if tErr != nil {
					_ = audit.Emit(ctx, s.Audit, audit.Event{
						Action:  auditAdminExport,
						Actor:   audit.UUID(actor.AccountID),
						Object:  audit.Ref("accounts", "export"),
						Outcome: audit.Failed,
					})
					return nil, tErr
				}
				candidates := direct
				if filter.IncludeSubteams {
					candidates = effective
				}
				matchedTeam := false
				for _, tid := range candidates {
					if tid == teamID {
						matchedTeam = true
						break
					}
				}
				if !matchedTeam {
					continue
				}
			}
			if roleFilter != "" {
				hasRole := false
				for _, rn := range row.Roles {
					if rn == roleFilter {
						hasRole = true
						break
					}
				}
				if !hasRole {
					continue
				}
			}
			if deptFilter != "" && !strings.Contains(strings.ToLower(row.Department), deptFilter) {
				continue
			}
			if q != "" && !(strings.Contains(strings.ToLower(row.Email), q) ||
				strings.Contains(strings.ToLower(row.Username), q) ||
				strings.Contains(strings.ToLower(row.Nickname), q) ||
				strings.Contains(strings.ToLower(row.Department), q) ||
				strings.Contains(strings.ToLower(row.JobTitle), q) ||
				strings.Contains(strings.ToLower(row.AccountID), q) ||
				strings.Contains(strconv.FormatInt(row.UID, 10), q)) {
				continue
			}
			filtered = append(filtered, row)
		}
		rows = filtered
	}
	if len(rows) > MaxAdminExportRows {
		rows = rows[:MaxAdminExportRows]
	}

	// Best-effort durable audit emission on administrative user CSV export.
	_ = audit.Emit(ctx, s.Audit, audit.Event{
		Action:  auditAdminExport,
		Actor:   audit.UUID(actor.AccountID),
		Object:  audit.Ref("accounts", "export"),
		Outcome: audit.Succeeded,
	})
	return rows, nil
}

// CollectComplianceSecurityPosture contributes the "security_posture" section to compliance.report-contributors@1.
func (s *Accounts) CollectComplianceSecurityPosture(ctx context.Context, _ compliance.Filter) (compliance.SectionSnapshot, error) {
	now := clock.Now(s.Clock).UnixMilli()
	ag, ok := s.Store.(api.AnalyticsGovernanceStore)
	if !ok {
		return compliance.SectionSnapshot{}, errAnalyticsStoreMissing
	}
	posture, err := ag.GetSecurityPosture(ctx, 30, now)
	if err != nil {
		return compliance.SectionSnapshot{}, err
	}

	var restrictedTotal int64
	var rows []compliance.ReviewRow
	if restStore, ok := s.Store.(api.Restrictions); ok {
		restricted, total, rErr := restStore.ListRestricted(ctx, "", 1, 100, now)
		if rErr != nil {
			return compliance.SectionSnapshot{}, rErr
		}
		restrictedTotal = total
		for _, r := range restricted {
			var expiresAt int64
			if r.RestrictionState == "banned" && r.BannedUntil != nil {
				expiresAt = *r.BannedUntil
			} else if r.RestrictionState == "muted" && r.MutedUntil != nil {
				expiresAt = *r.MutedUntil
			}
			var updatedAt int64
			if r.RestrictedAt != nil {
				updatedAt = *r.RestrictedAt
			}
			rows = append(rows, compliance.ReviewRow{
				Section:      "security_posture",
				Category:     "restricted_account",
				ResourceType: "account",
				ResourceID:   r.AccountID,
				ResourceName: r.Email,
				Subject:      strconv.FormatInt(r.UID, 10),
				Status:       r.RestrictionState,
				Detail:       r.RestrictionReason,
				ExpiresAt:    expiresAt,
				UpdatedAt:    updatedAt,
			})
		}
	}

	if expStore, ok := s.Store.(api.AdminUserExportStore); ok {
		locked, lErr := expStore.ListLockedAccounts(ctx, now, 100)
		if lErr != nil {
			return compliance.SectionSnapshot{}, lErr
		}
		for _, acct := range locked {
			var uid int64
			if acct.UID != nil {
				uid = *acct.UID
			}
			var expiresAt int64
			if acct.LockedUntil != nil {
				expiresAt = *acct.LockedUntil
			}
			rows = append(rows, compliance.ReviewRow{
				Section:      "security_posture",
				Category:     "locked_account",
				ResourceType: "account",
				ResourceID:   acct.UUID,
				ResourceName: acct.Email,
				Subject:      strconv.FormatInt(uid, 10),
				Status:       "locked",
				Detail:       fmt.Sprintf("failedLoginCount=%d", acct.FailedLoginCount),
				ExpiresAt:    expiresAt,
				UpdatedAt:    acct.Edited,
			})
		}
	}

	return compliance.SectionSnapshot{
		Section: "security_posture",
		Summary: map[string]any{
			"totalAccounts":           posture.TotalAccounts,
			"mfaEnabledCount":         posture.MFAEnabledCount,
			"mfaTotpCount":            posture.MFATOTPCount,
			"mfaEmailCount":           posture.MFAEmailCount,
			"mfaCoveragePercent":      posture.MFACoveragePercent,
			"currentlyLockedCount":    posture.CurrentlyLockedCount,
			"restrictedAccountsCount": restrictedTotal,
			"activeSessionsCount":     posture.ActiveSessionsCount,
		},
		Rows: rows,
	}, nil
}
