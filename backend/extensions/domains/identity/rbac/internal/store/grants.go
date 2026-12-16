package store

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/engine"
)

const implicitBaseRoleName = DefaultUserRoleName

func fetchRolesAllowingImplicitBase(ctx context.Context, col datastore.Collection, roleNames []string) ([]roleDoc, error) {
	if len(roleNames) == 0 {
		return nil, nil
	}
	unique := dedupeStrings(roleNames)
	filter := datastore.In("roleName", unique...)
	docs, err := datastore.FindAll[roleDoc](ctx, col, filter, datastore.WithPrimaryRead())
	if err != nil {
		return nil, err
	}
	found := make(map[string]struct{}, len(docs))
	for _, d := range docs {
		found[d.Name] = struct{}{}
	}
	for _, name := range unique {
		if _, ok := found[name]; ok {
			continue
		}
		// Tolerate unseeded "user" in minimal unit-test stores while still rejecting any unknown role.
		if name == implicitBaseRoleName {
			continue
		}
		return nil, api.ErrRBACReference
	}
	return docs, nil
}

func lockAndFetchRolesAllowingImplicitBase(ctx context.Context, col datastore.Collection, roleNames []string) ([]roleDoc, error) {
	if len(roleNames) == 0 {
		return nil, nil
	}
	unique := dedupeStrings(roleNames)
	filter := datastore.In("roleName", unique...)
	if err := col.LockForUpdate(ctx, filter); err != nil {
		return nil, err
	}
	return fetchRolesAllowingImplicitBase(ctx, col, unique)
}

func lockPermissionCodes(ctx context.Context, col datastore.Collection, codes []string) error {
	if len(codes) == 0 {
		return nil
	}
	unique := dedupeStrings(codes)
	filter := datastore.In("apiPath", unique...)
	if err := col.LockForUpdate(ctx, filter); err != nil {
		return err
	}
	cnt, err := col.Count(ctx, filter)
	if err != nil {
		return err
	}
	if cnt != int64(len(unique)) {
		return api.ErrRBACReference
	}
	return nil
}

func lockAndFetchRoles(ctx context.Context, col datastore.Collection, roleNames []string) ([]roleDoc, error) {
	if len(roleNames) == 0 {
		return nil, nil
	}
	unique := dedupeStrings(roleNames)
	filter := datastore.In("roleName", unique...)
	if err := col.LockForUpdate(ctx, filter); err != nil {
		return nil, err
	}
	docs, err := datastore.FindAll[roleDoc](ctx, col, filter, datastore.WithPrimaryRead())
	if err != nil {
		return nil, err
	}
	if len(docs) != len(unique) {
		return nil, api.ErrRBACReference
	}
	return docs, nil
}

func replaceRoleAssignments(ctx context.Context, st datastore.Store, accountID string, roles []roleDoc, metaByName map[string]api.UserRoleAssignmentInput, grantedBy string, now int64) ([]roleAssignmentDoc, error) {
	assignCol := st.Collection(rbacAssignments)
	prev, err := datastore.FindAll[roleAssignmentDoc](ctx, assignCol, datastore.Eq("accountId", accountID), datastore.WithPrimaryRead())
	if err != nil {
		return nil, err
	}
	if _, err := assignCol.DeleteMany(ctx, datastore.Eq("accountId", accountID)); err != nil {
		return nil, err
	}
	if len(roles) > 0 {
		batch := make([]any, 0, len(roles))
		for _, role := range roles {
			doc := roleAssignmentDoc{
				AccountID: accountID,
				RoleUUID:  role.RoleID,
				RoleName:  role.Name,
				ScopeKind: engine.ScopeGlobal,
				GrantedBy: grantedBy,
				UpdatedAt: now,
			}
			if m, ok := metaByName[role.Name]; ok {
				sk := engine.NormalizeScopeKind(m.ScopeKind)
				if sk == "" {
					sk = engine.ScopeGlobal
				}
				doc.ScopeKind = sk
				doc.ScopeTeamID = strings.TrimSpace(m.ScopeTeamID)
				doc.ExpiresAt = m.ExpiresAt
				doc.Note = strings.TrimSpace(m.Note)
			}
			batch = append(batch, doc)
		}
		if err := datastore.InsertBatch(ctx, st, rbacAssignments, batch); err != nil {
			return prev, err
		}
	}
	return prev, nil
}

