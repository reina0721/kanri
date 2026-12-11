package session

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
)

var (
	auditLoginFailed          = audit.Define("accounts.login.failed")
	auditLockoutTriggered     = audit.Define("accounts.lockout.triggered")
	auditAdminSessionRevoke   = audit.Define("accounts.admin.session.revoke")
	auditAdminSessionBulkRev  = audit.Define("accounts.admin.session.revoke_bulk")
	errAnalyticsStoreMissing  = errors.New("analytics and governance store unavailable")
)

func (s *Accounts) GetActivityAnalytics(ctx context.Context, days int) (api.ActivityAnalytics, error) {
	ag, ok := s.Store.(api.AnalyticsGovernanceStore)
	if !ok {
		return api.ActivityAnalytics{}, errAnalyticsStoreMissing
	}
	return ag.GetActivityAnalytics(ctx, days, clock.Now(s.Clock).UnixMilli())
}

func (s *Accounts) GetSecurityPosture(ctx context.Context, days int) (api.SecurityPosture, error) {
	ag, ok := s.Store.(api.AnalyticsGovernanceStore)
	if !ok {
		return api.SecurityPosture{}, errAnalyticsStoreMissing
	}
	return ag.GetSecurityPosture(ctx, days, clock.Now(s.Clock).UnixMilli())
}

func (s *Accounts) ListOrgSessions(ctx context.Context, filter api.OrgSessionFilter) (api.OrgSessionList, error) {
	ag, ok := s.Store.(api.AnalyticsGovernanceStore)
	if !ok {
		return api.OrgSessionList{}, errAnalyticsStoreMissing
	}
	return ag.ListOrgSessions(ctx, filter, clock.Now(s.Clock).UnixMilli())
}

func (s *Accounts) AdminRevokeOrgSession(ctx context.Context, actor access.Principal, sessionID string) (string, error) {
	ag, ok := s.Store.(api.AnalyticsGovernanceStore)
	if !ok {
		return "", errAnalyticsStoreMissing
	}
	targetAccountID, err := ag.AdminRevokeSession(ctx, sessionID, actor.SessionID, clock.Now(s.Clock).UnixMilli())
	if err != nil {
		return "", err
	}
	// Best-effort durable audit emission on administrative session termination.
	_ = audit.Emit(ctx, s.Audit, audit.Event{
		Action:  auditAdminSessionRevoke,
		Actor:   audit.UUID(actor.AccountID),
		Object:  audit.Ref("session", sessionID),
		Outcome: audit.Succeeded,
	})
	return targetAccountID, nil
}

func (s *Accounts) AdminBulkRevokeOrgSessions(ctx context.Context, actor access.Principal, in api.BulkRevokeSessionsInput) (api.BulkRevokeSessionsResult, error) {
	ag, ok := s.Store.(api.AnalyticsGovernanceStore)
	if !ok {
		return api.BulkRevokeSessionsResult{}, errAnalyticsStoreMissing
	}
	in.ExcludeSessionID = actor.SessionID
	in.Now = clock.Now(s.Clock).UnixMilli()
	res, err := ag.AdminBulkRevokeSessions(ctx, in)
	if err != nil {
		return api.BulkRevokeSessionsResult{}, err
	}
	// Best-effort durable audit emission on administrative bulk session revocation.
	_ = audit.Emit(ctx, s.Audit, audit.Event{
		Action:  auditAdminSessionBulkRev,
		Actor:   audit.UUID(actor.AccountID),
		Object:  audit.Ref("session", "bulk"),
		Outcome: audit.Succeeded,
	})
	return res, nil
}
