package store

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/objectstore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/profiles/api"
)

type stubAdminStatus struct {
	statuses  map[string]AccountAdminStatus
	delMeta   map[string]AccountDeletionMeta
	nonDelIDs []string
	softIDs   []string
}

func (s stubAdminStatus) BatchStatusByAccountIDs(_ context.Context, ids []string) (map[string]AccountAdminStatus, error) {
	out := make(map[string]AccountAdminStatus, len(ids))
	for _, id := range ids {
		if v, ok := s.statuses[id]; ok {
			out[id] = v
		}
	}
	return out, nil
}

func (s stubAdminStatus) MatchAccountIDs(_ context.Context, _, status string, _ int64) ([]string, error) {
	switch status {
	case "non_deleted":
		return s.nonDelIDs, nil
	case "soft_deleted":
		return s.softIDs, nil
	default:
		return append(append([]string(nil), s.nonDelIDs...), s.softIDs...), nil
	}
}

func (s stubAdminStatus) BatchDeletionMetaByAccountIDs(_ context.Context, ids []string) (map[string]AccountDeletionMeta, error) {
	out := make(map[string]AccountDeletionMeta, len(ids))
	for _, id := range ids {
		if v, ok := s.delMeta[id]; ok {
			out[id] = v
		}
	}
	return out, nil
}

type stubAdminAccounts struct {
	byID map[string]AccountSummary
}

func (s stubAdminAccounts) ByAccountID(_ context.Context, id string) (AccountSummary, bool, error) {
	v, ok := s.byID[id]
	return v, ok, nil
}
func (s stubAdminAccounts) ByUID(_ context.Context, uid int64) (AccountSummary, bool, error) {
	for _, v := range s.byID {
		if v.UID == uid {
			return v, true, nil
		}
	}
	return AccountSummary{}, false, nil
}
func (s stubAdminAccounts) BatchByAccountIDs(_ context.Context, ids []string) (map[string]AccountSummary, error) {
	out := make(map[string]AccountSummary, len(ids))
	for _, id := range ids {
		if v, ok := s.byID[id]; ok {
			out[id] = v
		}
	}
	return out, nil
}
func (s stubAdminAccounts) BatchByUIDs(_ context.Context, _ []int64) (map[int64]AccountSummary, error) {
	return nil, nil
}

type stubTeamsMembership struct {
	byAccount map[string][]TeamSummary
}

func (s stubTeamsMembership) ResolveAccountTeams(_ context.Context, _ string) ([]string, []string, error) {
	return nil, nil, nil
}
func (s stubTeamsMembership) BatchTeamSummaries(_ context.Context, _ []string) (map[string]TeamSummary, error) {
	return nil, nil
}
func (s stubTeamsMembership) MembershipEpoch(_ context.Context) (int64, error) { return 1, nil }
func (s stubTeamsMembership) BatchAccountTeams(_ context.Context, ids []string) (map[string][]TeamSummary, error) {
	out := make(map[string][]TeamSummary, len(ids))
	for _, id := range ids {
		if v, ok := s.byAccount[id]; ok {
			out[id] = v
		}
	}
	return out, nil
}

type stubAvatarStore struct {
	items map[string][]byte
}

