// Package statement stores the facts a synchronous verification mail sender
// can prove. It has no connection to SMTP or to a challenge collection.
package statement

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readconcern"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
	"go.mongodb.org/mongo-driver/v2/mongo/writeconcern"
)

const Collection = "verification-delivery-statements"

var (
	errUnavailable = errors.New("verification delivery statements unavailable")
	errInvalid     = errors.New("invalid verification delivery statement")
	errConflict    = errors.New("verification delivery statement no longer matches")
)

type Ledger struct{ source store.Database }

func New(db store.Database) *Ledger { return &Ledger{source: db} }

func (l *Ledger) database() (*mongo.Database, error) {
	if l == nil || l.source == nil {
		return nil, errUnavailable
	}
	db := dbconn.Database(l.source)
	if db == nil {
		return nil, errUnavailable
	}
	return db.Client().Database(db.Name(), options.Database().SetReadConcern(readconcern.Majority()).SetReadPreference(readpref.Primary()).SetWriteConcern(writeconcern.Majority())), nil
}

// Reserve participates in the exact session and database which wrote the code.
// No caller-supplied purpose, owner or mail data enters the statement.
func (l *Ledger) Reserve(ctx context.Context, challengeDB *mongo.Database, id bson.ObjectID, bound bool, at time.Time) error {
	db, err := l.database()
	if err != nil {
		return err
	}
	s := mongo.SessionFromContext(ctx)
	if challengeDB == nil || db.Client() != challengeDB.Client() || db.Name() != challengeDB.Name() || s == nil || s.Client() != db.Client() || !s.TransactionRunning() {
		return errUnavailable
	}
	kind := "general"
	if bound {
		kind = "factor"
	}
	_, err = db.Collection(Collection).InsertOne(ctx, bson.D{
		{Key: "_id", Value: id}, {Key: "kind", Value: kind}, {Key: "reservedAt", Value: at.UTC()},
		{Key: "outcome", Value: "reserved"}, {Key: "restoration", Value: "pending"},
		{Key: "revision", Value: int64(1)}, {Key: "open", Value: true},
	})
	return err
}

func (l *Ledger) Accepted(ctx context.Context, id bson.ObjectID, outcome string) error {
	if outcome != "accepted" {
		return errInvalid
	}
	return l.record(ctx, id, outcome, "none", false)
}

func (l *Ledger) Rejected(ctx context.Context, id bson.ObjectID, outcome string, matched bool, restoreErr error) error {
	switch outcome {
	case "pre_send", "rejected", "unknown":
	default:
		return errInvalid
	}
	restoration := "superseded"
	if restoreErr != nil {
		restoration = "failed"
	} else if matched {
		restoration = "restored"
	}
	return l.record(ctx, id, outcome, restoration, outcome == "unknown" || restoration == "failed")
}

func (l *Ledger) record(ctx context.Context, id bson.ObjectID, outcome, restoration string, open bool) error {
	db, err := l.database()
	if err != nil {
		return err
	}
	c := db.Collection(Collection)
	ctx = mongo.NewSessionContext(ctx, nil)
	from := bson.A{bson.M{"outcome": "reserved"}}
	// A caller which retains the original in-memory CAS can report a later
	// confirmed repair. A repeated result must not reopen an acknowledged row.
	if restoration == "restored" || restoration == "superseded" {
		from = append(from, bson.M{"outcome": outcome, "restoration": "failed"})
	}
	update := bson.M{"$set": bson.M{"outcome": outcome, "restoration": restoration, "open": open}, "$inc": bson.M{"revision": int64(1)}, "$currentDate": bson.M{"recordedAt": true}}
	result, err := c.UpdateOne(ctx, bson.M{"_id": id, "$or": from}, update)
	if err != nil || result.MatchedCount == 1 {
		return err
	}
	n, err := c.CountDocuments(ctx, bson.M{"_id": id, "outcome": outcome, "restoration": restoration})
	if err != nil || n == 1 {
		return err
	}
	return errConflict
}
