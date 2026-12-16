package store

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
)

// BulkSetUserRoles applies replace/add/remove role mutations across up to MaxBulkRoleUsers accounts,
// enforcing caller super_admin protection, non-zero super_admin invariant, and cross-node cache invalidation.
func (r *RBAC) BulkSetUserRoles(ctx context.Context, in api.BulkUserRolesInput) (api.BulkUserRolesResult, error) {
	if r.Accounts == nil {
		return api.BulkUserRolesResult{}, errors.New("account directory unavailable")
	}
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" {
		mode = "add"
	}
	switch mode {
	case "replace", "add", "remove":
	default:
		return api.BulkUserRolesResult{}, api.ErrInvalidBulkInput
	}

	if len(in.UIDs) == 0 {
		return api.BulkUserRolesResult{}, api.ErrInvalidBulkInput
	}
	seenUID := make(map[int64]struct{}, len(in.UIDs))
	uids := make([]int64, 0, len(in.UIDs))
	for _, uid := range in.UIDs {
		if uid <= 0 {
			return api.BulkUserRolesResult{}, api.ErrInvalidBulkInput
		}
		if _, dup := seenUID[uid]; dup {
			continue
		}
		seenUID[uid] = struct{}{}
		uids = append(uids, uid)
	}
	maxUsers := r.policy(ctx).MaxBulkRoleUsers
	if maxUsers <= 0 {
		maxUsers = api.MaxBulkRoleUsers
	}
	if len(uids) > maxUsers {
		return api.BulkUserRolesResult{}, api.ErrBatchLimit
	}

	rawTokens := make([]string, 0, len(in.RoleIDs))
	seenToken := make(map[string]struct{}, len(in.RoleIDs))
	for _, raw := range in.RoleIDs {
		tok := strings.TrimSpace(raw)
		if tok == "" {
			return api.BulkUserRolesResult{}, api.ErrInvalidBulkInput
		}
		if _, dup := seenToken[tok]; dup {
			continue
		}
		seenToken[tok] = struct{}{}
		rawTokens = append(rawTokens, tok)
	}
	if (mode == "add" || mode == "remove") && len(rawTokens) == 0 {
		return api.BulkUserRolesResult{}, api.ErrInvalidBulkInput
	}

	st, err := r.store()
	if err != nil {
		return api.BulkUserRolesResult{}, err
	}

	targetRoleNames, err := resolveRequestedRoleNames(ctx, st, rawTokens)
	if err != nil {
		return api.BulkUserRolesResult{}, err
	}

	freshCtx := hotcache.WithFreshReads(ctx)

	// Build authoritative set of accounts currently holding super_admin to guarantee at least one remains.
	superAdmins := make(map[string]struct{})
	saAssignments, err := datastore.FindAll[roleAssignmentDoc](
		freshCtx,
		st.Collection(rbacAssignments),
		datastore.Eq("roleName", SuperAdminRoleName),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.BulkUserRolesResult{}, err
	}
	for _, a := range saAssignments {
		if a.AccountID != "" {
			superAdmins[a.AccountID] = struct{}{}
		}
	}
	actorIsSuperAdmin := in.ActorIsSuperAdmin
	if in.ActorAccountID != "" {
		if actorSummary, found, aErr := r.Accounts.ByAccountID(freshCtx, in.ActorAccountID); aErr == nil && found {
			if actorRoles, rErr := resolveEffectiveRoleNames(freshCtx, st, actorSummary.AccountID, actorSummary.Roles); rErr == nil && slices.Contains(actorRoles, SuperAdminRoleName) {
				superAdmins[actorSummary.AccountID] = struct{}{}
				actorIsSuperAdmin = true
			}
		}
	}

	summaries, err := r.Accounts.BatchByUIDs(freshCtx, uids)
	if err != nil {
		return api.BulkUserRolesResult{}, err
	}

	currentByUID := make(map[int64][]string, len(uids))
	for _, uid := range uids {
		summary, ok := summaries[uid]
		if !ok {
			continue
		}
		cur, rErr := resolveEffectiveRoleNames(freshCtx, st, summary.AccountID, summary.Roles)
		if rErr != nil {
			return api.BulkUserRolesResult{}, rErr
		}
		currentByUID[uid] = cur
		if slices.Contains(cur, SuperAdminRoleName) {
			superAdmins[summary.AccountID] = struct{}{}
		}
	}

	res := api.BulkUserRolesResult{
		SucceededUIDs: []int64{},
		Failed:        []api.BulkUserRoleFailure{},
	}

	for _, uid := range uids {
		summary, ok := summaries[uid]
		if !ok {
			res.Failed = append(res.Failed, api.BulkUserRoleFailure{
				UID:     uid,
				Code:    "rbac.user_not_found",
				Message: "user not found",
			})
			continue
		}
		curRoles := currentByUID[uid]
		nextRoles := computeNextRoles(curRoles, targetRoleNames, mode)

		hadSuperAdmin := slices.Contains(curRoles, SuperAdminRoleName)
		willHaveSuperAdmin := slices.Contains(nextRoles, SuperAdminRoleName)

		if !actorIsSuperAdmin && (hadSuperAdmin || willHaveSuperAdmin) {
			res.Failed = append(res.Failed, api.BulkUserRoleFailure{
				UID:     uid,
				Code:    "rbac.role_escalation_forbidden",
				Message: "only super_admin can assign or modify super_admin roles",
			})
			continue
		}

		if hadSuperAdmin && !willHaveSuperAdmin {
			if (in.ActorAccountID != "" && summary.AccountID == in.ActorAccountID) || (in.ActorUID > 0 && uid == in.ActorUID) {
				res.Failed = append(res.Failed, api.BulkUserRoleFailure{
					UID:     uid,
					Code:    "rbac.cannot_demote_self",
					Message: "cannot remove super_admin from your own account",
				})
				continue
			}
			if _, tracked := superAdmins[summary.AccountID]; tracked && len(superAdmins) <= 1 {
				res.Failed = append(res.Failed, api.BulkUserRoleFailure{
					UID:     uid,
					Code:    "rbac.last_super_admin",
					Message: "cannot leave the platform with zero super_admin accounts",
				})
				continue
			}
		}

		if err := r.SetUserRoles(ctx, uid, nextRoles, in.Now); err != nil {
			code := "rbac.service_unavailable"
			msg := "failed to update user roles"
			if errors.Is(err, api.ErrAbsent) {
				code = "rbac.user_not_found"
				msg = "user not found"
			} else if errors.Is(err, api.ErrRBACReference) {
				code = "rbac.reference_not_found"
				msg = "referenced role not found"
			}
			res.Failed = append(res.Failed, api.BulkUserRoleFailure{
				UID:     uid,
				Code:    code,
				Message: msg,
			})
			continue
		}

		if hadSuperAdmin && !willHaveSuperAdmin {
			delete(superAdmins, summary.AccountID)
		} else if !hadSuperAdmin && willHaveSuperAdmin {
			superAdmins[summary.AccountID] = struct{}{}
		}
		res.SucceededUIDs = append(res.SucceededUIDs, uid)
	}

	return res, nil
}

