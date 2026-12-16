package store

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/entropy"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/engine"
)

func normalizeMemberRoles(raw []string) ([]string, bool) {
	if len(raw) == 0 {
		return []string{}, true
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		r := strings.ToLower(strings.TrimSpace(item))
		if r == "" {
			continue
		}
		switch r {
		case "owner", "manager", "member":
			if !slices.Contains(out, r) {
				out = append(out, r)
			}
		default:
			return nil, false
		}
	}
	return out, true
}

func toTeamBindingRecord(d teamRoleBindingDoc, teamName string, inherited bool) api.TeamRoleBindingRecord {
	mRoles := d.MemberRoles
	if mRoles == nil {
		mRoles = []string{}
	}
	sk := engine.NormalizeScopeKind(d.ScopeKind)
	if sk == "" {
		sk = engine.ScopeGlobal
	}
	return api.TeamRoleBindingRecord{
		BindingID:       d.BindingID,
		TeamID:          d.TeamID,
		TeamName:        teamName,
		RoleID:          d.RoleUUID,
		RoleName:        d.RoleName,
		IncludeSubteams: d.IncludeSubteams,
		MemberRoles:     mRoles,
		ScopeKind:       sk,
		ScopeTeamID:     d.ScopeTeamID,
		ExpiresAt:       d.ExpiresAt,
		Note:            d.Note,
		CreatedBy:       d.CreatedBy,
		CreatedAt:       d.CreatedAt,
		UpdatedAt:       d.UpdatedAt,
		Inherited:       inherited,
	}
}

func (r *RBAC) RequireElevatedBearer(ctx context.Context) bool {
	return r.policy(ctx).RequireElevatedBearerForRBACMutations
}

func (r *RBAC) MaxBulkUsers(ctx context.Context) int {
	return r.policy(ctx).MaxBulkRoleUsers
}

func (r *RBAC) resolveRoleDoc(ctx context.Context, st datastore.Store, roleIDOrName string) (roleDoc, error) {
	tok := strings.TrimSpace(roleIDOrName)
	if tok == "" {
		return roleDoc{}, api.ErrRBACReference
	}
	var doc roleDoc
	found, err := st.Collection(rbacRoles).FindOne(
		ctx,
		datastore.Or(datastore.Eq("roleUuid", tok), datastore.Eq("roleName", tok)),
		&doc,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return roleDoc{}, err
	}
	if !found {
		return roleDoc{}, api.ErrRBACReference
	}
	return doc, nil
}