func restoreRoleAssignments(ctx context.Context, st datastore.Store, accountID string, prev []roleAssignmentDoc) {
	_ = st.WithinTx(ctx, func(tx context.Context) error {
		assignCol := st.Collection(rbacAssignments)
		if _, err := assignCol.DeleteMany(tx, datastore.Eq("accountId", accountID)); err != nil {
			return err
		}
		if len(prev) == 0 {
			return nil
		}
		batch := make([]any, len(prev))
		for i := range prev {
			batch[i] = prev[i]
		}
		return datastore.InsertBatch(tx, st, rbacAssignments, batch)
	})
}

func (r *RBAC) setUserRolesInternal(ctx context.Context, uid int64, roles []string, metaByName map[string]api.UserRoleAssignmentInput, grantedBy string, now int64) error {
	if r.Accounts == nil {
		return errors.New("account directory unavailable")
	}
	st, err := r.store()
	if err != nil {
		return err
	}
	summary, found, err := r.Accounts.ByUID(ctx, uid)
	if err != nil {
		return err
	}
	if !found {
		return api.ErrAbsent
	}
	uniqueRoles := dedupeStrings(roles)
	if len(uniqueRoles) == 0 {
		uniqueRoles = []string{implicitBaseRoleName}
	}
	accountRoles := append([]string(nil), uniqueRoles...)

	applyLocal := func(tx context.Context) ([]roleAssignmentDoc, error) {
		roleDocs, err := lockAndFetchRolesAllowingImplicitBase(tx, st.Collection(rbacRoles), uniqueRoles)
		if err != nil {
			return nil, err
		}
		return replaceRoleAssignments(tx, st, summary.AccountID, roleDocs, metaByName, grantedBy, now)
	}

	if r.Router != nil && r.Grants != nil {
		txErr := r.Router.WithinCoLocatedTx(ctx, []string{OwnerID, accountsOwnerID}, func(tx context.Context) error {
			if _, err := applyLocal(tx); err != nil {
				return err
			}
			return accountError(r.Grants.SetRoles(tx, summary.AccountID, accountRoles, now))
		})
		if txErr == nil {
			if r.Cache != nil {
				r.Cache.InvalidateAccount(summary.AccountID)
			}
			return nil
		}
		if !errors.Is(txErr, datastore.ErrCrossStoreTx) {
			return txErr
		}
	}

	// Split-store Saga (or no external RoleWriter): commit RBAC assignments locally first,
	// then synchronize accounts.roles with compensating rollback if sync fails.
	var prevAssignments []roleAssignmentDoc
	if err := st.WithinTx(ctx, func(tx context.Context) error {
		var localErr error
		prevAssignments, localErr = applyLocal(tx)
		return localErr
	}); err != nil {
		return err
	}
	if r.Grants != nil {
		if err := accountError(r.Grants.SetRoles(ctx, summary.AccountID, accountRoles, now)); err != nil {
			restoreRoleAssignments(ctx, st, summary.AccountID, prevAssignments)
			if r.Cache != nil {
				r.Cache.InvalidateAccount(summary.AccountID)
			}
			return err
		}
	}
	if r.Cache != nil {
		r.Cache.InvalidateAccount(summary.AccountID)
	}
	return nil
}

func (r *RBAC) SetUserRoles(ctx context.Context, uid int64, roles []string, now int64) error {
	return r.setUserRolesInternal(ctx, uid, roles, nil, "", now)
}

