package store

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/ingestion"
	"github.com/reina0721/kanri/backend/extensions/domains/storage/blobs/api"
)

type stubGate struct {
	name   string
	action ingestion.Action
	reason string
}

func (g stubGate) Name() string { return g.name }
func (g stubGate) Inspect(_ context.Context, _ ingestion.Input) (ingestion.Verdict, error) {
	return ingestion.Verdict{Action: g.action, GateName: g.name, Reason: g.reason}, nil
}

func TestIngestionGatesSeverityPrecedenceAndBlockVsQuarantine(t *testing.T) {
	gates := NewIngestionGates()
	_ = gates.AddIngestionGate(stubGate{name: "alert-gate", action: ingestion.ActionAlert, reason: "pii"})
	_ = gates.AddIngestionGate(stubGate{name: "quarantine-gate", action: ingestion.ActionQuarantine, reason: "virus"})
	v, err := gates.Evaluate(context.Background(), ingestion.Input{SHA256: "deadbeef"})
	if err != nil || v.Action != ingestion.ActionQuarantine || v.Reason != "virus" {
		t.Fatalf("expected quarantine to win over alert, got action=%s reason=%s err=%v", v.Action, v.Reason, err)
	}
	_ = gates.AddIngestionGate(stubGate{name: "block-gate", action: ingestion.ActionBlock, reason: "policy_block"})
	v2, err := gates.Evaluate(context.Background(), ingestion.Input{SHA256: "deadbeef"})
	if err != nil || v2.Action != ingestion.ActionBlock {
		t.Fatalf("expected block to win over quarantine, got action=%s err=%v", v2.Action, err)
	}
	if errors.Is(api.ErrIngestionBlocked, api.ErrQuarantined) {
		t.Fatalf("sentinel errors must remain distinct")
	}
}
