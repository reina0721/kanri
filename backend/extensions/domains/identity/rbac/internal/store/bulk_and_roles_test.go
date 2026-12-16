package store

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/api"
)

type memDirectory struct {
	mu       sync.Mutex
	accounts map[string]AccountSummary
}

func (m *memDirectory) ByAccountID(_ context.Context, id string) (AccountSummary, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.accounts[id]
	return s, ok, nil
}
func (m *memDirectory) ByUID(_ context.Context, uid int64) (AccountSummary, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.accounts {
		if s.UID == uid {
			return s, true, nil
		}
	}
	return AccountSummary{}, false, nil
}
func (m *memDirectory) BatchByAccountIDs(_ context.Context, ids []string) (map[string]AccountSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]AccountSummary, len(ids))
	for _, id := range ids {
		if s, ok := m.accounts[id]; ok {
			out[id] = s
		}
	}
	return out, nil
}
func (m *memDirectory) BatchByUIDs(_ context.Context, uids []int64) (map[int64]AccountSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[int64]AccountSummary, len(uids))
	for _, uid := range uids {
		for _, s := range m.accounts {
			if s.UID == uid {
				out[uid] = s
				break
			}
		}
	}
	return out, nil
}
func (m *memDirectory) SetRoles(_ context.Context, accountID string, roles []string, _ int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.accounts[accountID]
	if !ok {
		return api.ErrAbsent
	}
	s.Roles = append([]string(nil), roles...)
	m.accounts[accountID] = s
	return nil
}
func (m *memDirectory) BatchActiveAccountIDsByRoles(_ context.Context, roleNames []string) (map[string][]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string][]string, len(roleNames))
	for _, s := range m.accounts {
		for _, rn := range roleNames {
			if slices.Contains(s.Roles, rn) {
				out[rn] = append(out[rn], s.AccountID)
			}
		}
	}
	return out, nil
}
func (m *memDirectory) ListActiveByRole(_ context.Context, roleName string) ([]AccountSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []AccountSummary
	for _, s := range m.accounts {
		if slices.Contains(s.Roles, roleName) {
			out = append(out, s)
		}
	}
	return out, nil
}

type captureBroker struct {
	mu       sync.Mutex
	messages []string
}

func (b *captureBroker) Publish(_ context.Context, channel string, payload []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.messages = append(b.messages, channel+":"+string(payload))
	return nil
}
func (b *captureBroker) Subscribe(context.Context, string, func(context.Context, []byte)) (func(), error) {
	return func() {}, nil
}

type stubCacheNS struct {
	mu      sync.Mutex
	deleted []string
}

func (c *stubCacheNS) Get(context.Context, string) (any, bool) { return nil, false }
func (c *stubCacheNS) Set(context.Context, string, hotcache.Entry) {}
func (c *stubCacheNS) Delete(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deleted = append(c.deleted, key)
}
func (c *stubCacheNS) Purge() {}
func (c *stubCacheNS) GetOrLoad(ctx context.Context, _ string, load func(context.Context) (hotcache.Entry, error)) (any, error) {
	e, err := load(ctx)
	return e.Value, err
}

type stubCacheFactory struct{ ns *stubCacheNS }

func (f stubCacheFactory) Namespace(hotcache.Spec) (hotcache.Namespace, error) { return f.ns, nil }

