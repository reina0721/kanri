package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/api"
)

type cooldownRuntimeCfg struct {
	cooldownSec int
}

func (c cooldownRuntimeCfg) GetRaw(_ context.Context, ns string) ([]byte, int64, bool, error) {
	if ns != "security.dlp" {
		return nil, 0, false, nil
	}
	b, err := json.Marshal(map[string]any{"stepUpEmailCooldownSeconds": c.cooldownSec})
	return b, 1, true, err
}

type stubMailAccounts struct {
	email string
}

func (a stubMailAccounts) ByAccountID(_ context.Context, id string) (AccountSummary, bool, error) {
	return AccountSummary{AccountID: id, Email: a.email}, true, nil
}

type stubStepUpMailer struct {
	sent int
}

func (m *stubStepUpMailer) Deliver(_ context.Context, _ MailMessage) (MailDeliveryResult, error) {
	m.sent++
	return MailDeliveryResult{Stage: "sent"}, nil
}

func TestSendStepUpEmailCodeEnforcesCooldown(t *testing.T) {
	ctx := t.Context()
	ds := memstore.New("dlp")
	router := memstore.NewRouter(ds, nil)
	mailer := &stubStepUpMailer{}

	st := New(router.For(OwnerID), cooldownRuntimeCfg{cooldownSec: 60}, nil, stubMailAccounts{email: "alice@example.test"}, mailer, nil)

	const t0 int64 = 1_700_000_000_000
	if _, err := st.SendStepUpEmailCode(ctx, "acct-1", "sess-1", t0); err != nil {
		t.Fatalf("first SendStepUpEmailCode: %v", err)
	}
	// Within 60s cooldown (even on another session of the same account) must fail with ErrRateLimited.
	if _, err := st.SendStepUpEmailCode(ctx, "acct-1", "sess-2", t0+30_000); !errors.Is(err, api.ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited within cooldown, got %v", err)
	}
	// After 60s cooldown passes, sending succeeds again.
	if _, err := st.SendStepUpEmailCode(ctx, "acct-1", "sess-2", t0+61_000); err != nil {
		t.Fatalf("SendStepUpEmailCode after cooldown: %v", err)
	}
	if mailer.sent != 2 {
		t.Fatalf("expected 2 emails delivered, got %d", mailer.sent)
	}
}