// SetUserRolesGuarded enforces privilege-escalation, self-demotion, last-super_admin,
// delegation superset, scope validation, and SoD invariants before committing assignments.
func (r *RBAC) SetUserRolesGuarded(ctx context.Context, in api.SetUserRolesGuardedInput) error {
	if r.Accounts == nil {
		return errors.New("account directory unavailable")
	}
	st, err := r.store()
	if err != nil {
		return err
	}
	summary, found, err := r.Accounts.ByUID(ctx, in.TargetUID)
	if err != nil {
		return err
	}
	if !found {
		return api.ErrAbsent
	}
	curRoles, err := resolveEffectiveRoleNames(ctx, st, summary.AccountID, summary.Roles)
	if err != nil {
		return err
	}

	metaByName := make(map[string]api.UserRoleAssignmentInput, len(in.Assignments))
	requested := append([]string(nil), in.Roles...)
	for _, a := range in.Assignments {
		rn := strings.TrimSpace(a.RoleName)
		if rn == "" {
			continue
		}
		sk := engine.NormalizeScopeKind(a.ScopeKind)
		if sk == "" {
			return api.ErrInvalidScope
		}
		if sk == engine.ScopeTeam && strings.TrimSpace(a.ScopeTeamID) == "" {
			return api.ErrInvalidScope
		}
		if sk == engine.ScopeTeam && r.Teams != nil {
			if sums, tErr := r.Teams.BatchTeamSummaries(ctx, []string{strings.TrimSpace(a.ScopeTeamID)}); tErr == nil {
				if _, ok := sums[strings.TrimSpace(a.ScopeTeamID)]; !ok {
					return api.ErrTeamNotFound
				}
			}
		}
		a.RoleName = rn
		a.ScopeKind = sk
		metaByName[rn] = a
		if !slices.Contains(requested, rn) {
			requested = append(requested, rn)
		}
	}

	nextRoles := dedupeStrings(requested)
	if len(nextRoles) == 0 {
		nextRoles = []string{implicitBaseRoleName}
	}
	hadSuperAdmin := slices.Contains(curRoles, SuperAdminRoleName)
	willHaveSuperAdmin := slices.Contains(nextRoles, SuperAdminRoleName)
	if !in.ActorIsSuperAdmin && (hadSuperAdmin || willHaveSuperAdmin) {
		return api.ErrRoleEscalation
	}
	if hadSuperAdmin && !willHaveSuperAdmin {
		if (in.ActorAccountID != "" && summary.AccountID == in.ActorAccountID) || (in.ActorUID > 0 && in.TargetUID == in.ActorUID) {
			return api.ErrCannotDemoteSelf
		}
		saAssignments, err := datastore.FindAll[roleAssignmentDoc](
			ctx,
			st.Collection(rbacAssignments),
			datastore.Eq("roleName", SuperAdminRoleName),
			datastore.WithPrimaryRead(),
		)
		if err != nil {
			return err
		}
		superAdmins := make(map[string]struct{}, len(saAssignments)+2)
		for _, a := range saAssignments {
			if a.AccountID != "" {
				superAdmins[a.AccountID] = struct{}{}
			}
		}
		superAdmins[summary.AccountID] = struct{}{}
		if in.ActorAccountID != "" && in.ActorIsSuperAdmin {
			superAdmins[in.ActorAccountID] = struct{}{}
		}
		if len(superAdmins) <= 1 {
			return api.ErrLastSuperAdmin
		}
	}

	pol := r.policy(ctx)
	// Delegation superset check: non-super_admin cannot grant roles carrying permissions they do not possess.
	if pol.EnforceDelegationSuperset && !in.ActorIsSuperAdmin && in.ActorAccountID != "" {
		actorEval, aErr := r.evalAccountSnapshot(ctx, in.ActorAccountID, in.Now)
		if aErr == nil && !actorEval.IsSuperAdmin {
			allRoles, rErr := datastore.FindAll[roleDoc](ctx, st.Collection(rbacRoles), datastore.All(), datastore.WithPrimaryRead())
			if rErr == nil {
				expanded := engine.ExpandRolePermissions(toRoleDefs(allRoles), pol.MaxRoleInheritanceDepth)
				byName := make(map[string]roleDoc, len(allRoles))
				for _, rd := range allRoles {
					byName[rd.Name] = rd
				}
				for _, rn := range nextRoles {
					if slices.Contains(curRoles, rn) {
						continue
					}
					if rd, ok := byName[rn]; ok {
						for _, perm := range expanded[rd.RoleID] {
							if !engine.MatchAnyPermission(actorEval.EffectivePerms, perm) {
								return api.ErrDelegationSuperset
							}
						}
					}
				}
			}
		}
	}

	// Separation of Duties (SoD) enforcement when mode == "block".
	if pol.SoDEnforcementMode == "block" && len(pol.MutuallyExclusiveRolePairs) > 0 {
		combined := append([]string(nil), nextRoles...)
		if ev, eErr := r.evalAccountSnapshot(ctx, summary.AccountID, in.Now); eErr == nil {
			for _, ir := range ev.InheritedTeamRoles {
				if !slices.Contains(combined, ir.RoleName) {
					combined = append(combined, ir.RoleName)
				}
			}
		}
		if len(engine.CheckSoDConflicts(combined, pol.MutuallyExclusiveRolePairs)) > 0 {
			return api.ErrSoDConflict
		}
	}

	return r.setUserRolesInternal(ctx, in.TargetUID, nextRoles, metaByName, in.ActorAccountID, in.Now)
}