func (r *RBAC) ListTeamRoleBindings(ctx context.Context, q api.TeamRoleBindingsQuery) ([]api.TeamRoleBindingRecord, int64, error) {
	st, err := r.store()
	if err != nil {
		return nil, 0, err
	}
	page := q.Page
	if page < 1 {
		page = 1
	}
	pageSize := q.PageSize
	if pageSize < 1 || pageSize > 100 {
		pageSize = 50
	}
	var clauses []datastore.Filter
	if tid := strings.TrimSpace(q.TeamID); tid != "" {
		clauses = append(clauses, datastore.Eq("teamId", tid))
	}
	if rid := strings.TrimSpace(q.RoleID); rid != "" {
		clauses = append(clauses, datastore.Or(datastore.Eq("roleUuid", rid), datastore.Eq("roleName", rid)))
	}
	if !q.IncludeExpired {
		now := r.nowMillis()
		clauses = append(clauses, datastore.Or(
			datastore.Eq("expiresAt", nil),
			datastore.Lte("expiresAt", int64(0)),
			datastore.Gt("expiresAt", now),
		))
	}
	filter := datastore.And(clauses...)
	col := st.Collection(rbacTeamBindings)
	total, err := col.Count(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []api.TeamRoleBindingRecord{}, 0, nil
	}
	docs, err := datastore.FindAll[teamRoleBindingDoc](
		ctx,
		col,
		filter,
		datastore.WithSort(datastore.Desc("createdAt"), datastore.Asc("bindingId")),
		datastore.WithSkip(int64((page-1)*pageSize)),
		datastore.WithLimit(int64(pageSize)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, 0, err
	}
	teamNames := r.batchTeamNames(ctx, docs)
	out := make([]api.TeamRoleBindingRecord, 0, len(docs))
	for _, d := range docs {
		out = append(out, toTeamBindingRecord(d, teamNames[d.TeamID], false))
	}
	return out, total, nil
}

func (r *RBAC) batchTeamNames(ctx context.Context, docs []teamRoleBindingDoc) map[string]string {
	out := make(map[string]string, len(docs))
	if r.Teams == nil || len(docs) == 0 {
		return out
	}
	tids := make([]string, 0, len(docs))
	for _, d := range docs {
		if d.TeamID != "" && !slices.Contains(tids, d.TeamID) {
			tids = append(tids, d.TeamID)
		}
	}
	if sums, err := r.Teams.BatchTeamSummaries(ctx, tids); err == nil {
		for id, s := range sums {
			out[id] = s.Name
		}
	}
	return out
}

func (r *RBAC) ListEffectiveTeamRoles(ctx context.Context, teamID string) (api.TeamEffectiveRolesRecord, error) {
	teamID = strings.TrimSpace(teamID)
	if teamID == "" {
		return api.TeamEffectiveRolesRecord{}, api.ErrInvalidBulkInput
	}
	st, err := r.store()
	if err != nil {
		return api.TeamEffectiveRolesRecord{}, err
	}
	out := api.TeamEffectiveRolesRecord{
		TeamID:                teamID,
		DirectBindings:        []api.TeamRoleBindingRecord{},
		InheritedBindings:     []api.TeamRoleBindingRecord{},
		DeniedRBACPermissions: []string{},
	}
	var ancIDs []string
	if r.Teams != nil {
		if sums, tErr := r.Teams.BatchTeamSummaries(ctx, []string{teamID}); tErr == nil {
			if sum, ok := sums[teamID]; ok {
				out.TeamName = sum.Name
				ancIDs = sum.AncestorTeamIDs
			}
		}
	}
	queryIDs := make([]string, 0, len(ancIDs)+1)
	queryIDs = append(queryIDs, teamID)
	queryIDs = append(queryIDs, ancIDs...)

	docs, err := datastore.FindAll[teamRoleBindingDoc](
		ctx,
		st.Collection(rbacTeamBindings),
		datastore.In("teamId", queryIDs...),
		datastore.WithSort(datastore.Desc("createdAt")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.TeamEffectiveRolesRecord{}, err
	}
	teamNames := r.batchTeamNames(ctx, docs)
	now := r.nowMillis()
	hasActive := false
	for _, d := range docs {
		active := d.ExpiresAt == nil || *d.ExpiresAt <= 0 || *d.ExpiresAt > now
		if d.TeamID == teamID {
			out.DirectBindings = append(out.DirectBindings, toTeamBindingRecord(d, teamNames[d.TeamID], false))
			if active {
				hasActive = true
			}
		} else if d.IncludeSubteams {
			out.InheritedBindings = append(out.InheritedBindings, toTeamBindingRecord(d, teamNames[d.TeamID], true))
			if active {
				hasActive = true
			}
		}
	}
	out.RoleBoundProtected = hasActive && r.policy(ctx).BlockTeamManagerOnRoleBoundTeams
	return out, nil
}

func (r *RBAC) CreateTeamRoleBinding(ctx context.Context, in api.CreateTeamRoleBindingInput) (api.TeamRoleBindingRecord, error) {
	teamID := strings.TrimSpace(in.TeamID)
	if teamID == "" {
		return api.TeamRoleBindingRecord{}, api.ErrTeamNotFound
	}
	mRoles, ok := normalizeMemberRoles(in.MemberRoles)
	if !ok {
		return api.TeamRoleBindingRecord{}, api.ErrInvalidBulkInput
	}
	sk := engine.NormalizeScopeKind(in.ScopeKind)
	if sk == "" {
		return api.TeamRoleBindingRecord{}, api.ErrInvalidScope
	}
	scopeTeamID := strings.TrimSpace(in.ScopeTeamID)
	if sk == engine.ScopeTeam && scopeTeamID == "" {
		scopeTeamID = teamID
	}
	if sk != engine.ScopeTeam {
		scopeTeamID = ""
	}
	var teamName string
	if r.Teams != nil {
		checkIDs := []string{teamID}
		if scopeTeamID != "" && scopeTeamID != teamID {
			checkIDs = append(checkIDs, scopeTeamID)
		}
		sums, tErr := r.Teams.BatchTeamSummaries(ctx, checkIDs)
		if tErr != nil {
			return api.TeamRoleBindingRecord{}, tErr
		}
		sum, exists := sums[teamID]
		if !exists {
			return api.TeamRoleBindingRecord{}, api.ErrTeamNotFound
		}
		teamName = sum.Name
		if scopeTeamID != "" {
			if _, ok := sums[scopeTeamID]; !ok {
				return api.TeamRoleBindingRecord{}, api.ErrTeamNotFound
			}
		}
	}

	st, err := r.store()
	if err != nil {
		return api.TeamRoleBindingRecord{}, err
	}
	pol := r.policy(ctx)
	role, err := r.resolveRoleDoc(ctx, st, in.RoleIDOrName)
	if err != nil {
		return api.TeamRoleBindingRecord{}, err
	}
	if role.Name == SuperAdminRoleName {
		if !pol.AllowSuperAdminTeamBinding {
			return api.TeamRoleBindingRecord{}, api.ErrSuperAdminTeamBindingDeny
		}
		if !in.ActorIsSuperAdmin {
			return api.TeamRoleBindingRecord{}, api.ErrRoleEscalation
		}
	}

	// Enforce delegation superset guardrail for non-super_admin actors.
	if pol.EnforceDelegationSuperset && !in.ActorIsSuperAdmin && in.ActorAccountID != "" {
		actorEval, aErr := r.evalAccountSnapshot(ctx, in.ActorAccountID, in.Now)
		if aErr == nil && !actorEval.IsSuperAdmin {
			allRoles, rErr := datastore.FindAll[roleDoc](ctx, st.Collection(rbacRoles), datastore.All(), datastore.WithPrimaryRead())
			if rErr == nil {
				expanded := engine.ExpandRolePermissions(toRoleDefs(allRoles), pol.MaxRoleInheritanceDepth)
				for _, perm := range expanded[role.RoleID] {
					if !engine.MatchAnyPermission(actorEval.EffectivePerms, perm) {
						return api.TeamRoleBindingRecord{}, api.ErrDelegationSuperset
					}
				}
			}
		}
	}

	// Check team binding limit and SoD block policy.
	existingOnTeam, err := datastore.FindAll[teamRoleBindingDoc](ctx, st.Collection(rbacTeamBindings), datastore.Eq("teamId", teamID), datastore.WithPrimaryRead())
	if err != nil {
		return api.TeamRoleBindingRecord{}, err
	}
	if len(existingOnTeam) >= pol.MaxTeamBindingsPerTeam {
		return api.TeamRoleBindingRecord{}, api.ErrTeamBindingLimit
	}
	if pol.SoDEnforcementMode == "block" && len(pol.MutuallyExclusiveRolePairs) > 0 {
		teamRoleNames := []string{role.Name}
		for _, eb := range existingOnTeam {
			if eb.ExpiresAt != nil && *eb.ExpiresAt > 0 && *eb.ExpiresAt <= in.Now {
				continue
			}
			teamRoleNames = append(teamRoleNames, eb.RoleName)
		}
		if len(engine.CheckSoDConflicts(teamRoleNames, pol.MutuallyExclusiveRolePairs)) > 0 {
			return api.TeamRoleBindingRecord{}, api.ErrSoDConflict
		}
	}

	id, err := entropy.UUIDv7(nil)
	if err != nil {
		return api.TeamRoleBindingRecord{}, err
	}
	doc := teamRoleBindingDoc{
		BindingID:       id,
		TeamID:          teamID,
		RoleUUID:        role.RoleID,
		RoleName:        role.Name,
		IncludeSubteams: in.IncludeSubteams,
		MemberRoles:     mRoles,
		ScopeKind:       sk,
		ScopeTeamID:     scopeTeamID,
		ExpiresAt:       in.ExpiresAt,
		Note:            strings.TrimSpace(in.Note),
		CreatedBy:       in.ActorAccountID,
		CreatedAt:       in.Now,
		UpdatedAt:       in.Now,
	}
	if err := st.Collection(rbacTeamBindings).Insert(ctx, doc); err != nil {
		if errors.Is(err, datastore.ErrDuplicateKey) {
			return api.TeamRoleBindingRecord{}, api.ErrDuplicate
		}
		return api.TeamRoleBindingRecord{}, err
	}
	if r.Cache != nil {
		r.Cache.InvalidateAll()
	}
	return toTeamBindingRecord(doc, teamName, false), nil
}

func (r *RBAC) UpdateTeamRoleBinding(ctx context.Context, in api.UpdateTeamRoleBindingInput) (api.TeamRoleBindingRecord, error) {
	bindingID := strings.TrimSpace(in.BindingID)
	if bindingID == "" {
		return api.TeamRoleBindingRecord{}, api.ErrAbsent
	}
	st, err := r.store()
	if err != nil {
		return api.TeamRoleBindingRecord{}, err
	}
	var existing teamRoleBindingDoc
	found, err := st.Collection(rbacTeamBindings).FindOne(ctx, datastore.Eq("bindingId", bindingID), &existing, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.TeamRoleBindingRecord{}, err
	}
	if !found {
		return api.TeamRoleBindingRecord{}, api.ErrAbsent
	}
	if existing.RoleName == SuperAdminRoleName && !in.ActorIsSuperAdmin {
		return api.TeamRoleBindingRecord{}, api.ErrRoleEscalation
	}
	upd := datastore.NewUpdate().Set("updatedAt", in.Now)
	if in.IncludeSubteams != nil {
		upd = upd.Set("includeSubteams", *in.IncludeSubteams)
	}
	if in.HasMemberRoles {
		mRoles, ok := normalizeMemberRoles(in.MemberRoles)
		if !ok {
			return api.TeamRoleBindingRecord{}, api.ErrInvalidBulkInput
		}
		upd = upd.Set("memberRoles", mRoles)
	}
	if in.ScopeKind != nil {
		sk := engine.NormalizeScopeKind(*in.ScopeKind)
		if sk == "" {
			return api.TeamRoleBindingRecord{}, api.ErrInvalidScope
		}
		upd = upd.Set("scopeKind", sk)
		if sk != engine.ScopeTeam {
			upd = upd.Set("scopeTeamId", "")
		} else if in.ScopeTeamID == nil && existing.ScopeTeamID == "" {
			upd = upd.Set("scopeTeamId", existing.TeamID)
		}
	}
	if in.ScopeTeamID != nil {
		upd = upd.Set("scopeTeamId", strings.TrimSpace(*in.ScopeTeamID))
	}
	if in.ClearExpiry {
		upd = upd.Unset("expiresAt")
	} else if in.ExpiresAt != nil {
		upd = upd.Set("expiresAt", *in.ExpiresAt)
	}
	if in.Note != nil {
		upd = upd.Set("note", strings.TrimSpace(*in.Note))
	}
	var updated teamRoleBindingDoc
	found, err = st.Collection(rbacTeamBindings).FindOneAndUpdate(ctx, datastore.Eq("bindingId", bindingID), upd, &updated, datastore.WithReturnAfter(true))
	if err != nil {
		if errors.Is(err, datastore.ErrDuplicateKey) {
			return api.TeamRoleBindingRecord{}, api.ErrDuplicate
		}
		return api.TeamRoleBindingRecord{}, err
	}
	if !found {
		return api.TeamRoleBindingRecord{}, api.ErrAbsent
	}
	if r.Cache != nil {
		r.Cache.InvalidateAll()
	}
	teamNames := r.batchTeamNames(ctx, []teamRoleBindingDoc{updated})
	return toTeamBindingRecord(updated, teamNames[updated.TeamID], false), nil
}

func (r *RBAC) DeleteTeamRoleBinding(ctx context.Context, bindingID, _ string, actorIsSuperAdmin bool) error {
	bindingID = strings.TrimSpace(bindingID)
	if bindingID == "" {
		return api.ErrAbsent
	}
	st, err := r.store()
	if err != nil {
		return err
	}
	var existing teamRoleBindingDoc
	found, err := st.Collection(rbacTeamBindings).FindOne(ctx, datastore.Eq("bindingId", bindingID), &existing, datastore.WithOnePrimaryRead())
	if err != nil {
		return err
	}
	if !found {
		return api.ErrAbsent
	}
	if existing.RoleName == SuperAdminRoleName && !actorIsSuperAdmin {
		return api.ErrRoleEscalation
	}
	deleted, err := st.Collection(rbacTeamBindings).DeleteOne(ctx, datastore.Eq("bindingId", bindingID))
	if err != nil {
		return err
	}
	if deleted == 0 {
		return api.ErrAbsent
	}
	if r.Cache != nil {
		r.Cache.InvalidateAll()
	}
	return nil
}

func (r *RBAC) ListRoleAssignments(ctx context.Context, roleID string, page, pageSize int) (api.RoleAssignmentsRecord, error) {
	st, err := r.store()
	if err != nil {
		return api.RoleAssignmentsRecord{}, err
	}
	role, err := r.resolveRoleDoc(ctx, st, roleID)
	if err != nil {
		return api.RoleAssignmentsRecord{}, api.ErrAbsent
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 50
	}
	assignCol := st.Collection(rbacAssignments)
	uFilter := datastore.Eq("roleUuid", role.RoleID)
	aDocs, err := datastore.FindAll[roleAssignmentDoc](
		ctx,
		assignCol,
		uFilter,
		datastore.WithSort(datastore.Desc("editDateTime")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.RoleAssignmentsRecord{}, err
	}
	now := r.nowMillis()
	activeDocs := make([]roleAssignmentDoc, 0, len(aDocs))
	seenAcc := make(map[string]struct{}, len(aDocs))
	expiredAcc := make(map[string]struct{})
	accIDs := make([]string, 0, len(aDocs))
	for _, a := range aDocs {
		if a.AccountID == "" {
			continue
		}
		if a.ExpiresAt != nil && *a.ExpiresAt > 0 && *a.ExpiresAt <= now {
			expiredAcc[a.AccountID] = struct{}{}
			continue
		}
		if _, dup := seenAcc[a.AccountID]; dup {
			continue
		}
		seenAcc[a.AccountID] = struct{}{}
		activeDocs = append(activeDocs, a)
		accIDs = append(accIDs, a.AccountID)
	}
	var summaries map[string]AccountSummary
	if r.Accounts != nil && len(accIDs) > 0 {
		summaries, _ = r.Accounts.BatchByAccountIDs(ctx, accIDs)
	}
	allUsers := make([]api.RoleUserAssignee, 0, len(activeDocs))
	for _, a := range activeDocs {
		sk := engine.NormalizeScopeKind(a.ScopeKind)
		if sk == "" {
			sk = engine.ScopeGlobal
		}
		item := api.RoleUserAssignee{
			AccountID:   a.AccountID,
			ScopeKind:   sk,
			ScopeTeamID: a.ScopeTeamID,
			ExpiresAt:   a.ExpiresAt,
			Note:        a.Note,
			UpdatedAt:   a.UpdatedAt,
		}
		if sum, ok := summaries[a.AccountID]; ok {
			item.UID = sum.UID
			item.Email = sum.Email
		}
		allUsers = append(allUsers, item)
	}
	if holderReader, ok := r.Accounts.(accountRoleHoldersReader); ok && role.Name != "" {
		if holders, hErr := holderReader.ListActiveByRole(ctx, role.Name); hErr == nil {
			for _, sum := range holders {
				if sum.AccountID == "" {
					continue
				}
				if _, already := seenAcc[sum.AccountID]; already {
					continue
				}
				if _, exp := expiredAcc[sum.AccountID]; exp {
					continue
				}
				seenAcc[sum.AccountID] = struct{}{}
				allUsers = append(allUsers, api.RoleUserAssignee{
					AccountID: sum.AccountID,
					UID:       sum.UID,
					Email:     sum.Email,
					ScopeKind: engine.ScopeGlobal,
					UpdatedAt: sum.CreatedAt,
				})
			}
		}
	}
	slices.SortFunc(allUsers, func(a, b api.RoleUserAssignee) int {
		if a.UpdatedAt != b.UpdatedAt {
			if a.UpdatedAt > b.UpdatedAt {
				return -1
			}
			return 1
		}
		if a.UID != b.UID {
			if a.UID < b.UID {
				return -1
			}
			return 1
		}
		return strings.Compare(a.AccountID, b.AccountID)
	})
	uTotal := int64(len(allUsers))
	start := (page - 1) * pageSize
	if start > len(allUsers) {
		start = len(allUsers)
	}
	end := start + pageSize
	if end > len(allUsers) {
		end = len(allUsers)
	}
	users := allUsers[start:end]

	bCol := st.Collection(rbacTeamBindings)
	bFilter := datastore.Eq("roleUuid", role.RoleID)
	tTotal, err := bCol.Count(ctx, bFilter)
	if err != nil {
		return api.RoleAssignmentsRecord{}, err
	}
	bDocs, err := datastore.FindAll[teamRoleBindingDoc](
		ctx,
		bCol,
		bFilter,
		datastore.WithSort(datastore.Desc("createdAt")),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.RoleAssignmentsRecord{}, err
	}
	teamNames := r.batchTeamNames(ctx, bDocs)
	bindings := make([]api.TeamRoleBindingRecord, 0, len(bDocs))
	for _, d := range bDocs {
		bindings = append(bindings, toTeamBindingRecord(d, teamNames[d.TeamID], false))
	}

	return api.RoleAssignmentsRecord{
		RoleID:       role.RoleID,
		RoleName:     role.Name,
		Users:        users,
		UsersTotal:   uTotal,
		TeamBindings: bindings,
		TeamsTotal:   tTotal,
	}, nil
}

func (r *RBAC) ExplainAccountRBAC(ctx context.Context, uid int64, targetPermission string, now int64) (api.RBACExplainResult, error) {
	if r.Accounts == nil {
		return api.RBACExplainResult{}, errors.New("account directory unavailable")
	}
	summary, found, err := r.Accounts.ByUID(ctx, uid)
	if err != nil {
		return api.RBACExplainResult{}, err
	}
	if !found {
		return api.RBACExplainResult{}, api.ErrAbsent
	}
	return r.ExplainAccountRBACByID(ctx, summary.AccountID, targetPermission, now)
}

func (r *RBAC) ExplainAccountRBACByID(ctx context.Context, accountID, targetPermission string, now int64) (api.RBACExplainResult, error) {
	if r.Accounts == nil {
		return api.RBACExplainResult{}, errors.New("account directory unavailable")
	}
	st, err := r.store()
	if err != nil {
		return api.RBACExplainResult{}, err
	}
	if now <= 0 {
		now = r.nowMillis()
	}
	evalOut, orgCtx, summary, err := runEngineForAccount(ctx, st, r.Accounts, r.Teams, r.policy(ctx), accountID, now)
	if err != nil {
		return api.RBACExplainResult{}, err
	}
	if summary.AccountID == "" {
		return api.RBACExplainResult{}, api.ErrAbsent
	}
	effPerms := make([]api.ExplainEffectivePermission, 0, len(evalOut.EffectivePerms))
	for _, code := range evalOut.EffectivePerms {
		effPerms = append(effPerms, api.ExplainEffectivePermission{
			Code:    code,
			Sources: evalOut.PermissionSources[code],
		})
	}
	res := api.RBACExplainResult{
		AccountID:            summary.AccountID,
		UID:                  summary.UID,
		Email:                summary.Email,
		IsSuperAdmin:         evalOut.IsSuperAdmin,
		DirectRoles:          evalOut.DirectRoles,
		InheritedTeamRoles:   evalOut.InheritedTeamRoles,
		InheritedRoleChain:   evalOut.InheritedRoleChain,
		EffectiveRoleNames:   evalOut.EffectiveRoleNames,
		EffectivePermissions: effPerms,
		DeniedByOrgCeiling:   evalOut.DeniedByOrgCeiling,
		ExpiredGrants:        evalOut.ExpiredGrants,
		SoDConflicts:         evalOut.SoDConflicts,
	}
	tp := strings.TrimSpace(targetPermission)
	if tp != "" {
		res.TargetPermission = tp
		var matchedSources []api.PermissionSource
		for code, srcs := range evalOut.PermissionSources {
			if engine.MatchPermission(code, tp) {
				matchedSources = append(matchedSources, srcs...)
			}
		}
		var deniedBy []api.ExplainOrgCeilingDeny
		if !evalOut.IsSuperAdmin {
			for _, c := range orgCtx.OrgCeilings {
				for _, pat := range c.DeniedPermissions {
					if engine.MatchPermission(pat, tp) {
						deniedBy = append(deniedBy, api.ExplainOrgCeilingDeny{
							TeamID:     c.TeamID,
							TeamName:   c.TeamName,
							Pattern:    pat,
							Permission: tp,
						})
					}
				}
			}
		}
		allowed := evalOut.IsSuperAdmin || (len(matchedSources) > 0 && len(deniedBy) == 0)
		res.TargetAllowed = &allowed
		res.TargetSources = matchedSources
		res.TargetDeniedBy = deniedBy
	}
	return res, nil
}

// CheckTeamMutationAllowed implements rbac.team-guard@1 to prevent privilege escalation through
// team membership mutations or org tree reparenting.
func (r *RBAC) CheckTeamMutationAllowed(ctx context.Context, in api.TeamMutationCheck) (bool, string, error) {
	teamID := strings.TrimSpace(in.TeamID)
	if teamID == "" {
		return true, "", nil
	}
	st, err := r.store()
	if err != nil {
		return false, "", err
	}
	pol := r.policy(ctx)
	now := r.nowMillis()

	// Collect relevant teams whose bindings affect members of teamID (teamID + its ancestors;
	// on reparent also include NewParentID + its ancestors).
	checkTeamIDs := []string{teamID}
	if r.Teams != nil {
		lookup := []string{teamID}
		if in.IsReparent && strings.TrimSpace(in.NewParentID) != "" {
			lookup = append(lookup, strings.TrimSpace(in.NewParentID))
		}
		if sums, tErr := r.Teams.BatchTeamSummaries(ctx, lookup); tErr == nil {
			if s, ok := sums[teamID]; ok {
				for _, anc := range s.AncestorTeamIDs {
					if !slices.Contains(checkTeamIDs, anc) {
						checkTeamIDs = append(checkTeamIDs, anc)
					}
				}
			}
			if in.IsReparent && strings.TrimSpace(in.NewParentID) != "" {
				np := strings.TrimSpace(in.NewParentID)
				if !slices.Contains(checkTeamIDs, np) {
					checkTeamIDs = append(checkTeamIDs, np)
				}
				if s, ok := sums[np]; ok {
					for _, anc := range s.AncestorTeamIDs {
						if !slices.Contains(checkTeamIDs, anc) {
							checkTeamIDs = append(checkTeamIDs, anc)
						}
					}
				}
			}
		}
	}

	bDocs, err := datastore.FindAll[teamRoleBindingDoc](
		ctx,
		st.Collection(rbacTeamBindings),
		datastore.In("teamId", checkTeamIDs...),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return false, "", err
	}
	var activeBindings []teamRoleBindingDoc
	for _, b := range bDocs {
		if b.ExpiresAt != nil && *b.ExpiresAt > 0 && *b.ExpiresAt <= now {
			continue
		}
		if b.TeamID != teamID && !b.IncludeSubteams {
			continue
		}
		activeBindings = append(activeBindings, b)
	}
	if len(activeBindings) == 0 {
		return true, "", nil
	}

	// Non-admin team self-service route: block completely when policy forbids mutating role-bound teams.
	if !in.IsAdminRoute {
		if pol.BlockTeamManagerOnRoleBoundTeams {
			return false, "teams.role_bound_protected", nil
		}
		return true, "", nil
	}

	// Admin route: enforce delegation superset (non-super_admin must hold all permissions granted by this team).
	if !pol.EnforceDelegationSuperset || in.ActorAccountID == "" || r.Accounts == nil {
		return true, "", nil
	}
	actorEval, err := r.evalAccountSnapshot(ctx, in.ActorAccountID, now)
	if err != nil {
		return false, "", err
	}
	if actorEval.IsSuperAdmin {
		return true, "", nil
	}
	allRoles, err := datastore.FindAll[roleDoc](ctx, st.Collection(rbacRoles), datastore.All(), datastore.WithPrimaryRead())
	if err != nil {
		return false, "", err
	}
	expanded := engine.ExpandRolePermissions(toRoleDefs(allRoles), pol.MaxRoleInheritanceDepth)
	for _, b := range activeBindings {
		if b.RoleName == SuperAdminRoleName {
			return false, "teams.role_bound_protected", nil
		}
		for _, perm := range expanded[b.RoleUUID] {
			if !engine.MatchAnyPermission(actorEval.EffectivePerms, perm) {
				return false, "teams.role_bound_protected", nil
			}
		}
	}
	return true, "", nil
}

// CountTeamBindings returns the count of RBAC team-role bindings referencing teamID (for teams.cleanup@1).
func (r *RBAC) CountTeamBindings(ctx context.Context, teamID string) (int64, error) {
	if strings.TrimSpace(teamID) == "" {
		return 0, nil
	}
	st, err := r.store()
	if err != nil {
		return 0, err
	}
	return st.Collection(rbacTeamBindings).Count(ctx, datastore.Or(
		datastore.Eq("teamId", teamID),
		datastore.Eq("scopeTeamId", teamID),
	))
}

// PurgeTeamBindings deletes orphan team-role bindings referencing a deleted team and invalidates caches.
func (r *RBAC) PurgeTeamBindings(ctx context.Context, teamID string) error {
	if strings.TrimSpace(teamID) == "" {
		return nil
	}
	st, err := r.store()
	if err != nil {
		return err
	}
	_, err = st.Collection(rbacTeamBindings).DeleteMany(ctx, datastore.Or(
		datastore.Eq("teamId", teamID),
		datastore.Eq("scopeTeamId", teamID),
	))
	if err == nil && r.Cache != nil {
		r.Cache.InvalidateAll()
	}
	return err
}

// SweepExpiredGrants purges expired direct role assignments and team-role bindings.
func (r *RBAC) SweepExpiredGrants(ctx context.Context, now int64) (int64, int64, error) {
	st, err := r.store()
	if err != nil {
		return 0, 0, err
	}
	expFilter := datastore.And(datastore.Gt("expiresAt", int64(0)), datastore.Lte("expiresAt", now))
	removedUsers, err := st.Collection(rbacAssignments).DeleteMany(ctx, expFilter)
	if err != nil {
		return 0, 0, err
	}
	removedTeams, err := st.Collection(rbacTeamBindings).DeleteMany(ctx, expFilter)
	if err != nil {
		return removedUsers, 0, err
	}
	if (removedUsers > 0 || removedTeams > 0) && r.Cache != nil {
		r.Cache.InvalidateAll()
	}
	return removedUsers, removedTeams, nil
}
