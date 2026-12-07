package devices

import (
	"context"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func (s *Devices) ResetTOTP(ctx context.Context, p store.VerifiedTOTP, now int64) error {
	where := bson.M{"_id": p.Device.ID, "enabled": p.Device.Enabled}
	update := bson.M{"$set": bson.M{"attempts": 0, "editDateTime": now}}
	if p.BackupHash != "" {
		where["backupCodeHash"] = p.BackupHash
		update["$pull"] = bson.M{"backupCodeHash": p.BackupHash}
	}
	return store.Matched(s.collection().UpdateOne(ctx, where, update))
}

func (s *Devices) removeTOTP(ctx context.Context, device store.TOTPDevice, finish func() error) error {
	res, err := s.collection().DeleteOne(ctx, bson.M{"_id": device.ID, "enabled": true})
	if err != nil {
		return err
	}
	if res.DeletedCount != 1 {
		return mongo.ErrNoDocuments
	}
	return finish()
}

func (s *Devices) CompleteTOTPLogin(ctx context.Context, uuid, token string, p store.VerifiedTOTP, clock func() time.Time) error {
	return s.Tx.Within(ctx, func(tx context.Context) error {
		finish := func() error { return s.Accounts.FinishTOTPLogin(tx, uuid, token, p.Recovery, clock().UnixMilli()) }
		if p.Recovery {
			return s.removeTOTP(tx, p.Device, finish)
		}
		if err := finish(); err != nil {
			return err
		}
		return s.ResetTOTP(tx, p, clock().UnixMilli())
	})
}