func (r *RBAC) GetUserRoles(ctx context.Context, uid int64) (api.UserRolesRecord, error) {
	if r.Accounts == nil {
		return api.UserRolesRecord{}, errors.New("account directory unavailable")
	}
	st, err := r.store()
	if err != nil {
		return api.UserRolesRecord{}, err
	}
	summary, found, err := r.Accounts.ByUID(ctx, uid)
	if err != nil {
		return api.UserRolesRecord{}, err
	}
	if !found {
		return api.UserRolesRecord{}, api.ErrAbsent
	}
	assignDocs, err := datastore.FindAll[roleAssignmentDoc](
		ctx,
		st.Collection(rbacAssignments),
		datastore.Eq("accountId", summary.AccountID),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return api.UserRolesRecord{}, err
	}
	roleNames := make([]string, 0, len(assignDocs))
	assignments := make([]api.UserRoleAssignmentRecord, 0, len(assignDocs))
	for _, a := range assignDocs {
		if a.RoleName != "" {
			roleNames = append(roleNames, a.RoleName)
		}
		sk := engine.NormalizeScopeKind(a.ScopeKind)
		if sk == "" {
			sk = engine.ScopeGlobal
		}
		assignments = append(assignments, api.UserRoleAssignmentRecord{
			AccountID:   a.AccountID,
			RoleID:      a.RoleUUID,
			RoleName:    a.RoleName,
			ScopeKind:   sk,
			ScopeTeamID: a.ScopeTeamID,
			ExpiresAt:   a.ExpiresAt,
			Note:        a.Note,
			GrantedBy:   a.GrantedBy,
			UpdatedAt:   a.UpdatedAt,
		})
	}
	if len(roleNames) == 0 {
		roleNames = append([]string{}, summary.Roles...)
	}

	evalOut, _, _, err := runEngineForAccount(ctx, st, r.Accounts, r.Teams, r.policy(ctx), summary.AccountID, r.nowMillis())
	if err != nil {
		return api.UserRolesRecord{}, err
	}
	inheritedRoles := make([]string, 0, len(evalOut.InheritedTeamRoles))
	for _, tr := range evalOut.InheritedTeamRoles {
		if !slices.Contains(inheritedRoles, tr.RoleName) {
			inheritedRoles = append(inheritedRoles, tr.RoleName)
		}
	}

	out := api.UserRolesRecord{
		AccountID:      summary.AccountID,
		UID:            summary.UID,
		Email:          summary.Email,
		RoleNames:      roleNames,
		InheritedRoles: inheritedRoles,
		EffectiveRoles: evalOut.EffectiveRoleNames,
		Assignments:    assignments,
		Roles:          []api.RoleRecord{},
	}
	if len(evalOut.EffectiveRoleNames) == 0 {
		return out, nil
	}
	docs, err := datastore.FindAll[roleDoc](ctx, st.Collection(rbacRoles), datastore.In("roleName", evalOut.EffectiveRoleNames...), datastore.WithPrimaryRead())
	if err != nil {
		return api.UserRolesRecord{}, err
	}
	for _, d := range docs {
		out.Roles = append(out.Roles, toRoleRecord(d))
	}
	return out, nil
}

