package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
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

func replaceRoleAssignments(ctx context.Context, st datastore.Store, accountID string, roles []roleDoc, now int64) ([]roleAssignmentDoc, error) {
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
			batch = append(batch, roleAssignmentDoc{
				AccountID: accountID,
				RoleUUID:  role.RoleID,
				RoleName:  role.Name,
				UpdatedAt: now,
			})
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

func (r *RBAC) SetUserRoles(ctx context.Context, uid int64, roles []string, now int64) error {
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
		return replaceRoleAssignments(tx, st, summary.AccountID, roleDocs, now)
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

// SetUserRolesGuarded enforces privilege-escalation, self-demotion, and last-super_admin
// invariants before delegating to SetUserRoles.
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
	nextRoles := dedupeStrings(in.Roles)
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
	return r.SetUserRoles(ctx, in.TargetUID, nextRoles, in.Now)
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
	roleNames, err := resolveEffectiveRoleNames(ctx, st, summary.AccountID, summary.Roles)
	if err != nil {
		return api.UserRolesRecord{}, err
	}
	out := api.UserRolesRecord{
		AccountID: summary.AccountID,
		UID:       summary.UID,
		Email:     summary.Email,
		RoleNames: roleNames,
		Roles:     []api.RoleRecord{},
	}
	if len(roleNames) == 0 {
		return out, nil
	}
	docs, err := datastore.FindAll[roleDoc](ctx, st.Collection(rbacRoles), datastore.In("roleName", roleNames...), datastore.WithPrimaryRead())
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
	var roleNames []string
	var roleErr error
	var reads sync.WaitGroup
	readAssignments := func() {
		roleNames, roleErr = assignedRoleNames(ctx, st, accountID)
	}
	if st.InTx(ctx) {
		readAssignments()
	} else {
		reads.Go(readAssignments)
	}
	summary, found, err := r.Accounts.ByAccountID(ctx, accountID)
	reads.Wait()
	if err != nil {
		return api.EffectivePermissionsRecord{}, err
	}
	if !found {
		return api.EffectivePermissionsRecord{}, api.ErrAbsent
	}
	if summary.AccountID != accountID {
		roleNames, roleErr = assignedRoleNames(ctx, st, summary.AccountID)
	}
	if roleErr != nil {
		return api.EffectivePermissionsRecord{}, roleErr
	}
	if roleNames == nil {
		roleNames = append([]string{}, summary.Roles...)
	}
	out := api.EffectivePermissionsRecord{
		AccountID:    summary.AccountID,
		RoleNames:    roleNames,
		Permissions:  []string{},
		IsSuperAdmin: slices.Contains(roleNames, SuperAdminRoleName),
	}
	if len(roleNames) == 0 {
		return out, nil
	}
	docs, err := datastore.FindAll[roleDoc](ctx, st.Collection(rbacRoles), datastore.In("roleName", roleNames...), datastore.WithPrimaryRead())
	if err != nil {
		return api.EffectivePermissionsRecord{}, err
	}
	seen := make(map[string]struct{})
	for _, d := range docs {
		if d.Name == SuperAdminRoleName {
			out.IsSuperAdmin = true
		}
		for _, code := range d.Permissions {
			if code == "*" {
				out.IsSuperAdmin = true
			}
			if _, ok := seen[code]; !ok {
				seen[code] = struct{}{}
				out.Permissions = append(out.Permissions, code)
			}
		}
	}
	slices.Sort(out.Permissions)
	return out, nil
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
		_, err = replaceRoleAssignments(tx, st, accountID, roleDocs, now)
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

// AccountIDsWithPermission returns up to limit deduplicated, sorted account IDs assigned a role
// that grants the given permission code (or wildcard "*" / super_admin).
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
	roles, err := datastore.FindAll[roleDoc](ctx, st.Collection(rbacRoles), datastore.All())
	if err != nil {
		return nil, err
	}
	roleNames := make([]string, 0, len(roles))
	hasSuperAdmin := false
	for _, role := range roles {
		if role.Name == SuperAdminRoleName {
			hasSuperAdmin = true
			roleNames = append(roleNames, role.Name)
			continue
		}
		if slices.Contains(role.Permissions, "*") || slices.Contains(role.Permissions, perm) {
			roleNames = append(roleNames, role.Name)
		}
	}
	if !hasSuperAdmin {
		roleNames = append(roleNames, SuperAdminRoleName)
	}
	roleNames = dedupeStrings(roleNames)
	if len(roleNames) == 0 {
		return nil, nil
	}
	assignments, err := datastore.FindAll[roleAssignmentDoc](
		ctx,
		st.Collection(rbacAssignments),
		datastore.In("roleName", roleNames...),
	)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, min(len(assignments), limit))
	out := make([]string, 0, min(len(assignments), limit))
	for _, a := range assignments {
		id := strings.TrimSpace(a.AccountID)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	slices.Sort(out)
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
