package store

import (
	"context"
	"slices"
	"testing"
)

type stubACL struct {
	allowed map[string]bool
}

func (a stubACL) Evaluate(_ context.Context, in ACLEvaluateInput) (ACLDecision, error) {
	if a.allowed[in.AccountID] {
		return ACLDecision{Capabilities: []string{"browse", "preview"}}, nil
	}
	return ACLDecision{}, nil
}

type stubUsernames struct {
	users map[string]UsernameMatch
}

func (u stubUsernames) BatchByUsernames(_ context.Context, usernames []string) (map[string]UsernameMatch, error) {
	out := make(map[string]UsernameMatch)
	for _, name := range usernames {
		if m, ok := u.users[name]; ok {
			out[name] = m
		}
	}
	return out, nil
}

func TestResolveAuthorizedMentionsFiltersOutUnauthorizedUsers(t *testing.T) {
	st := New(Deps{
		ACL: stubACL{allowed: map[string]bool{"acc_alice": true, "acc_author": true}},
		Usernames: stubUsernames{users: map[string]UsernameMatch{
			"alice":    {AccountID: "acc_alice", Username: "alice"},
			"outsider": {AccountID: "acc_outsider", Username: "outsider"},
			"author":   {AccountID: "acc_author", Username: "author"},
		}},
	})
	node := NodeDetail{Exists: true, SpaceID: "sp1", NodeID: "n1"}
	got := st.resolveAuthorizedMentions(context.Background(), node, "acc_author", "Please check @alice, @outsider, and @author!", 10)
	if len(got) != 1 || !slices.Contains(got, "acc_alice") {
		t.Fatalf("expected only authorized non-self mention [acc_alice], got %v", got)
	}
}