func (r *RBAC) GetAccountEffectivePermissions(ctx context.Context, accountID string) (api.EffectivePermissionsRecord, error) {
	if r.Accounts == nil {
		return api.EffectivePermissionsRecord{}, errors.New("account directory unavailable")
	}
	st, err := r.store()
	if err != nil {
		return api.EffectivePermissionsRecord{}, err
	}
	summary, found, err := r.Accounts.ByAccountID(ctx, accountID)
	if err != nil {
		return api.EffectivePermissionsRecord{}, err
	}
	if !found {
		return api.EffectivePermissionsRecord{}, api.ErrAbsent
	}
	evalOut, _, _, err := runEngineForAccount(ctx, st, r.Accounts, r.Teams, r.policy(ctx), summary.AccountID, r.nowMillis())
	if err != nil {
		return api.EffectivePermissionsRecord{}, err
	}
	return api.EffectivePermissionsRecord{
		AccountID:    summary.AccountID,
		RoleNames:    evalOut.EffectiveRoleNames,
		Permissions:  evalOut.EffectivePerms,
		IsSuperAdmin: evalOut.IsSuperAdmin,
	}, nil
}

func (r *RBAC) evalAccountSnapshot(ctx context.Context, accountID string, now int64) (engine.EvalOutput, error) {
	st, err := r.store()
	if err != nil {
		return engine.EvalOutput{}, err
	}
	out, _, _, err := runEngineForAccount(ctx, st, r.Accounts, r.Teams, r.policy(ctx), accountID, now)
	return out, err
}

func resolveEffectiveRoleNames(ctx context.Context, st datastore.Store, accountID string, fallback []string) ([]string, error) {
	names, err := assignedRoleNames(ctx, st, accountID)
	if err != nil || names != nil {
		return names, err
	}
	return append([]string{}, fallback...), nil
}

func assignedRoleNames(ctx context.Context, st datastore.Store, accountID string) ([]string, error) {
	assignments, err := datastore.FindAll[roleAssignmentDoc](
		ctx,
		st.Collection(rbacAssignments),
		datastore.Eq("accountId", accountID),
		datastore.WithPrimaryRead(),
	)
	if err != nil || len(assignments) == 0 {
		return nil, err
	}
	names := make([]string, 0, len(assignments))
	for _, a := range assignments {
		if a.RoleName != "" {
			names = append(names, a.RoleName)
		}
	}
	return names, nil
}

// ValidateRoles verifies every requested role name exists in rbac-roles and prevents non-super_admin
// callers from assigning super_admin. Returns normalized role names and a stable error code
// ("privilege_escalation" | "role_not_found") for zero-import cross-leaf SPI consumption.
func (r *RBAC) ValidateRoles(ctx context.Context, roleNames []string, allowSuperAdmin bool) ([]string, string, error) {
	cleaned := make([]string, 0, len(roleNames))
	for _, raw := range roleNames {
		if rn := strings.TrimSpace(raw); rn != "" {
			cleaned = append(cleaned, rn)
		}
	}
	unique := dedupeStrings(cleaned)
	if len(unique) == 0 {
		unique = []string{implicitBaseRoleName}
	}
	if !allowSuperAdmin && slices.Contains(unique, SuperAdminRoleName) {
		return nil, "privilege_escalation", api.ErrBuiltinProtected
	}
	st, err := r.store()
	if err != nil {
		return nil, "", err
	}
	if _, err := fetchRolesAllowingImplicitBase(ctx, st.Collection(rbacRoles), unique); err != nil {
		if errors.Is(err, api.ErrRBACReference) {
			return nil, "role_not_found", err
		}
		return nil, "", err
	}
	return unique, "", nil
}

// AssignInitialRoles writes initial rbac_role_assignments rows for a newly provisioned account
// and invalidates any cached permissions for that account.
func (r *RBAC) AssignInitialRoles(ctx context.Context, accountID string, roleNames []string, now int64) error {
	if accountID == "" {
		return nil
	}
	st, err := r.store()
	if err != nil {
		return err
	}
	unique := dedupeStrings(roleNames)
	if len(unique) == 0 {
		unique = []string{implicitBaseRoleName}
	}
	err = st.WithinTx(ctx, func(tx context.Context) error {
		roleDocs, err := lockAndFetchRolesAllowingImplicitBase(tx, st.Collection(rbacRoles), unique)
		if err != nil {
			return err
		}
		_, err = replaceRoleAssignments(tx, st, accountID, roleDocs, nil, "", now)
		return err
	})
	if err == nil && r.Cache != nil {
		r.Cache.InvalidateAccount(accountID)
	}
	return err
}