func (m *stubAvatarStore) DriverName() string { return "mem" }
func (m *stubAvatarStore) PutObject(_ context.Context, in objectstore.PutInput) (objectstore.ObjectInfo, error) {
	b, _ := io.ReadAll(in.Body)
	m.items[in.Key] = b
	return objectstore.ObjectInfo{Key: in.Key, Size: int64(len(b))}, nil
}
func (m *stubAvatarStore) GetObject(_ context.Context, in objectstore.GetInput) (objectstore.GetOutput, error) {
	b, ok := m.items[in.Key]
	if !ok {
		return objectstore.GetOutput{}, objectstore.ErrNotFound
	}
	return objectstore.GetOutput{Body: io.NopCloser(bytes.NewReader(b))}, nil
}
func (m *stubAvatarStore) HeadObject(_ context.Context, _ string) (objectstore.ObjectInfo, error) {
	return objectstore.ObjectInfo{}, objectstore.ErrNotFound
}
func (m *stubAvatarStore) DeleteObject(_ context.Context, key string) error {
	delete(m.items, key)
	return nil
}
func (m *stubAvatarStore) ListPrefix(_ context.Context, prefix string, _ int, _ string) (objectstore.ListOutput, error) {
	var out objectstore.ListOutput
	for k := range m.items {
		if strings.HasPrefix(k, prefix) {
			out.Objects = append(out.Objects, objectstore.ObjectInfo{Key: k})
		}
	}
	return out, nil
}
func (m *stubAvatarStore) PresignPut(_ context.Context, _ objectstore.PresignInput) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{}, nil
}
func (m *stubAvatarStore) PresignGet(_ context.Context, _ objectstore.PresignInput) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{}, nil
}
func (m *stubAvatarStore) InitMultipart(_ context.Context, _, _ string) (objectstore.MultipartInit, error) {
	return objectstore.MultipartInit{}, nil
}
func (m *stubAvatarStore) PresignUploadPart(_ context.Context, _, _ string, _ int32, _ time.Duration) (objectstore.PresignGrant, error) {
	return objectstore.PresignGrant{}, nil
}
func (m *stubAvatarStore) CompleteMultipart(_ context.Context, _, _ string, _ []objectstore.CompletedPart) (objectstore.ObjectInfo, error) {
	return objectstore.ObjectInfo{}, nil
}
func (m *stubAvatarStore) AbortMultipart(_ context.Context, _, _ string) error { return nil }

type stubBlobRouter struct{ st objectstore.Store }

func (r stubBlobRouter) For(_ string) (objectstore.Store, error)               { return r.st, nil }
func (r stubBlobRouter) LocalTokensFor(_ string) objectstore.LocalTokenHandler { return nil }
func (r stubBlobRouter) StoreByID(_ string) (objectstore.Store, bool)          { return r.st, true }

