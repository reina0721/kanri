package httpapi

import (
	"context"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/federation/api"
)

type fakeAccountsProv struct {
	accounts map[string]api.FederatedAccount
}

func (f *fakeAccountsProv) LookupAccountByEmail(_ context.Context, email string) (api.FederatedAccount, bool, error) {
	a, ok := f.accounts[email]
	return a, ok, nil
}
func (f *fakeAccountsProv) LookupAccountByID(_ context.Context, id string) (api.FederatedAccount, bool, error) {
	for _, a := range f.accounts {
		if a.AccountID == id {
			return a, true, nil
		}
	}
	return api.FederatedAccount{}, false, nil
}
func (f *fakeAccountsProv) EnsureFederatedAccount(_ context.Context, in api.FederatedProvisionInput) (api.FederatedAccount, error) {
	a := f.accounts[in.Email]
	return a, nil
}
func (f *fakeAccountsProv) IssueInteractiveSession(_ context.Context, accountID, _ string) (api.FederatedSession, error) {
	return api.FederatedSession{AccountID: accountID, SessionID: "s-" + accountID, Token: "t-" + accountID}, nil
}
func (f *fakeAccountsProv) OffboardAccount(context.Context, string, string, string) error { return nil }
func (f *fakeAccountsProv) ReactivateAccount(context.Context, string, string) error       { return nil }

type recordingTeamsSync struct {
	membersByTeam    map[string]map[string]bool
	kinds            map[string]string
	syncReplaced     bool
	syncedManagerFor map[string]string
}

func (r *recordingTeamsSync) UpsertExternalTeam(_ context.Context, in api.ExternalTeamInput) (string, error) {
	if r.kinds == nil {
		r.kinds = map[string]string{}
	}
	r.kinds[in.ExternalID] = in.Kind
	return "tid-" + in.ExternalID, nil
}
func (r *recordingTeamsSync) SyncExternalMembers(context.Context, string, []string, string, int64) error {
	r.syncReplaced = true
	return nil
}
func (r *recordingTeamsSync) EnsureExternalMember(_ context.Context, teamID, accountID, _, _, _ string, _ int64) error {
	if r.membersByTeam == nil {
		r.membersByTeam = map[string]map[string]bool{}
	}
	if r.membersByTeam[teamID] == nil {
		r.membersByTeam[teamID] = map[string]bool{}
	}
	r.membersByTeam[teamID][accountID] = true
	return nil
}
func (r *recordingTeamsSync) RemoveAccountFromSource(context.Context, string, string, int64) error {
	return nil
}
func (r *recordingTeamsSync) SyncReportingManager(_ context.Context, accountID, managerID, _, _ string, _ int64) error {
	if r.syncedManagerFor == nil {
		r.syncedManagerFor = map[string]string{}
	}
	r.syncedManagerFor[accountID] = managerID
	return nil
}

type stubClock struct{}

func (stubClock) Now() time.Time { return time.UnixMilli(1_700_000_000_000) }

func TestSSOLoginPreservesPeerMembersAndUsesValidKind(t *testing.T) {
	accts := &fakeAccountsProv{
		accounts: map[string]api.FederatedAccount{
			"alice@corp.test": {AccountID: "acc-alice", UID: 1, Email: "alice@corp.test"},
			"bob@corp.test":   {AccountID: "acc-bob", UID: 2, Email: "bob@corp.test"},
		},
	}
	teams := &recordingTeamsSync{}
	h := Handlers{
		Accounts: accts,
		Teams:    teams,
		Clock:    stubClock{},
	}
	p := api.Provider{ProviderID: "prov-1", Kind: api.KindOIDC, AutoProvision: true}

	cfg := h.cfg(t.Context())
	if _, _, code, _ := h.provisionAndIssueSession(t.Context(), cfg, p, "alice@corp.test", "alice", "Alice", []string{"eng-group"}, "Engineering", "ua"); code != "" {
		t.Fatalf("alice login failed: %s", code)
	}
	if _, _, code, _ := h.provisionAndIssueSession(t.Context(), cfg, p, "bob@corp.test", "bob", "Bob", []string{"eng-group"}, "Engineering", "ua"); code != "" {
		t.Fatalf("bob login failed: %s", code)
	}
	if teams.syncReplaced {
		t.Fatal("regression: SSO login must NOT call destructive SyncExternalMembers")
	}
	if teams.kinds["prov-1:eng-group"] != "group" {
		t.Fatalf("expected group kind, got %q", teams.kinds["prov-1:eng-group"])
	}
	if teams.kinds["prov-1:engineering"] != "department" {
		t.Fatalf("expected department kind, got %q", teams.kinds["prov-1:engineering"])
	}
	tid := "tid-prov-1:eng-group"
	if !teams.membersByTeam[tid]["acc-alice"] || !teams.membersByTeam[tid]["acc-bob"] {
		t.Fatalf("expected both alice and bob retained in %s, got %+v", tid, teams.membersByTeam[tid])
	}

	// Verify SCIM manager sync resolves email to account ID.
	h.syncSCIMManager(t.Context(), "acc-bob", "alice@corp.test", "scim:tok-1", 1_700_000_000_000)
	if teams.syncedManagerFor["acc-bob"] != "acc-alice" {
		t.Fatalf("expected scim manager sync to resolve acc-alice, got %q", teams.syncedManagerFor["acc-bob"])
	}
}
