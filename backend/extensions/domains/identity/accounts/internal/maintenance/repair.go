package maintenance

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	port "github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/store"
)

var uidRepairDefinition = func() string {
	sum := sha256.Sum256([]byte("accounts.uid:v1:user-auths.uid->sequence-values.user"))
	return hex.EncodeToString(sum[:])
}()

func Repair(handle datastore.Handle) (port.Repair, error) {
	check := func(p port.Checkpoint) bool {
		return p.Phase >= 0 && p.Phase <= 1 && len(p.Token) == 0
	}
	page := func(ctx context.Context, cp port.Checkpoint, batch port.Batch) (port.Checkpoint, bool, error) {
		if handle == nil {
			return cp, false, datastore.ErrUnavailable
		}
		st, err := handle.Store()
		if err != nil {
			return cp, false, err
		}

		switch cp.Phase {
		case 0:
			rows, err := datastore.FindAll[struct {
				UID int64 `ds:"uid"`
			}](ctx, st.Collection(store.ColUserAuths),
				datastore.Gt("uid", cp.Cursor),
				datastore.WithSort(datastore.Asc("uid")),
				datastore.WithLimit(int64(batch.Limit)),
			)
			if err != nil {
				return cp, false, err
			}
			for _, r := range rows {
				if r.UID > cp.Cursor {
					cp.Cursor = r.UID
				}
			}
			if len(rows) < batch.Limit {
				cp.Phase = 1
			}
			return cp, false, nil

		case 1:
			cp.Checked++
			maxUID := cp.Cursor
			if maxUID <= 0 {
				return cp, true, nil
			}
			seqCol := st.Collection(store.ColSequenceValues)
			var seq struct {
				ID            string `ds:"_id"`
				SequenceValue int64  `ds:"sequenceValue"`
			}
			found, err := seqCol.FindOne(ctx, datastore.Eq("_id", "user"), &seq)
			if err != nil {
				return cp, false, err
			}
			if !found || seq.SequenceValue < maxUID {
				cp.Pending++
				if batch.Apply {
					if err := st.WithinTx(ctx, func(txCtx context.Context) error {
						col := st.Collection(store.ColSequenceValues)
						var cur struct {
							ID            string `ds:"_id"`
							SequenceValue int64  `ds:"sequenceValue"`
						}
						exists, err := col.FindOne(txCtx, datastore.Eq("_id", "user"), &cur)
						if err != nil {
							return err
						}
						if !exists {
							return col.Insert(txCtx, struct {
								ID            string `ds:"_id"`
								SequenceValue int64  `ds:"sequenceValue"`
							}{ID: "user", SequenceValue: maxUID})
						}
						if cur.SequenceValue < maxUID {
							_, err = col.UpdateOne(txCtx,
								datastore.And(datastore.Eq("_id", "user"), datastore.Lt("sequenceValue", maxUID)),
								datastore.NewUpdate().Set("sequenceValue", maxUID),
							)
							return err
						}
						return nil
					}); err != nil {
						return cp, false, err
					}
					cp.Changed++
				}
			}
			return cp, true, nil

		default:
			return cp, false, port.ErrRepairDefinition
		}
	}
	return port.NewRepair("accounts.uid", 1, uidRepairDefinition, check, page)
}
