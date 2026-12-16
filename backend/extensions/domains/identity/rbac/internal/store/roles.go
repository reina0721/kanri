package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/engine"
)

func toRoleDefs(docs []roleDoc) []engine.RoleDef {
	defs := make([]engine.RoleDef, 0, len(docs))
	for _, d := range docs {
		rid := d.RoleID
		if rid == "" {
			rid = d.Name
		}
		defs = append(defs, engine.RoleDef{
			RoleID:        rid,
			Name:          d.Name,
			Permissions:   d.Permissions,
			ParentRoleIDs: d.ParentRoleIDs,
		})
	}
	return defs
}

func mapDAGErr(err error) error {
	if errors.Is(err, engine.ErrRoleCycle) {
		return api.ErrRoleCycle
	}
	if errors.Is(err, engine.ErrRoleDepth) {
		return api.ErrRoleDepth
	}
	return err
}

func (r *RBAC) CreateRole(ctx context.Context, rec api.RoleRecord) (api.RoleRecord, error) {
	st, err := r.store()
	if err != nil {
		return api.RoleRecord{}, err
	}
	if rec.Name == SuperAdminRoleName || rec.Name == DefaultUserRoleName {
		return api.RoleRecord{}, api.ErrBuiltinProtected
	}
	perms := rec.Permissions
	if perms == nil {
		perms = []string{}
	}
	parents := dedupeStrings(rec.ParentRoleIDs)
	if parents == nil {
		parents = []string{}
	}
	if len(parents) > 0 {
		allRoles, err := datastore.FindAll[roleDoc](ctx, st.Collection(rbacRoles), datastore.All(), datastore.WithPrimaryRead())
		if err != nil {
			return api.RoleRecord{}, err
		}
		for _, rd := range allRoles {
			if rd.Name == SuperAdminRoleName && slices.Contains(parents, rd.RoleID) {
				return api.RoleRecord{}, api.ErrBuiltinProtected
			}
		}
		if err := engine.ValidateRoleDAG(toRoleDefs(allRoles), rec.RoleID, parents, r.policy(ctx).MaxRoleInheritanceDepth); err != nil {
			return api.RoleRecord{}, mapDAGErr(err)
		}
	}
	doc := roleDoc{
		RoleID:        rec.RoleID,
		Name:          rec.Name,
		Category:      rec.Category,
		Color:         rec.Color,
		Description:   rec.Description,
		Permissions:   perms,
		ParentRoleIDs: parents,
		Creator:       rec.CreatorID,
		Editor:        rec.EditorID,
		Created:       rec.CreatedAt,
		Edited:        rec.EditedAt,
	}
	if err := st.Collection(rbacRoles).Insert(ctx, doc); err != nil {
		if errors.Is(err, datastore.ErrDuplicateKey) {
			return api.RoleRecord{}, api.ErrDuplicate
		}
		return api.RoleRecord{}, err
	}
	if r.Cache != nil {
		r.Cache.InvalidateAll()
	}
	rec.Permissions = perms
	rec.ParentRoleIDs = parents
	return rec, nil
}

