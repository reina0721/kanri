package issuer

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/pats/api"
)

type fakeStore struct {
	tokens []api.TokenRecord
}

func (f *fakeStore) CreateToken(_ context.Context, in api.CreateTokenInput) (api.TokenRecord, error) {
	if in.MaxActive > 0 && len(f.tokens) >= in.MaxActive {
		return api.TokenRecord{}, api.ErrLimitReached
	}
	rec := api.TokenRecord{
		TokenID:     "pat_1",
		AccountID:   in.AccountID,
		UID:         in.UID,
		Name:        in.Name,
		TokenPrefix: in.TokenPrefix,
		TokenHash:   in.TokenHash,
		Scopes:      in.Scopes,
		ExpiresAt:   in.ExpiresAt,
		CreatedAt:   in.Now,
	}
	f.tokens = append(f.tokens, rec)
	return rec, nil
}
func (f *fakeStore) ListByAccount(context.Context, string) ([]api.TokenRecord, error) { return f.tokens, nil }
func (f *fakeStore) FindByHash(context.Context, string) (api.TokenRecord, bool, error) {
	return api.TokenRecord{}, false, nil
}
func (f *fakeStore) RevokeToken(context.Context, string, string, int64) (api.TokenRecord, error) {
	return api.TokenRecord{}, api.ErrNotFound
}
func (f *fakeStore) BatchUpdateLastUsed(context.Context, map[string]int64) error { return nil }
func (f *fakeStore) ExportAccountData(context.Context, string) ([]api.TokenRecord, error) {
	return nil, nil
}
func (f *fakeStore) CleanupAccountData(context.Context, string) ([]string, error) { return nil, nil }

type mapCfg map[string]map[string]any

func (m mapCfg) GetRaw(_ context.Context, ns string) ([]byte, int64, bool, error) {
	v, ok := m[ns]
	if !ok {
		return nil, 0, false, nil
	}
	raw, err := json.Marshal(v)
	return raw, 1, true, err
}

func TestIssuerPolicyEnforcementAndMinting(t *testing.T) {
	st := &fakeStore{}
	svc := New(Options{
		Store: st,
		RuntimeCfg: mapCfg{
			"pats": {
				"enabled":          true,
				"maxTokensPerUser": 1,
				"maxExpiryDays":    30,
				"allowedScopes":    "sync:pull,sync:push,spaces:read",
			},
		},
	})

	// Negative control: disallowed scope must fail.
	if _, err := svc.IssueForAccount(t.Context(), api.IssueTokenInput{
		AccountID: "acc_1",
		UID:       7,
		Name:      "Win11 Desktop",
		Scopes:    []string{"sync:pull", "acl:manage"},
		Now:       1700000000000,
	}); !errors.Is(err, api.ErrInvalidScope) {
		t.Fatalf("expected ErrInvalidScope, got %v", err)
	}

	// Valid issuance clamps expiry to maxExpiryDays (30d) and returns kr_pat_ secret once.
	issued, err := svc.IssueForAccount(t.Context(), api.IssueTokenInput{
		AccountID:     "acc_1",
		UID:           7,
		Name:          "Win11 Desktop",
		Scopes:        []string{"sync:pull", "sync:push", "sync:pull"},
		ExpiresInDays: 90,
		Now:           1700000000000,
	})
	if err != nil {
		t.Fatalf("IssueForAccount failed: %v", err)
	}
	if !strings.HasPrefix(issued.RawToken, api.TokenPrefix) || len(issued.Scopes) != 2 {
		t.Fatalf("unexpected issued token: %+v", issued)
	}
	wantExp := int64(1700000000000) + 30*millisPerDay
	if issued.ExpiresAt != wantExp {
		t.Fatalf("expected clamped expiry %d, got %d", wantExp, issued.ExpiresAt)
	}

	// Negative control: maxTokensPerUser reached.
	if _, err := svc.IssueForAccount(t.Context(), api.IssueTokenInput{
		AccountID: "acc_1",
		UID:       7,
		Name:      "Second Device",
		Scopes:    []string{"sync:pull"},
		Now:       1700000000000,
	}); !errors.Is(err, api.ErrLimitReached) {
		t.Fatalf("expected ErrLimitReached, got %v", err)
	}

	// Negative control: disabled pats policy.
	disabledSvc := New(Options{
		Store:      &fakeStore{},
		RuntimeCfg: mapCfg{"pats": {"enabled": false}},
	})
	if _, err := disabledSvc.IssueForAccount(t.Context(), api.IssueTokenInput{
		AccountID: "acc_1",
		Name:      "Win11",
		Scopes:    []string{"sync:pull"},
	}); !errors.Is(err, api.ErrDisabled) {
		t.Fatalf("expected ErrDisabled, got %v", err)
	}
}