func TestRoleNamesByAccountAndBulkSetUserRolesProtections(t *testing.T) {
	ctx := t.Context()
	st := memstore.New("data")
	router := memstore.NewRouter(st, nil)
	dir := &memDirectory{
		accounts: map[string]AccountSummary{
			"acc-sa1":   {AccountID: "acc-sa1", UID: 1, Email: "sa1@example.test", Roles: []string{SuperAdminRoleName, "user"}},
			"acc-sa2":   {AccountID: "acc-sa2", UID: 2, Email: "sa2@example.test", Roles: []string{SuperAdminRoleName, "user"}},
			"acc-deleg": {AccountID: "acc-deleg", UID: 9, Email: "deleg@example.test", Roles: []string{"user_mgr", "user"}},
			"acc-bob":   {AccountID: "acc-bob", UID: 10, Email: "bob@example.test", Roles: []string{"user"}},
		},
	}
	for _, role := range []roleDoc{
		{RoleID: "role-sa", Name: SuperAdminRoleName, Permissions: []string{"*"}},
		{RoleID: "role-editor", Name: "editor", Permissions: []string{"docs.edit"}},
		{RoleID: "role-viewer", Name: "viewer", Permissions: []string{"docs.read"}},
		{RoleID: "role-mgr", Name: "user_mgr", Permissions: []string{"admin.rbac.users.write"}},
	} {
		if err := st.Collection(rbacRoles).Insert(ctx, role); err != nil {
			t.Fatal(err)
		}
	}

	broker := &captureBroker{}
	cacheNS := &stubCacheNS{}
	rolesLookup, err := NewRolesWithBroker(router.For(OwnerID), dir, stubCacheFactory{ns: cacheNS}, broker)
	if err != nil {
		t.Fatal(err)
	}
	mgmt := Management{RBAC: &RBAC{
		Router:   router,
		Handle:   router.For(OwnerID),
		Grants:   dir,
		Accounts: dir,
		Cache:    rolesLookup,
	}}

	// 1. RoleNamesByAccount falls back to account directory roles for freshly bootstrapped accounts.
	gotRoles, err := rolesLookup.RoleNamesByAccount(ctx, "acc-sa1")
	if err != nil || !slices.Contains(gotRoles, SuperAdminRoleName) {
		t.Fatalf("expected super_admin from RoleNamesByAccount, got %v err=%v", gotRoles, err)
	}

	// 2. Bulk add editor role by roleUuid to bob (UID 10) + missing UID 999 -> succeeds for 10, fails for 999, invalidates cache & broadcasts.
	res, err := mgmt.BulkSetUserRoles(ctx, api.BulkUserRolesInput{
		ActorAccountID: "acc-sa1",
		ActorUID:       1,
		UIDs:           []int64{10, 999},
		RoleIDs:        []string{"role-editor"},
		Mode:           "add",
		Now:            1000,
	})
	if err != nil {
		t.Fatalf("BulkSetUserRoles add: %v", err)
	}
	if !slices.Equal(res.SucceededUIDs, []int64{10}) || len(res.Failed) != 1 || res.Failed[0].UID != 999 || res.Failed[0].Code != "rbac.user_not_found" {
		t.Fatalf("unexpected bulk add result: %+v", res)
	}
	bobRoles, err := rolesLookup.RoleNamesByAccount(ctx, "acc-bob")
	if err != nil || !slices.Contains(bobRoles, "editor") {
		t.Fatalf("expected bob to have editor role, got %v err=%v", bobRoles, err)
	}
	if !slices.Contains(cacheNS.deleted, "acc-bob") {
		t.Fatalf("expected RBAC L1 cache invalidation for acc-bob, got %v", cacheNS.deleted)
	}
	var sawBroadcast bool
	for _, m := range broker.messages {
		if m == rbacInvalidationChannel+":"+string(mustJSON(rbacInvalidationMsg{AccountID: "acc-bob"})) {
			sawBroadcast = true
		}
	}
	if !sawBroadcast {
		t.Fatalf("expected cross-node broker broadcast for acc-bob, got %v", broker.messages)
	}

	// 3. Negative control: caller (UID 1, super_admin) CANNOT demote self via mode=remove or mode=replace.
	res, err = mgmt.BulkSetUserRoles(ctx, api.BulkUserRolesInput{
		ActorAccountID: "acc-sa1",
		ActorUID:       1,
		UIDs:           []int64{1},
		RoleIDs:        []string{"role-sa"},
		Mode:           "remove",
		Now:            1001,
	})
	if err != nil {
		t.Fatalf("BulkSetUserRoles self-demote error: %v", err)
	}
	if len(res.SucceededUIDs) != 0 || len(res.Failed) != 1 || res.Failed[0].Code != "rbac.cannot_demote_self" {
		t.Fatalf("negative control failed: caller demoted self! got %+v", res)
	}

	// 4a. Negative control: delegated non-super_admin CANNOT strip super_admin from super_admin accounts!
	res, err = mgmt.BulkSetUserRoles(ctx, api.BulkUserRolesInput{
		ActorAccountID:    "acc-deleg",
		ActorUID:          9,
		ActorIsSuperAdmin: false,
		UIDs:              []int64{1, 2},
		RoleIDs:           []string{"role-sa"},
		Mode:              "remove",
		Now:               1002,
	})
	if err != nil {
		t.Fatalf("BulkSetUserRoles non-super_admin error: %v", err)
	}
	if len(res.SucceededUIDs) != 0 || len(res.Failed) != 2 || res.Failed[0].Code != "rbac.role_escalation_forbidden" || res.Failed[1].Code != "rbac.role_escalation_forbidden" {
		t.Fatalf("negative control failed: expected role_escalation_forbidden for non-super_admin, got %+v", res)
	}

	// 4b. Negative control: super_admin caller tries to remove super_admin from BOTH sa1 and sa2 -> first succeeds, second MUST fail with rbac.last_super_admin!
	res, err = mgmt.BulkSetUserRoles(ctx, api.BulkUserRolesInput{
		ActorAccountID:    "acc-deleg",
		ActorUID:          9,
		ActorIsSuperAdmin: true,
		UIDs:              []int64{1, 2},
		RoleIDs:           []string{"role-sa"},
		Mode:              "remove",
		Now:               1002,
	})
	if err != nil {
		t.Fatalf("BulkSetUserRoles remove super_admins: %v", err)
	}
	if !slices.Equal(res.SucceededUIDs, []int64{1}) || len(res.Failed) != 1 || res.Failed[0].UID != 2 || res.Failed[0].Code != "rbac.last_super_admin" {
		t.Fatalf("negative control failed: expected last_super_admin protection on UID 2, got %+v", res)
	}

	// 5. Negative control: >100 UIDs rejected with ErrBatchLimit.
	tooMany := make([]int64, 101)
	for i := range tooMany {
		tooMany[i] = int64(i + 1)
	}
	if _, err := mgmt.BulkSetUserRoles(ctx, api.BulkUserRolesInput{
		ActorAccountID: "acc-sa2",
		ActorUID:       2,
		UIDs:           tooMany,
		RoleIDs:        []string{"role-viewer"},
		Mode:           "add",
		Now:            1003,
	}); !errors.Is(err, api.ErrBatchLimit) {
		t.Fatalf("expected ErrBatchLimit, got %v", err)
	}

	// 6. Negative control: unknown roleId rejected with ErrRBACReference.
	if _, err := mgmt.BulkSetUserRoles(ctx, api.BulkUserRolesInput{
		ActorAccountID: "acc-sa2",
		ActorUID:       2,
		UIDs:           []int64{10},
		RoleIDs:        []string{"nonexistent-role-id"},
		Mode:           "add",
		Now:            1004,
	}); !errors.Is(err, api.ErrRBACReference) {
		t.Fatalf("expected ErrRBACReference, got %v", err)
	}
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func TestAccountIDsWithPermission(t *testing.T) {
	ctx := t.Context()
	st := memstore.New("data")
	router := memstore.NewRouter(st, nil)
	for _, role := range []roleDoc{
		{RoleID: "r-sa", Name: SuperAdminRoleName, Permissions: []string{"*"}},
		{RoleID: "r-fb", Name: "feedback_triage", Permissions: []string{"admin.feedback.read", "admin.feedback.write"}},
		{RoleID: "r-ro", Name: "feedback_viewer", Permissions: []string{"admin.feedback.read"}},
		{RoleID: "r-user", Name: DefaultUserRoleName, Permissions: []string{}},
	} {
		if err := st.Collection(rbacRoles).Insert(ctx, role); err != nil {
			t.Fatal(err)
		}
	}
	for _, assign := range []roleAssignmentDoc{
		{AccountID: "acc-sa", RoleUUID: "r-sa", RoleName: SuperAdminRoleName, UpdatedAt: 1},
		{AccountID: "acc-triage", RoleUUID: "r-fb", RoleName: "feedback_triage", UpdatedAt: 1},
		{AccountID: "acc-triage", RoleUUID: "r-ro", RoleName: "feedback_viewer", UpdatedAt: 1},
		{AccountID: "acc-viewer", RoleUUID: "r-ro", RoleName: "feedback_viewer", UpdatedAt: 1},
		{AccountID: "acc-regular", RoleUUID: "r-user", RoleName: DefaultUserRoleName, UpdatedAt: 1},
	} {
		if err := st.Collection(rbacAssignments).Insert(ctx, assign); err != nil {
			t.Fatal(err)
		}
	}
	rb := &RBAC{Router: router, Handle: router.For(OwnerID)}

	writers, err := rb.AccountIDsWithPermission(ctx, "admin.feedback.write", 50)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(writers, []string{"acc-sa", "acc-triage"}) {
		t.Fatalf("expected [acc-sa acc-triage], got %v", writers)
	}

	readers, err := rb.AccountIDsWithPermission(ctx, "admin.feedback.read", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(readers) != 2 || readers[0] != "acc-sa" || readers[1] != "acc-triage" {
		t.Fatalf("expected bounded sorted readers [acc-sa acc-triage], got %v", readers)
	}
}

func TestValidateRolesAndAssignInitialRolesWithoutOuterTx(t *testing.T) {
	ctx := t.Context()
	st := memstore.New("data")
	router := memstore.NewRouter(st, nil)
	for _, role := range []roleDoc{
		{RoleID: "r-sa", Name: SuperAdminRoleName, Permissions: []string{"*"}},
		{RoleID: "r-auditor", Name: "security_auditor", Permissions: []string{"admin.audit.read"}},
		{RoleID: "r-user", Name: DefaultUserRoleName, Permissions: []string{}},
	} {
		if err := st.Collection(rbacRoles).Insert(ctx, role); err != nil {
			t.Fatal(err)
		}
	}
	rb := &RBAC{Router: router, Handle: router.For(OwnerID)}

	// Calling ValidateRoles outside a datastore transaction must succeed (regression for LockForUpdate ErrTxRequired).
	resolved, errCode, err := rb.ValidateRoles(ctx, nil, false)
	if err != nil || errCode != "" || !slices.Equal(resolved, []string{DefaultUserRoleName}) {
		t.Fatalf("expected default user role without tx, got resolved=%v errCode=%q err=%v", resolved, errCode, err)
	}

	resolved, errCode, err = rb.ValidateRoles(ctx, []string{"security_auditor", "user"}, false)
	if err != nil || errCode != "" || !slices.Equal(resolved, []string{"security_auditor", "user"}) {
		t.Fatalf("expected valid roles without tx, got resolved=%v errCode=%q err=%v", resolved, errCode, err)
	}

	if _, errCode, err := rb.ValidateRoles(ctx, []string{"nonexistent_role"}, true); err == nil || errCode != "role_not_found" {
		t.Fatalf("expected role_not_found, got errCode=%q err=%v", errCode, err)
	}

	if _, errCode, err := rb.ValidateRoles(ctx, []string{SuperAdminRoleName}, false); err == nil || errCode != "privilege_escalation" {
		t.Fatalf("expected privilege_escalation, got errCode=%q err=%v", errCode, err)
	}

	if err := rb.AssignInitialRoles(ctx, "acc-new-1", resolved, 123456); err != nil {
		t.Fatalf("AssignInitialRoles failed: %v", err)
	}
	assigned, err := assignedRoleNames(ctx, st, "acc-new-1")
	if err != nil {
		t.Fatalf("assignedRoleNames failed: %v", err)
	}
	slices.Sort(assigned)
	if !slices.Equal(assigned, []string{"security_auditor", "user"}) {
		t.Fatalf("expected persisted initial roles [security_auditor user], got %v", assigned)
	}

	// Single-user SetUserRolesGuarded blocks non-super_admin escalation, self-demotion, and last-super_admin removal.
	dir := &memDirectory{accounts: map[string]AccountSummary{
		"acc-sa-1":    {AccountID: "acc-sa-1", UID: 10, Roles: []string{SuperAdminRoleName}},
		"acc-admin-2": {AccountID: "acc-admin-2", UID: 11, Roles: []string{"security_auditor"}},
	}}
	rb.Accounts = dir
	rb.Grants = dir
	if err := rb.AssignInitialRoles(ctx, "acc-sa-1", []string{SuperAdminRoleName}, 100); err != nil {
		t.Fatal(err)
	}
	if err := rb.SetUserRolesGuarded(ctx, api.SetUserRolesGuardedInput{
		ActorAccountID:    "acc-admin-2",
		ActorUID:          11,
		ActorIsSuperAdmin: false,
		TargetUID:         11,
		Roles:             []string{SuperAdminRoleName},
		Now:               101,
	}); !errors.Is(err, api.ErrRoleEscalation) {
		t.Fatalf("expected ErrRoleEscalation for non-super_admin promoting self, got %v", err)
	}
	if err := rb.SetUserRolesGuarded(ctx, api.SetUserRolesGuardedInput{
		ActorAccountID:    "acc-sa-1",
		ActorUID:          10,
		ActorIsSuperAdmin: true,
		TargetUID:         10,
		Roles:             []string{DefaultUserRoleName},
		Now:               102,
	}); !errors.Is(err, api.ErrCannotDemoteSelf) {
		t.Fatalf("expected ErrCannotDemoteSelf, got %v", err)
	}
	if err := rb.SetUserRolesGuarded(ctx, api.SetUserRolesGuardedInput{
		ActorAccountID:    "acc-other-sa",
		ActorUID:          99,
		ActorIsSuperAdmin: true,
		TargetUID:         10,
		Roles:             []string{DefaultUserRoleName},
		Now:               103,
	}); err != nil {
		t.Fatalf("expected super_admin demotion to succeed when another super_admin exists, got %v", err)
	}
}