func (r *RBAC) UpdateRole(ctx context.Context, in api.UpdateRoleInput) (api.RoleRecord, error) {
	st, err := r.store()
	if err != nil {
		return api.RoleRecord{}, err
	}
	var (
		updated          roleDoc
		oldName, newName string
		affectedAccounts []string
	)
	pol := r.policy(ctx)
	err = st.WithinTx(ctx, func(tx context.Context) error {
		col := st.Collection(rbacRoles)
		var existing roleDoc
		found, err := col.FindOne(tx, datastore.Eq("roleUuid", in.RoleID), &existing, datastore.WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if !found {
			return api.ErrAbsent
		}
		if existing.Name == SuperAdminRoleName {
			return api.ErrBuiltinProtected
		}
		oldName = existing.Name
		upd := datastore.NewUpdate().
			Set("lastEditorUuid", in.ActorID).
			Set("editDateTime", in.Now)
		if in.Name != nil {
			newName = strings.TrimSpace(*in.Name)
			if newName == "" || newName == SuperAdminRoleName {
				return api.ErrBuiltinProtected
			}
			if existing.Name == DefaultUserRoleName && newName != DefaultUserRoleName {
				return api.ErrBuiltinProtected
			}
			if existing.Name != DefaultUserRoleName && newName == DefaultUserRoleName {
				return api.ErrBuiltinProtected
			}
			upd = upd.Set("roleName", newName)
		}
		if in.Category != nil {
			upd = upd.Set("roleType", strings.TrimSpace(*in.Category))
		}
		if in.Color != nil {
			upd = upd.Set("roleColor", strings.TrimSpace(*in.Color))
		}
		if in.Description != nil {
			upd = upd.Set("roleDescription", strings.TrimSpace(*in.Description))
		}
		if in.HasParentRoleIDs {
			cleanParents := dedupeStrings(in.ParentRoleIDs)
			if cleanParents == nil {
				cleanParents = []string{}
			}
			allRoles, err := datastore.FindAll[roleDoc](tx, col, datastore.All(), datastore.WithPrimaryRead())
			if err != nil {
				return err
			}
			for _, rd := range allRoles {
				if rd.Name == SuperAdminRoleName && slices.Contains(cleanParents, rd.RoleID) {
					return api.ErrBuiltinProtected
				}
			}
			if err := engine.ValidateRoleDAG(toRoleDefs(allRoles), in.RoleID, cleanParents, pol.MaxRoleInheritanceDepth); err != nil {
				return mapDAGErr(err)
			}
			// Enforce delegation superset: non-super_admin cannot inherit permissions they do not hold.
			if pol.EnforceDelegationSuperset && !in.ActorIsSuperAdmin && in.ActorID != "" && len(cleanParents) > 0 {
				actorPerms, aErr := r.evalAccountSnapshot(tx, in.ActorID, in.Now)
				if aErr == nil && !actorPerms.IsSuperAdmin {
					expanded := engine.ExpandRolePermissions(toRoleDefs(allRoles), pol.MaxRoleInheritanceDepth)
					for _, pid := range cleanParents {
						for _, perm := range expanded[pid] {
							if !engine.MatchAnyPermission(actorPerms.EffectivePerms, perm) {
								return api.ErrDelegationSuperset
							}
						}
					}
				}
			}
			upd = upd.Set("parentRoleIds", cleanParents)
		}
		found, err = col.FindOneAndUpdate(tx, datastore.Eq("roleUuid", in.RoleID), upd, &updated, datastore.WithReturnAfter(true))
		if err != nil {
			if errors.Is(err, datastore.ErrDuplicateKey) {
				return api.ErrDuplicate
			}
			return err
		}
		if !found {
			return api.ErrAbsent
		}
		if newName != "" && newName != oldName {
			if assignDocs, findErr := datastore.FindAll[roleAssignmentDoc](tx, st.Collection(rbacAssignments), datastore.Eq("roleUuid", in.RoleID), datastore.WithPrimaryRead(), datastore.WithProjection("accountId")); findErr == nil {
				seen := make(map[string]struct{}, len(assignDocs))
				for _, a := range assignDocs {
					if a.AccountID != "" {
						if _, dup := seen[a.AccountID]; !dup {
							seen[a.AccountID] = struct{}{}
							affectedAccounts = append(affectedAccounts, a.AccountID)
						}
					}
				}
			}
			if _, err := st.Collection(rbacAssignments).UpdateMany(
				tx,
				datastore.Eq("roleUuid", in.RoleID),
				datastore.NewUpdate().Set("roleName", newName).Set("editDateTime", in.Now),
			); err != nil {
				return err
			}
			if _, err := st.Collection(rbacTeamBindings).UpdateMany(
				tx,
				datastore.Eq("roleUuid", in.RoleID),
				datastore.NewUpdate().Set("roleName", newName).Set("updatedAt", in.Now),
			); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return api.RoleRecord{}, err
	}
	// Sync user_auths.roles mirror on role rename so admin user listing & role filter stay consistent.
	if r.Grants != nil && r.Accounts != nil && newName != "" && newName != oldName {
		for _, aid := range affectedAccounts {
			summary, found, lookupErr := r.Accounts.ByAccountID(hotcache.WithFreshReads(ctx), aid)
			if lookupErr != nil || !found || !slices.Contains(summary.Roles, oldName) {
				continue
			}
			nextRoles := make([]string, 0, len(summary.Roles))
			for _, rn := range summary.Roles {
				if rn == oldName {
					nextRoles = append(nextRoles, newName)
				} else {
					nextRoles = append(nextRoles, rn)
				}
			}
			nextRoles = dedupeStrings(nextRoles)
			_ = r.Grants.SetRoles(ctx, aid, nextRoles, in.Now)
		}
	}
	if r.RoleHooks != nil && newName != "" && newName != oldName {
		for _, hook := range r.RoleHooks.Snapshot() {
			if hook.OnRoleRenamed != nil {
				_ = hook.OnRoleRenamed(ctx, oldName, newName, in.Now)
			}
		}
	}
	if r.Cache != nil {
		r.Cache.InvalidateAll()
	}
	return toRoleRecord(updated), nil
}

func (r *RBAC) DeleteRole(ctx context.Context, roleID string) error {
	st, err := r.store()
	if err != nil {
		return err
	}
	var (
		deletedRoleName  string
		affectedAccounts []string
	)
	err = st.WithinTx(ctx, func(tx context.Context) error {
		col := st.Collection(rbacRoles)
		var existing roleDoc
		found, err := col.FindOne(tx, datastore.Eq("roleUuid", roleID), &existing, datastore.WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if !found {
			return api.ErrAbsent
		}
		if existing.Name == SuperAdminRoleName || existing.Name == DefaultUserRoleName {
			return api.ErrBuiltinProtected
		}
		// Prevent deleting a role that is still inherited by child roles.
		allRoles, err := datastore.FindAll[roleDoc](tx, col, datastore.All(), datastore.WithPrimaryRead())
		if err != nil {
			return err
		}
		for _, other := range allRoles {
			if other.RoleID != roleID && slices.Contains(other.ParentRoleIDs, roleID) {
				return api.ErrRoleInherited
			}
		}
		deletedRoleName = existing.Name
		if assignDocs, findErr := datastore.FindAll[roleAssignmentDoc](tx, st.Collection(rbacAssignments), datastore.Eq("roleUuid", roleID), datastore.WithPrimaryRead(), datastore.WithProjection("accountId")); findErr == nil {
			seen := make(map[string]struct{}, len(assignDocs))
			for _, a := range assignDocs {
				if a.AccountID != "" {
					if _, dup := seen[a.AccountID]; !dup {
						seen[a.AccountID] = struct{}{}
						affectedAccounts = append(affectedAccounts, a.AccountID)
					}
				}
			}
		}
		deleted, err := col.DeleteOne(tx, datastore.Eq("roleUuid", roleID))
		if err != nil {
			return err
		}
		if deleted == 0 {
			return api.ErrAbsent
		}
		if _, err := st.Collection(rbacAssignments).DeleteMany(tx, datastore.Eq("roleUuid", roleID)); err != nil {
			return err
		}
		_, err = st.Collection(rbacTeamBindings).DeleteMany(tx, datastore.Eq("roleUuid", roleID))
		return err
	})
	if err != nil {
		return err
	}
	// Best-effort scrub of the deleted role name from user-auths.roles so accounts
	// left with zero assignments cannot inherit permissions if a same-named role is created later.
	if r.Grants != nil && r.Accounts != nil && deletedRoleName != "" {
		now := time.Now().UTC().UnixMilli()
		for _, aid := range affectedAccounts {
			summary, found, lookupErr := r.Accounts.ByAccountID(hotcache.WithFreshReads(ctx), aid)
			if lookupErr != nil || !found || !slices.Contains(summary.Roles, deletedRoleName) {
				continue
			}
			nextRoles := make([]string, 0, len(summary.Roles))
			for _, rn := range summary.Roles {
				if rn != deletedRoleName {
					nextRoles = append(nextRoles, rn)
				}
			}
			if !slices.Contains(nextRoles, implicitBaseRoleName) {
				nextRoles = append(nextRoles, implicitBaseRoleName)
			}
			_ = r.Grants.SetRoles(ctx, aid, nextRoles, now)
		}
	}
	if r.RoleHooks != nil && deletedRoleName != "" {
		now := clock.Now(r.Clock).UnixMilli()
		for _, hook := range r.RoleHooks.Snapshot() {
			if hook.OnRoleDeleted != nil {
				_ = hook.OnRoleDeleted(ctx, deletedRoleName, now)
			}
		}
	}
	if r.Cache != nil {
		r.Cache.InvalidateAll()
	}
	return nil
}

// InspectRoleImpact summarizes direct user grants, team bindings, inheriting child roles,
// and cross-domain references (such as resource ACL rules) for an RBAC role prior to deletion.
func (r *RBAC) InspectRoleImpact(ctx context.Context, roleID string) (api.RoleImpactRecord, error) {
	roleID = strings.TrimSpace(roleID)
	if roleID == "" {
		return api.RoleImpactRecord{}, api.ErrAbsent
	}
	st, err := r.store()
	if err != nil {
		return api.RoleImpactRecord{}, err
	}
	var role roleDoc
	found, err := st.Collection(rbacRoles).FindOne(ctx, datastore.Eq("roleUuid", roleID), &role, datastore.WithOnePrimaryRead())
	if err != nil {
		return api.RoleImpactRecord{}, err
	}
	if !found {
		return api.RoleImpactRecord{}, api.ErrAbsent
	}
	assignedUsers, err := st.Collection(rbacAssignments).Count(ctx, datastore.Eq("roleUuid", roleID))
	if err != nil {
		return api.RoleImpactRecord{}, err
	}
	teamBindings, err := st.Collection(rbacTeamBindings).Count(ctx, datastore.Eq("roleUuid", roleID))
	if err != nil {
		return api.RoleImpactRecord{}, err
	}
	allRoles, err := datastore.FindAll[roleDoc](ctx, st.Collection(rbacRoles), datastore.All(), datastore.WithPrimaryRead())
	if err != nil {
		return api.RoleImpactRecord{}, err
	}
	childRoles := make([]string, 0)
	for _, other := range allRoles {
		if other.RoleID != roleID && slices.Contains(other.ParentRoleIDs, roleID) {
			childRoles = append(childRoles, other.Name)
		}
	}
	slices.Sort(childRoles)
	impacts := make([]api.RoleDomainImpact, 0)
	if r.RoleHooks != nil {
		for _, hook := range r.RoleHooks.Snapshot() {
			if hook.InspectImpact == nil {
				continue
			}
			imp, hErr := hook.InspectImpact(ctx, role.Name)
			if hErr != nil {
				return api.RoleImpactRecord{}, hErr
			}
			impacts = append(impacts, api.RoleDomainImpact{
				Domain: imp.Domain,
				Counts: imp.Counts,
				Blocks: imp.Blocks,
			})
		}
	}
	return api.RoleImpactRecord{
		RoleID:        role.RoleID,
		RoleName:      role.Name,
		AssignedUsers: assignedUsers,
		TeamBindings:  teamBindings,
		ChildRoles:    childRoles,
		DomainImpacts: impacts,
	}, nil
}

func (r *RBAC) SetRolePermissions(ctx context.Context, roleID, actorID string, codes []string, now int64) (api.RoleRecord, error) {
	st, err := r.store()
	if err != nil {
		return api.RoleRecord{}, err
	}
	if codes == nil {
		codes = []string{}
	}
	pol := r.policy(ctx)
	var updated roleDoc
	err = st.WithinTx(ctx, func(tx context.Context) error {
		col := st.Collection(rbacRoles)
		var existing roleDoc
		found, err := col.FindOne(tx, datastore.Eq("roleUuid", roleID), &existing, datastore.WithOnePrimaryRead())
		if err != nil {
			return err
		}
		if !found {
			return api.ErrAbsent
		}
		if existing.Name == SuperAdminRoleName {
			return api.ErrBuiltinProtected
		}
		// Enforce delegation superset: non-super_admin cannot add permissions they themselves do not hold.
		if pol.EnforceDelegationSuperset && actorID != "" && r.Accounts != nil {
			if _, actorFound, lookupErr := r.Accounts.ByAccountID(tx, actorID); lookupErr == nil && actorFound {
				if actorEval, aErr := r.evalAccountSnapshot(tx, actorID, now); aErr == nil && !actorEval.IsSuperAdmin {
					for _, c := range codes {
						if slices.Contains(existing.Permissions, c) {
							continue
						}
						if !engine.MatchAnyPermission(actorEval.EffectivePerms, c) {
							return api.ErrDelegationSuperset
						}
					}
				}
			}
		}
		if err := lockPermissionCodes(tx, st.Collection(rbacPaths), codes); err != nil {
			return err
		}
		upd := datastore.NewUpdate().
			Set("apiPathPermissions", codes).
			Set("lastEditorUuid", actorID).
			Set("editDateTime", now)
		found, err = col.FindOneAndUpdate(
			tx,
			datastore.Eq("roleUuid", roleID),
			upd,
			&updated,
			datastore.WithReturnAfter(true),
		)
		if err != nil {
			return err
		}
		if !found {
			return api.ErrAbsent
		}
		return nil
	})
	if err == nil && r.Cache != nil {
		r.Cache.InvalidateAll()
	}
	return toRoleRecord(updated), err
}
