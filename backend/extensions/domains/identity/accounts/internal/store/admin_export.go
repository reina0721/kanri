package store

import (
	"context"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
)

const (
	MaxAdminExportRows   = 50000
	exportSessionBatchSz = 500
)

func effectiveAccountStatus(cred api.Credentials, now int64) string {
	switch {
	case cred.IsAnonymized():
		return "anonymized"
	case cred.IsSoftDeleted():
		return "soft_deleted"
	case cred.IsMemorialized():
		return "memorialized"
	case cred.IsDeactivating():
		return "deactivating"
	case cred.IsBanned(now):
		return "banned"
	case cred.IsMuted(now):
		return "muted"
	case cred.IsLocked(now):
		return "locked"
	default:
		return "active"
	}
}

// ExportAccounts returns bounded account rows matching status, enriched with latest session login timestamps.
func (s *Store) ExportAccounts(ctx context.Context, status string, limit int, now int64) ([]api.AdminUserExportRow, error) {
	return s.ExportAccountsFiltered(ctx, api.AdminUserExportFilter{
		Status: status,
		Limit:  limit,
	}, now)
}

// ExportAccountsFiltered returns bounded account rows matching status, createdAfter, and accountIDs,
// enriched with latest session login timestamps.
func (s *Store) ExportAccountsFiltered(ctx context.Context, exportFilter api.AdminUserExportFilter, now int64) ([]api.AdminUserExportRow, error) {
	limit := exportFilter.Limit
	if limit <= 0 || limit > MaxAdminExportRows {
		limit = MaxAdminExportRows
	}
	if now <= 0 {
		now = s.nowMillis()
	}
	authCol, err := s.col(ColUserAuths)
	if err != nil {
		return nil, err
	}
	sessCol, err := s.col(ColUserSessions)
	if err != nil {
		return nil, err
	}

	normalizedStatus := strings.ToLower(strings.TrimSpace(exportFilter.Status))
	var clauses []datastore.Filter
	if exportFilter.CreatedAfter != nil {
		clauses = append(clauses, datastore.Gte("userCreateDateTime", *exportFilter.CreatedAfter))
	}
	if len(exportFilter.AccountIDs) > 0 {
		clauses = append(clauses, datastore.In("UUID", exportFilter.AccountIDs...))
	}
	activeBan := datastore.And(
		datastore.Eq("restrictionState", "banned"),
		datastore.Or(
			datastore.Eq("bannedUntil", nil),
			datastore.Lte("bannedUntil", int64(0)),
			datastore.Gt("bannedUntil", now),
		),
	)
	activeMute := datastore.And(
		datastore.Eq("restrictionState", "muted"),
		datastore.Or(
			datastore.Eq("mutedUntil", nil),
			datastore.Lte("mutedUntil", int64(0)),
			datastore.Gt("mutedUntil", now),
		),
	)
	nonDeleted := datastore.Nin("lifecycleState", "anonymized", "soft_deleted")
	switch normalizedStatus {
	case "", "non_deleted":
		clauses = append(clauses, nonDeleted)
	case "all":
		// Explicitly include soft_deleted and anonymized accounts.
	case "banned":
		clauses = append(clauses, activeBan, nonDeleted)
	case "muted":
		clauses = append(clauses, activeMute, nonDeleted)
	case "locked":
		clauses = append(clauses, datastore.Gt("lockedUntil", now), nonDeleted)
	case "mfa_enabled":
		clauses = append(clauses, datastore.In("authenticatorType", "totp", "email"), nonDeleted)
	case "mfa_disabled":
		clauses = append(clauses, datastore.Nin("authenticatorType", "totp", "email"), nonDeleted)
	case "soft_deleted":
		clauses = append(clauses, datastore.Eq("lifecycleState", "soft_deleted"))
	case "deactivating":
		clauses = append(clauses, datastore.Eq("lifecycleState", "deactivating"))
	case "memorialized":
		clauses = append(clauses, datastore.Eq("lifecycleState", "memorialized"))
	case "anonymized":
		clauses = append(clauses, datastore.Eq("lifecycleState", "anonymized"))
	case "active":
		clauses = append(clauses, datastore.Nin("lifecycleState", "anonymized", "soft_deleted", "memorialized", "deactivating"))
	}

	filter := datastore.All()
	if len(clauses) > 0 {
		filter = datastore.And(clauses...)
	}
	docs, err := datastore.FindAll[document](
		ctx,
		authCol,
		filter,
		datastore.WithSort(datastore.Asc("uid"), datastore.Asc("UUID")),
		datastore.WithLimit(int64(limit)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}

	rows := make([]api.AdminUserExportRow, 0, len(docs))
	accountIDs := make([]string, 0, len(docs))
	for _, doc := range docs {
		cred := api.Credentials(doc)
		effStatus := effectiveAccountStatus(cred, now)
		if normalizedStatus == "active" && effStatus != "active" {
			continue
		}
		var uid int64
		if doc.UID != nil {
			uid = *doc.UID
		}
		factor := strings.TrimSpace(doc.Factor)
		if factor == "" {
			factor = "none"
		}
		restr := strings.TrimSpace(doc.RestrictionState)
		if restr == "" {
			restr = "active"
		}
		rows = append(rows, api.AdminUserExportRow{
			UID:               uid,
			AccountID:         doc.UUID,
			Email:             doc.Email,
			Roles:             append([]string(nil), doc.Roles...),
			Status:            effStatus,
			RestrictionState:  restr,
			MFAEnabled:        factor == "totp" || factor == "email",
			AuthenticatorType: factor,
			CreatedAt:         doc.Created,
			DeletedAt:         doc.DeletedAt,
			ScheduledPurgeAt:  doc.ScheduledPurgeAt,
		})
		if doc.UUID != "" {
			accountIDs = append(accountIDs, doc.UUID)
		}
	}

	if len(accountIDs) > 0 {
		lastLogin := make(map[string]int64, len(accountIDs))
		// rtt-guard:bounded batched session lookup (500 accounts per batch) for operator-triggered CSV export
		for start := 0; start < len(accountIDs); start += exportSessionBatchSz {
			end := min(start+exportSessionBatchSz, len(accountIDs))
			sessRows, sErr := datastore.FindAll[sessionDoc](
				ctx,
				sessCol,
				datastore.In("accountId", accountIDs[start:end]...),
				datastore.WithProjection("accountId", "createdAt", "lastSeenAt"),
			)
			if sErr != nil {
				return nil, sErr
			}
			for _, sr := range sessRows {
				ts := sr.LastSeenAt
				if sr.CreatedAt > ts {
					ts = sr.CreatedAt
				}
				if ts > lastLogin[sr.AccountID] {
					lastLogin[sr.AccountID] = ts
				}
			}
		}
		for i := range rows {
			rows[i].LastLoginAt = lastLogin[rows[i].AccountID]
		}
	}
	return rows, nil
}

// ListLockedAccounts returns accounts currently locked out by failed login attempts.
func (s *Store) ListLockedAccounts(ctx context.Context, now int64, limit int) ([]api.Credentials, error) {
	if now <= 0 {
		now = s.nowMillis()
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	authCol, err := s.col(ColUserAuths)
	if err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[document](
		ctx,
		authCol,
		datastore.Gt("lockedUntil", now),
		datastore.WithSort(datastore.Desc("lockedUntil"), datastore.Asc("uid")),
		datastore.WithLimit(int64(limit)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	out := make([]api.Credentials, 0, len(docs))
	for _, doc := range docs {
		out = append(out, api.Credentials(doc))
	}
	return out, nil
}