func resolveRequestedRoleNames(ctx context.Context, st datastore.Store, tokens []string) ([]string, error) {
	if len(tokens) == 0 {
		return []string{}, nil
	}
	docs, err := datastore.FindAll[roleDoc](
		ctx,
		st.Collection(rbacRoles),
		datastore.Or(
			datastore.In("roleUuid", tokens...),
			datastore.In("roleName", tokens...),
		),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]string, len(docs))
	byName := make(map[string]string, len(docs))
	for _, d := range docs {
		if d.RoleID != "" {
			byID[d.RoleID] = d.Name
		}
		if d.Name != "" {
			byName[d.Name] = d.Name
		}
	}
	resolved := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		if name, ok := byID[tok]; ok {
			resolved = append(resolved, name)
			continue
		}
		if name, ok := byName[tok]; ok {
			resolved = append(resolved, name)
			continue
		}
		return nil, api.ErrRBACReference
	}
	return dedupeStrings(resolved), nil
}

func computeNextRoles(current, target []string, mode string) []string {
	switch mode {
	case "replace":
		return dedupeStrings(append([]string(nil), target...))
	case "add":
		combined := make([]string, 0, len(current)+len(target))
		for _, r := range current {
			if r != implicitBaseRoleName {
				combined = append(combined, r)
			}
		}
		combined = append(combined, target...)
		return dedupeStrings(combined)
	case "remove":
		out := make([]string, 0, len(current))
		for _, r := range current {
			if r == implicitBaseRoleName {
				continue
			}
			if !slices.Contains(target, r) {
				out = append(out, r)
			}
		}
		return dedupeStrings(out)
	default:
		return dedupeStrings(append([]string(nil), current...))
	}
}
