package migrations

import (
	"context"
	"crypto/rand"

	"errors"
	"math"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/maintenance"
	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

const ledgerName = "maintenance-checkpoints"

// A worker may renew once per committed step. Server time is shared by all workers.
const leaseDuration = time.Minute

type checkpoint struct {
	ID         string    `bson:"_id"`
	Version    int       `bson:"version"`
	Digest     string    `bson:"digest"`
	Fence      int64     `bson:"fence"`
	Owner      string    `bson:"owner"`
	LeaseUntil time.Time `bson:"leaseUntil"`
	Status     string    `bson:"status"`
	Progress   progress  `bson:",inline"`
}

// Progress contains only bounded integers. The cursor is the last completed numeric
// group and each maintenance transaction holds at most one sequence write.
type progress struct {
	PageAfter []byte `bson:"pageAfter"`
	Stage     int    `bson:"stage"`
	Cursor    int64  `bson:"cursor"`
	Checked   int64  `bson:"checked"`
	Pending   int64  `bson:"pending"`
	Changed   int64  `bson:"changed"`
	Invalid   int64  `bson:"invalid"`
}

func ledger(db *mongo.Database) *mongo.Collection {
	return db.Collection(ledgerName, options.Collection().SetReadPreference(readpref.Primary()))
}

func current(ctx context.Context, db *mongo.Database, r maintenance.Repair) (*checkpoint, error) {
	var c checkpoint
	err := ledger(db).FindOne(ctx, bson.M{"_id": r.ID}).Decode(&c)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if c.Version < 1 || c.Version > r.Version || c.Fence < 1 || c.Fence == math.MaxInt64 || c.Owner == "" || c.LeaseUntil.IsZero() || c.Status != "complete" && c.Status != "running" {
		return nil, errDefinition
	}
	if c.Version == r.Version && (c.Digest != r.Definition || !r.Accepts(c.Progress.portable(r))) {
		return nil, errDefinition
	}
	return &c, nil
}
func deadline() bson.M              { return bson.M{"$add": bson.A{"$$NOW", leaseDuration.Milliseconds()}} }
func patch(m bson.M) mongo.Pipeline { return mongo.Pipeline{{{Key: "$set", Value: m}}} }
func progressValues(p progress) bson.M {
	return bson.M{"pageAfter": p.PageAfter, "stage": p.Stage, "cursor": p.Cursor, "checked": p.Checked, "pending": p.Pending, "changed": p.Changed, "invalid": p.Invalid}
}

// claim uses an insert or revision compare-and-swap. Expiry is evaluated by Mongo
// and a never-reused fence protects later owners from an old worker.
func claim(ctx context.Context, db *mongo.Database, tx transaction.Transactor, r maintenance.Repair) (checkpoint, error) {
	owner := rand.Text()
	var claimed checkpoint
	err := tx.Within(ctx, func(sc context.Context) error {
		prev, err := current(sc, db, r)
		if err != nil {
			return err
		}
		c := checkpoint{ID: r.ID, Version: r.Version, Digest: r.Definition, Fence: 1, Owner: owner, Status: "running", LeaseUntil: time.UnixMilli(1)}
		col := ledger(db)
		filter := bson.M{"_id": r.ID}
		if prev == nil {
			if _, err = col.InsertOne(sc, c); err != nil {
				return err
			}
			filter["owner"] = owner
		} else {
			c.Fence = prev.Fence + 1
			filter["fence"], filter["digest"], filter["version"], filter["status"] = prev.Fence, prev.Digest, prev.Version, prev.Status
			if prev.Status == "running" {
				filter["$expr"] = bson.M{"$lte": bson.A{"$leaseUntil", "$$NOW"}}
				if prev.Version == r.Version {
					c.Progress = prev.Progress
				}
			}
		}
		set := progressValues(c.Progress)
		set["owner"], set["version"], set["digest"], set["fence"], set["status"], set["leaseUntil"] = owner, c.Version, c.Digest, c.Fence, c.Status, deadline()
		res, err := col.UpdateOne(sc, filter, patch(set))
		if err != nil {
			return err
		}
		if res.MatchedCount != 1 {
			return ErrBusy
		}
		claimed = c
		return nil
	})
	if mongo.IsDuplicateKeyError(err) {
		return checkpoint{}, ErrBusy
	}
	if err != nil {
		return checkpoint{}, err
	}
	return claimed, nil
}

func ownership(c checkpoint) bson.M {
	return bson.M{"_id": c.ID, "owner": c.Owner, "fence": c.Fence, "version": c.Version, "digest": c.Digest, "status": "running"}
}

func advance(ctx context.Context, db *mongo.Database, tx transaction.Transactor, r maintenance.Repair, c *checkpoint) (bool, error) {
	var committed progress
	var done bool
	err := tx.Within(ctx, func(sc context.Context) error {
		p := c.Progress
		end, err := page(sc, r, true, &p)
		if err != nil {
			return err
		}
		guard := ownership(*c)
		guard["stage"], guard["cursor"], guard["pageAfter"] = c.Progress.Stage, c.Progress.Cursor, c.Progress.PageAfter
		guard["$expr"] = bson.M{"$gt": bson.A{"$leaseUntil", "$$NOW"}}
		set := progressValues(p)
		set["leaseUntil"] = deadline()
		if end {
			set["status"] = "complete"
			set["leaseUntil"] = "$$NOW"
		}
		res, err := ledger(db).UpdateOne(sc, guard, patch(set))
		if err != nil {
			return err
		}
		if res.MatchedCount != 1 {
			return ErrLost
		}
		committed, done = p, end
		return nil
	})
	if err == nil {
		c.Progress = committed
	}
	return done, err
}

func release(ctx context.Context, db *mongo.Database, c checkpoint) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	_, _ = ledger(db).UpdateOne(cleanup, ownership(c), patch(bson.M{"leaseUntil": "$$NOW"}))
}
