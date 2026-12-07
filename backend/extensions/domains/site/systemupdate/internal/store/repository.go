package store

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/site/systemupdate/internal/control"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

const primaryConfigKey = "site"

type configDocument struct {
	ConfigKey          string    `bson:"configKey"`
	Mode               string    `bson:"mode"`
	CustomFeedURL      string    `bson:"customFeedUrl,omitempty"`
	Channel            string    `bson:"channel"`
	AuthMode           string    `bson:"authMode"`
	BearerToken        string    `bson:"bearerToken,omitempty"`
	SecretResource     string    `bson:"secretResource,omitempty"`
	LastSequence       uint64    `bson:"lastSequence"`
	UpdatedByAccountID string    `bson:"updatedByAccountId,omitempty"`
	UpdatedAt          time.Time `bson:"updatedAt"`
}

type operationDocument struct {
	OperationID    string     `bson:"operationId"`
	Action         string     `bson:"action"`
	FromVersion    string     `bson:"fromVersion"`
	TargetVersion  string     `bson:"targetVersion"`
	Status         string     `bson:"status"`
	FailureReason  string     `bson:"failureReason,omitempty"`
	ActorAccountID string     `bson:"actorAccountId"`
	CreatedAt      time.Time  `bson:"createdAt"`
	CompletedAt    *time.Time `bson:"completedAt,omitempty"`
}

type Repository struct {
	conn dbconn.Connection
}

func NewRepository(conn dbconn.Connection) *Repository {
	return &Repository{conn: conn}
}

func (r *Repository) primaryCollection(name string) (*mongo.Collection, error) {
	db := dbconn.Database(r.conn)
	if db == nil {
		return nil, errors.New("database unavailable")
	}
	return db.Collection(name, options.Collection().SetReadPreference(readpref.Primary())), nil
}

func (r *Repository) LoadConfig(ctx context.Context) (control.SourceRecord, bool, error) {
	col, err := r.primaryCollection(ConfigCollection)
	if err != nil {
		return control.SourceRecord{}, false, err
	}
	var doc configDocument
	err = col.FindOne(ctx, bson.D{{Key: "configKey", Value: primaryConfigKey}}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return control.SourceRecord{}, false, nil
	}
	if err != nil {
		return control.SourceRecord{}, false, err
	}
	return control.SourceRecord{
		Mode:               doc.Mode,
		CustomFeedURL:      doc.CustomFeedURL,
		Channel:            doc.Channel,
		AuthMode:           doc.AuthMode,
		BearerToken:        doc.BearerToken,
		SecretResource:     doc.SecretResource,
		LastSequence:       doc.LastSequence,
		UpdatedByAccountID: doc.UpdatedByAccountID,
		UpdatedAt:          doc.UpdatedAt,
	}, true, nil
}

func (r *Repository) SaveConfig(ctx context.Context, rec control.SourceRecord) error {
	col, err := r.primaryCollection(ConfigCollection)
	if err != nil {
		return err
	}
	doc := configDocument{
		ConfigKey:          primaryConfigKey,
		Mode:               rec.Mode,
		CustomFeedURL:      rec.CustomFeedURL,
		Channel:            rec.Channel,
		AuthMode:           rec.AuthMode,
		BearerToken:        rec.BearerToken,
		SecretResource:     rec.SecretResource,
		LastSequence:       rec.LastSequence,
		UpdatedByAccountID: rec.UpdatedByAccountID,
		UpdatedAt:          rec.UpdatedAt,
	}
	_, err = col.ReplaceOne(
		ctx,
		bson.D{{Key: "configKey", Value: primaryConfigKey}},
		doc,
		options.Replace().SetUpsert(true),
	)
	return err
}

func (r *Repository) AdvanceSequenceWatermark(ctx context.Context, seq uint64) error {
	if seq == 0 {
		return nil
	}
	col, err := r.primaryCollection(ConfigCollection)
	if err != nil {
		return nil
	}
	_, err = col.UpdateOne(
		ctx,
		bson.D{{Key: "configKey", Value: primaryConfigKey}, {Key: "lastSequence", Value: bson.D{{Key: "$lt", Value: seq}}}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "lastSequence", Value: seq}}}},
	)
	return err
}

func (r *Repository) CreateOperation(ctx context.Context, op control.OperationRecord) error {
	col, err := r.primaryCollection(OperationsCollection)
	if err != nil {
		return err
	}
	doc := operationDocument{
		OperationID:    op.OperationID,
		Action:         op.Action,
		FromVersion:    op.FromVersion,
		TargetVersion:  op.TargetVersion,
		Status:         op.Status,
		FailureReason:  op.FailureReason,
		ActorAccountID: op.ActorAccountID,
		CreatedAt:      op.CreatedAt,
		CompletedAt:    op.CompletedAt,
	}
	_, err = col.InsertOne(ctx, doc)
	return err
}

func (r *Repository) ReconcilePendingOperations(ctx context.Context, activeVersion, rolledBackFrom, failureReason string, transitionAt time.Time) error {
	col, err := r.primaryCollection(OperationsCollection)
	if err != nil {
		return nil
	}
	cur, err := col.Find(ctx, bson.D{{Key: "status", Value: "switching"}}, options.Find().SetLimit(20))
	if err != nil {
		return err
	}
	defer cur.Close(ctx)

	var pending []operationDocument
	if err := cur.All(ctx, &pending); err != nil {
		return err
	}
	if transitionAt.IsZero() {
		transitionAt = time.Now().UTC()
	}
	for _, op := range pending {
		var nextStatus, nextReason string
		switch {
		case rolledBackFrom != "" && op.TargetVersion == rolledBackFrom:
			nextStatus = "rolled_back"
			nextReason = failureReason
		case activeVersion != "" && op.TargetVersion == activeVersion:
			nextStatus = "succeeded"
		default:
			continue
		}
		_, _ = col.UpdateOne(
			ctx,
			bson.D{{Key: "operationId", Value: op.OperationID}, {Key: "status", Value: "switching"}},
			bson.D{{Key: "$set", Value: bson.D{
				{Key: "status", Value: nextStatus},
				{Key: "failureReason", Value: nextReason},
				{Key: "completedAt", Value: transitionAt},
			}}},
		)
	}
	return nil
}

func (r *Repository) ListOperations(ctx context.Context, page, pageSize int) ([]control.OperationRecord, int64, error) {
	db := dbconn.Database(r.conn)
	if db == nil {
		return nil, 0, errors.New("database unavailable")
	}
	col := db.Collection(OperationsCollection)
	total, err := col.CountDocuments(ctx, bson.D{})
	if err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []control.OperationRecord{}, 0, nil
	}
	skip := int64((page - 1) * pageSize)
	opts := options.Find().
		SetSort(bson.D{{Key: "createdAt", Value: -1}, {Key: "operationId", Value: -1}}).
		SetSkip(skip).
		SetLimit(int64(pageSize))
	cur, err := col.Find(ctx, bson.D{}, opts)
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)

	var docs []operationDocument
	if err := cur.All(ctx, &docs); err != nil {
		return nil, 0, err
	}
	out := make([]control.OperationRecord, 0, len(docs))
	for _, d := range docs {
		out = append(out, control.OperationRecord{
			OperationID:    d.OperationID,
			Action:         d.Action,
			FromVersion:    d.FromVersion,
			TargetVersion:  d.TargetVersion,
			Status:         d.Status,
			FailureReason:  d.FailureReason,
			ActorAccountID: d.ActorAccountID,
			CreatedAt:      d.CreatedAt,
			CompletedAt:    d.CompletedAt,
		})
	}
	return out, total, nil
}