// CleanupAccount deletes all RBAC role assignments for an anonymized or purged account
// and invalidates its cached permission set locally and across replicas.
func (r *RBAC) CleanupAccount(ctx context.Context, accountID string) error {
	if accountID == "" {
		return nil
	}
	st, err := r.store()
	if err != nil {
		return err
	}
	if _, err := st.Collection(rbacAssignments).DeleteMany(ctx, datastore.Eq("accountId", accountID)); err != nil {
		return err
	}
	if r.Cache != nil {
		r.Cache.InvalidateAccount(accountID)
	}
	return nil
}

// AccountIDsWithPermission returns up to limit deduplicated, sorted account IDs holding a role
// (directly, via team-role bindings, or via role DAG inheritance) that satisfies permission.
func (r *RBAC) AccountIDsWithPermission(ctx context.Context, permission string, limit int) ([]string, error) {
	perm := strings.TrimSpace(permission)
	if perm == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	st, err := r.store()
	if err != nil {
		return nil, err
	}
	now := r.nowMillis()
	pol := r.policy(ctx)
	roles, err := datastore.FindAll[roleDoc](ctx, st.Collection(rbacRoles), datastore.All())
	if err != nil {
		return nil, err
	}
	expanded := engine.ExpandRolePermissions(toRoleDefs(roles), pol.MaxRoleInheritanceDepth)
	matchingRoleNames := make([]string, 0, len(roles))
	matchingRoleIDs := make([]string, 0, len(roles))
	hasSuperAdmin := false
	for _, role := range roles {
		if role.Name == SuperAdminRoleName {
			hasSuperAdmin = true
			matchingRoleNames = append(matchingRoleNames, role.Name)
			matchingRoleIDs = append(matchingRoleIDs, role.RoleID)
			continue
		}
		if engine.MatchAnyPermission(expanded[role.RoleID], perm) {
			matchingRoleNames = append(matchingRoleNames, role.Name)
			matchingRoleIDs = append(matchingRoleIDs, role.RoleID)
		}
	}
	if !hasSuperAdmin {
		matchingRoleNames = append(matchingRoleNames, SuperAdminRoleName)
	}
	matchingRoleNames = dedupeStrings(matchingRoleNames)
	matchingRoleIDs = dedupeStrings(matchingRoleIDs)
	if len(matchingRoleNames) == 0 {
		return nil, nil
	}

	seen := make(map[string]struct{}, limit)
	out := make([]string, 0, limit)
	addAccount := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, dup := seen[id]; dup {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}

	assignments, err := datastore.FindAll[roleAssignmentDoc](
		ctx,
		st.Collection(rbacAssignments),
		datastore.In("roleName", matchingRoleNames...),
	)
	if err != nil {
		return nil, err
	}
	for _, a := range assignments {
		if a.ExpiresAt != nil && *a.ExpiresAt > 0 && *a.ExpiresAt <= now {
			continue
		}
		addAccount(a.AccountID)
	}

	// Include active team-to-role bindings when Teams org reader is wired.
	if r.Teams != nil && len(matchingRoleIDs) > 0 {
		if orgReader, ok := r.Teams.(teamsOrgContextReader); ok {
			bindings, bErr := datastore.FindAll[teamRoleBindingDoc](
				ctx,
				st.Collection(rbacTeamBindings),
				datastore.In("roleUuid", matchingRoleIDs...),
			)
			if bErr == nil {
				for _, b := range bindings {
					if b.ExpiresAt != nil && *b.ExpiresAt > 0 && *b.ExpiresAt <= now {
						continue
					}
					memberIDs, mErr := orgReader.ListTeamMemberAccountIDsByRoles(ctx, b.TeamID, b.IncludeSubteams, b.MemberRoles)
					if mErr != nil {
						continue
					}
					for _, mid := range memberIDs {
						addAccount(mid)
					}
				}
			}
		}
	}

	slices.Sort(out)
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
