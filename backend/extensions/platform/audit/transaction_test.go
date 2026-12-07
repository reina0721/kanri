package audit

import (
	"bytes"
	"context"
	"errors"
	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	"log/slog"
	"testing"

	port "github.com/reina0721/kanri/backend/contracts/infra/audit"
)

type privateCause struct{}

func (privateCause) Error() string { return "fixture-private-driver-reason" }

func TestPreservesAlreadyReportedTransactionFailure(t *testing.T) {
	var logs bytes.Buffer
	provider := sinkFunc(func(context.Context, port.Fact) error {
		return errors.Join(port.ErrUnconfirmed, transaction.ErrCommitUnconfirmed, privateCause{})
	})
	rec, err := Register(provider, slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	err = port.Confirm(t.Context(), rec, port.Event{Action: port.Define("fixture.write"), Outcome: port.Succeeded})
	if err == nil || !errors.Is(err, port.ErrUnconfirmed) || err.Error() != port.ErrUnconfirmed.Error() || port.WriteFailure(err) != port.Unconfirmed || logs.Len() != 0 {
		t.Fatal("lost commit outcome, unsafe error or duplicate alarm")
	}
}