func TestAdminListSortTeamsDeletionMetaAndCleanupPurge(t *testing.T) {
	ctx := t.Context()
	st := memstore.New("data")
	handle := memstore.NewRouter(st, nil).For(OwnerID)

	reg := Registration{Handle: handle}
	dept := "Platform"
	title := "Principal"
	if err := reg.SeedWithMeta(ctx, "019a0000-0000-7000-8000-000000000001", 1, "alice", nil, &dept, &title, 1000); err != nil {
		t.Fatal(err)
	}
	if err := reg.SeedWithMeta(ctx, "019a0000-0000-7000-8000-000000000002", 2, "bob", nil, nil, nil, 3000); err != nil {
		t.Fatal(err)
	}
	// Simulate legacy profile doc with zero createDateTime falling back to account CreatedAt.
	if err := st.Collection(colUserInfos).Insert(ctx, infoDoc{
		UUID:              "019a0000-0000-7000-8000-000000000003",
		UID:               3,
		Username:          "charlie",
		UsernameLowerCase: "charlie",
		CreatedAt:         0,
	}); err != nil {
		t.Fatal(err)
	}

	delAt := int64(5000)
	ops := &OperationsStore{
		Handle: handle,
		Accounts: stubAdminAccounts{byID: map[string]AccountSummary{
			"019a0000-0000-7000-8000-000000000001": {AccountID: "019a0000-0000-7000-8000-000000000001", UID: 1, Email: "alice@test", CreatedAt: 1000},
			"019a0000-0000-7000-8000-000000000002": {AccountID: "019a0000-0000-7000-8000-000000000002", UID: 2, Email: "bob@test", CreatedAt: 3000},
			"019a0000-0000-7000-8000-000000000003": {AccountID: "019a0000-0000-7000-8000-000000000003", UID: 3, Email: "charlie@test", CreatedAt: 2000},
		}},
		AccountStatus: stubAdminStatus{
			nonDelIDs: []string{"019a0000-0000-7000-8000-000000000001", "019a0000-0000-7000-8000-000000000002"},
			softIDs:   []string{"019a0000-0000-7000-8000-000000000003"},
			statuses: map[string]AccountAdminStatus{
				"019a0000-0000-7000-8000-000000000003": {LifecycleState: "soft_deleted"},
			},
			delMeta: map[string]AccountDeletionMeta{
				"019a0000-0000-7000-8000-000000000003": {DeletedAt: &delAt, DeletedBy: "admin-1", DeleteReason: "left"},
			},
		},
		Teams: stubTeamsMembership{byAccount: map[string][]TeamSummary{
			"019a0000-0000-7000-8000-000000000001": {{TeamID: "t-org", Slug: "acme", Name: "Acme Corp", Kind: "organization"}},
		}},
	}

	// Default list excludes soft_deleted and sorts by createdAt desc (bob before alice).
	items, total, err := ops.AdminListUsers(ctx, api.AdminUsersQuery{Page: 1, PageSize: 20, SortBy: "createdAt", SortOrder: "desc"})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(items) != 2 || items[0].Username != "bob" || items[1].Username != "alice" {
		t.Fatalf("unexpected default sorted list: total=%d items=%+v", total, items)
	}
	if items[1].Department != "Platform" || items[1].JobTitle != "Principal" || len(items[1].Teams) != 1 || items[1].Teams[0].Kind != "organization" {
		t.Fatalf("expected seeded meta + organization team badge on alice, got %+v", items[1])
	}

	// Explicit soft_deleted filter returns charlie with deletion meta + CreatedAt fallback!
	softItems, softTotal, err := ops.AdminListUsers(ctx, api.AdminUsersQuery{Page: 1, PageSize: 20, Status: "soft_deleted"})
	if err != nil {
		t.Fatal(err)
	}
	if softTotal != 1 || len(softItems) != 1 || softItems[0].CreatedAt != 2000 || softItems[0].DeleteReason != "left" {
		t.Fatalf("unexpected soft_deleted list: %+v", softItems)
	}

	// AdminGetUser returns full hydrated record for uid=3.
	detail, err := ops.AdminGetUser(ctx, 3)
	if err != nil || detail.DeletedBy != "admin-1" {
		t.Fatalf("AdminGetUser failed: %+v err=%v", detail, err)
	}

	// CleanupHook AnonymizeAccount avoids UUIDv7 8-char collision and deletes avatar blobs.
	avatars := &stubAvatarStore{items: map[string][]byte{
		"avatars/019a0000-0000-7000-8000-000000000001/abc.png": []byte("png"),
		"avatars/019a0000-0000-7000-8000-000000000002/def.png": []byte("png"),
	}}
	hook := CleanupHook{Handle: handle, BlobRouter: stubBlobRouter{st: avatars}}
	if err := hook.AnonymizeAccount(ctx, "019a0000-0000-7000-8000-000000000001"); err != nil {
		t.Fatal(err)
	}
	if err := hook.AnonymizeAccount(ctx, "019a0000-0000-7000-8000-000000000002"); err != nil {
		t.Fatalf("collision on same-prefix UUIDv7 anonymization: %v", err)
	}
	if len(avatars.items) != 0 {
		t.Fatalf("expected avatar blobs deleted on anonymize, left: %v", avatars.items)
	}

	// CleanupHook PurgeAccount physically removes both user-infos and user-settings.
	if err := hook.PurgeAccount(ctx, "019a0000-0000-7000-8000-000000000002"); err != nil {
		t.Fatal(err)
	}
	if _, err := ops.AdminGetUser(ctx, 2); err != api.ErrNotFound {
		t.Fatalf("expected ErrNotFound after purge, got %v", err)
	}
}
