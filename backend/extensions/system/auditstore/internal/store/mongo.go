package store

import (
	"context"
	"errors"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readconcern"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
	"go.mongodb.org/mongo-driver/v2/mongo/writeconcern"
	"time"
)

const factsCollection = "audit-facts"

var errConflict = errors.New("audit fact identifier conflict")

type document struct {
	ID          string    `bson:"_id"`
	Correlation string    `bson:"correlationId"`
	Action      string    `bson:"action"`
	Actor       string    `bson:"actor,omitempty"`
	Object      string    `bson:"object,omitempty"`
	Outcome     string    `bson:"outcome"`
	Occurred    time.Time `bson:"occurredAt"`
	Confirmed   time.Time `bson:"confirmedAt"`
	Expires     time.Time `bson:"expiresAt"`
}

func entry(f audit.Fact, days int, confirmed time.Time) document {
	at := f.OccurredAt.UTC().Truncate(time.Millisecond)
	now := confirmed.UTC().Truncate(time.Millisecond)
	return document{f.ID, f.CorrelationID, f.Action, f.Actor, f.Object, f.Outcome, at, now, now.AddDate(0, 0, days)}
}

func (d document) same(other document) bool {
	return d.ID == other.ID && d.Correlation == other.Correlation && d.Action == other.Action && d.Actor == other.Actor && d.Object == other.Object && d.Outcome == other.Outcome
}

type primary struct {
	facts *mongo.Collection
	days  int
	clock clock.Source
}

func setup(ctx context.Context, business *mongo.Database, cfg Settings, source clock.Source) (*primary, error) {
	if business == nil || business.Name() == cfg.Database {
		return nil, errors.New("audit requires a distinct audit database")
	}
	db := business.Client().Database(cfg.Database, options.Database().SetReadPreference(readpref.Primary()).SetReadConcern(readconcern.Majority()).SetWriteConcern(writeconcern.Majority()))
	if err := checkReader(ctx, db, cfg.Reader, cfg.Role); err != nil {
		return nil, err
	}
	coll := db.Collection(factsCollection)
	_, err := coll.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "expiresAt", Value: 1}}, Options: options.Index().SetName("audit_confirmed_expiry").SetExpireAfterSeconds(0)})
	if err != nil {
		return nil, errors.New("audit retention index unavailable")
	}
	if _, err := coll.Indexes().CreateMany(ctx, readIndexes()); err != nil {
		return nil, errors.New("audit read indexes unavailable")
	}
	return &primary{facts: coll, days: cfg.Days, clock: source}, nil
}
func (p *primary) existing(ctx context.Context, doc document) error {
	var found document
	if err := p.facts.FindOne(ctx, bson.D{{Key: "_id", Value: doc.ID}}).Decode(&found); err != nil {
		return err
	}
	if !doc.same(found) {
		return errConflict
	}
	return nil
}

func (p *primary) put(ctx context.Context, f audit.Fact) error {
	doc := entry(f, p.days, clock.Now(p.clock))
	session := mongo.SessionFromContext(ctx)
	if session != nil && session.TransactionRunning() {
		if session.Client() != p.facts.Database().Client() {
			return errors.New("audit transaction belongs to a different client")
		}
		// A duplicate-key write aborts the transaction. A retry first observes
		// its own earlier record. Driver labels on all transaction errors survive.
		if err := p.existing(ctx, doc); !errors.Is(err, mongo.ErrNoDocuments) {
			return err
		}
	}
	_, err := p.facts.InsertOne(ctx, doc)
	if session == nil && mongo.IsDuplicateKeyError(err) {
		return p.existing(ctx, doc)
	}
	return err
}
