package database

import (
	"context"
	"errors"
	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	"github.com/reina0721/kanri/backend/extensions/system/database/internal/migrations"
)

type RepairRunner interface {
	RunRepairs(context.Context, string, []maintenance.Repair) ([]maintenance.RepairResult, error)
}

// BindRepairRunner supplies the checkpoint ledger. Each selected owner supplies
// its own versioned repair action, called in the ledger's transaction.
type RepairInputs struct {
	Connection Connection
	Transactor transaction.Transactor
}

func BindRepairRunner(in RepairInputs) (runner RepairRunner, err error) {
	if in.Connection == nil || in.Transactor == nil {
		return nil, errors.New("missing maintenance repair dependency")
	}
	return migrations.Runner{Handle: in.Connection, Tx: in.Transactor}, nil
}
