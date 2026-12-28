package http

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	stdhttp "net/http"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/session"
)

// AdminBulkUserOperations is implemented by session.Accounts for bulk user moderation, unlock, and CSV export.
type AdminBulkUserOperations interface {
	BulkRestriction(ctx context.Context, actor access.Principal, in api.BulkRestrictionInput) (api.BulkUserOpResult, error)
	BulkUnlock(ctx context.Context, actor access.Principal, uids []int64) (api.BulkUserOpResult, error)
	ExportUsers(ctx context.Context, actor access.Principal, filter api.AdminUserExportFilter) ([]api.AdminUserExportRow, error)
}

func (e endpoints) bulkRestriction(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ops, ok := e.actions.Sessions.(AdminBulkUserOperations)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	var in BulkRestrictionRequest
	if !e.responder.Decode(w, r, &in) {
		return
	}
	var expiresAt *int64
	if in.ExpiresAt != nil && strings.TrimSpace(*in.ExpiresAt) != "" {
		ts, parseErr := time.Parse(time.RFC3339, strings.TrimSpace(*in.ExpiresAt))
		if parseErr != nil {
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
			return
		}
		ms := ts.UTC().UnixMilli()
		expiresAt = &ms
	}
	res, err := ops.BulkRestriction(r.Context(), actor, api.BulkRestrictionInput{
		UIDs:      in.UIDs,
		Action:    in.Action,
		Reason:    in.Reason,
		ExpiresAt: expiresAt,
	})
	if err != nil {
		var limitErr session.BatchLimitError
		if errors.As(err, &limitErr) {
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.batch_limit_exceeded", map[string]any{"max": limitErr.Max})
			return
		}
		if errors.Is(err, session.ErrInvalidBulkInput) {
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
			return
		}
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	e.responder.OK(w, r, toBulkUserOpData(res))
}

func (e endpoints) bulkUnlock(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ops, ok := e.actions.Sessions.(AdminBulkUserOperations)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	var in BulkUnlockRequest
	if !e.responder.Decode(w, r, &in) {
		return
	}
	res, err := ops.BulkUnlock(r.Context(), actor, in.UIDs)
	if err != nil {
		var limitErr session.BatchLimitError
		if errors.As(err, &limitErr) {
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.batch_limit_exceeded", map[string]any{"max": limitErr.Max})
			return
		}
		if errors.Is(err, session.ErrInvalidBulkInput) {
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
			return
		}
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	e.responder.OK(w, r, toBulkUserOpData(res))
}

func (e endpoints) exportUsersCSV(w stdhttp.ResponseWriter, r *stdhttp.Request, actor access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ops, ok := e.actions.Sessions.(AdminBulkUserOperations)
	if !ok {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	roleFilter := strings.TrimSpace(r.URL.Query().Get("role"))
	deptFilter := strings.TrimSpace(r.URL.Query().Get("department"))
	teamID := strings.TrimSpace(r.URL.Query().Get("teamId"))
	includeSubteams := true
	if rawSub := strings.TrimSpace(r.URL.Query().Get("includeSubteams")); rawSub != "" {
		includeSubteams = !strings.EqualFold(rawSub, "false") && rawSub != "0"
	}
	var createdAfter *int64
	if rawAfter := strings.TrimSpace(r.URL.Query().Get("createdAfter")); rawAfter != "" {
		ts, parseErr := time.Parse(time.RFC3339, rawAfter)
		if parseErr != nil {
			e.writeError(w, r, stdhttp.StatusUnprocessableEntity, "accounts.invalid_input", nil)
			return
		}
		ms := ts.UTC().UnixMilli()
		createdAfter = &ms
	}
	rows, err := ops.ExportUsers(r.Context(), actor, api.AdminUserExportFilter{
		Status:          status,
		Query:           query,
		Role:            roleFilter,
		Department:      deptFilter,
		TeamID:          teamID,
		IncludeSubteams: includeSubteams,
		CreatedAfter:    createdAfter,
	})
	if err != nil {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}

	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	if err := cw.Write([]string{
		"uid", "accountId", "username", "nickname", "email", "department", "jobTitle", "roles",
		"status", "restrictionState", "mfaEnabled", "authenticatorType", "createdAt", "deletedAt", "scheduledPurgeAt", "lastLoginAt",
	}); err != nil {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}
	for _, row := range rows {
		createdAt := ""
		if row.CreatedAt > 0 {
			createdAt = formatRFC3339Millis(row.CreatedAt)
		}
		deletedAt := ""
		if row.DeletedAt != nil && *row.DeletedAt > 0 {
			deletedAt = formatRFC3339Millis(*row.DeletedAt)
		}
		scheduledPurgeAt := ""
		if row.ScheduledPurgeAt != nil && *row.ScheduledPurgeAt > 0 {
			scheduledPurgeAt = formatRFC3339Millis(*row.ScheduledPurgeAt)
		}
		lastLoginAt := ""
		if row.LastLoginAt > 0 {
			lastLoginAt = formatRFC3339Millis(row.LastLoginAt)
		}
		if err := cw.Write([]string{
			strconv.FormatInt(row.UID, 10),
			row.AccountID,
			sanitizeCSVCell(row.Username),
			sanitizeCSVCell(row.Nickname),
			sanitizeCSVCell(row.Email),
			sanitizeCSVCell(row.Department),
			sanitizeCSVCell(row.JobTitle),
			sanitizeCSVCell(strings.Join(row.Roles, ";")),
			row.Status,
			row.RestrictionState,
			strconv.FormatBool(row.MFAEnabled),
			row.AuthenticatorType,
			createdAt,
			deletedAt,
			scheduledPurgeAt,
			lastLoginAt,
		}); err != nil {
			e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
			return
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		e.writeError(w, r, stdhttp.StatusServiceUnavailable, "accounts.service_unavailable", nil)
		return
	}

	payload := buf.Bytes()
	sum := sha256.Sum256(payload)
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="kanri-users.csv"`)
	w.Header().Set("X-Export-SHA256", hex.EncodeToString(sum[:]))
	w.Header().Set("X-Export-Count", strconv.Itoa(len(rows)))
	w.WriteHeader(stdhttp.StatusOK)
	if _, err := w.Write(payload); err != nil {
		return
	}
}

func sanitizeCSVCell(v string) string {
	if v == "" {
		return ""
	}
	switch v[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + v
	default:
		return v
	}
}

func toBulkUserOpData(res api.BulkUserOpResult) BulkUserOpData {
	succeeded := res.SucceededUIDs
	if succeeded == nil {
		succeeded = []int64{}
	}
	failed := make([]BulkUserFailureData, 0, len(res.Failed))
	for _, f := range res.Failed {
		failed = append(failed, BulkUserFailureData{
			UID:     f.UID,
			Code:    f.Code,
			Message: f.Message,
		})
	}
	return BulkUserOpData{
		SucceededUIDs: succeeded,
		Failed:        failed,
	}
}
