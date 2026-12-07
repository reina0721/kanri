// Package store manages MongoDB persistence for desktop sync client registrations,
// short-lived pre-flight sync plans, and atomic sync batch audit history.
package store

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/api"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const (
	ClientsCollection = "sync_clients"
	PlansCollection   = "sync_plans"
	BatchesCollection = "sync_batches"
)

type Store struct {
	conn dbconn.Connection
}

func New(conn dbconn.Connection) *Store {
	return &Store{conn: conn}
}

func Preparation() dbconn.Preparation {
	return dbconn.Preparation{
		ID:       "sync",
		Order:    48,
		Suborder: 0,
		Ensure: func(ctx context.Context, conn dbconn.Connection) error {
			return EnsureIndexes(ctx, dbconn.Database(conn))
		},
	}
}

func (s *Store) clientsCol() *mongo.Collection { return dbconn.Database(s.conn).Collection(ClientsCollection) }
func (s *Store) plansCol() *mongo.Collection   { return dbconn.Database(s.conn).Collection(PlansCollection) }
func (s *Store) batchesCol() *mongo.Collection { return dbconn.Database(s.conn).Collection(BatchesCollection) }

type cursorDoc struct {
	LastRevision int64 `bson:"lastRevision"`
	LastACLEpoch int64 `bson:"lastAclEpoch"`
	UpdatedAt    int64 `bson:"updatedAt"`
}

type clientDoc struct {
	ClientID     string               `bson:"clientId"`
	AccountID    string               `bson:"accountId"`
	DeviceName   string               `bson:"deviceName"`
	Platform     string               `bson:"platform"`
	AppVersion   string               `bson:"appVersion"`
	RootPathHint string               `bson:"rootPathHint,omitempty"`
	SpaceIDs     []string             `bson:"spaceIds"`
	Cursors      map[string]cursorDoc `bson:"cursors"`
	LastSeenAt   int64                `bson:"lastSeenAt"`
	CreatedAt    int64                `bson:"createdAt"`
	RevokedAt    *int64               `bson:"revokedAt,omitempty"`
}

type planOpDoc struct {
	Op            string `bson:"op"`
	Path          string `bson:"path"`
	OldPath       string `bson:"oldPath,omitempty"`
	NodeID        string `bson:"nodeId,omitempty"`
	BaseVersionNo int64  `bson:"baseVersionNo,omitempty"`
	BlobHash      string `bson:"blobHash,omitempty"`
	SizeBytes     int64  `bson:"sizeBytes,omitempty"`
	MIMEType      string `bson:"mimeType,omitempty"`
}

type planDoc struct {
	PlanID       string      `bson:"planId"`
	SpaceID      string      `bson:"spaceId"`
	AccountID    string      `bson:"accountId"`
	ClientID     string      `bson:"clientId,omitempty"`
	BaseRevision int64       `bson:"baseRevision"`
	HeadRevision int64       `bson:"headRevision"`
	ACLEpoch     int64       `bson:"aclEpoch"`
	Operations   []planOpDoc `bson:"operations"`
	MissingCount int         `bson:"missingCount"`
	CommittedAt  *int64      `bson:"committedAt,omitempty"`
	CreatedAt    int64       `bson:"createdAt"`
	ExpiresAt    int64       `bson:"expiresAt"`
	ExpireDate   time.Time   `bson:"expireDate"`
}

type batchDoc struct {
	BatchID            string `bson:"batchId"`
	SpaceID            string `bson:"spaceId"`
	ClientID           string `bson:"clientId,omitempty"`
	AccountID          string `bson:"accountId"`
	RevisionNo         int64  `bson:"revisionNo"`
	Summary            string `bson:"summary"`
	ConflictPolicy     string `bson:"conflictPolicy"`
	AddedCount         int    `bson:"addedCount"`
	ModifiedCount      int    `bson:"modifiedCount"`
	MovedCount         int    `bson:"movedCount"`
	DeletedCount       int    `bson:"deletedCount"`
	SkippedCount       int    `bson:"skippedCount"`
	CreatedAt          int64  `bson:"createdAt"`
	RolledBackAt       *int64 `bson:"rolledBackAt,omitempty"`
	RollbackRevisionNo *int64 `bson:"rollbackRevisionNo,omitempty"`
}

// EnsureIndexes declares all indexes owned exclusively by domains/sync/desktop.
func EnsureIndexes(ctx context.Context, db *mongo.Database) error {
	if _, err := db.Collection(ClientsCollection).Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: "clientId", Value: 1}},
			Options: options.Index().SetName("ux_sync_clients_clientId").SetUnique(true),
		},
		{
			Keys:    bson.D{{Key: "accountId", Value: 1}, {Key: "lastSeenAt", Value: -1}},
			Options: options.Index().SetName("ix_sync_clients_accountId_lastSeenAt"),
		},
	}); err != nil {
		return err
	}
	if _, err := db.Collection(PlansCollection).Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: "planId", Value: 1}},
			Options: options.Index().SetName("ux_sync_plans_planId").SetUnique(true),
		},
		{
			Keys:    bson.D{{Key: "expireDate", Value: 1}},
			Options: options.Index().SetName("ttl_sync_plans_expireDate").SetExpireAfterSeconds(0),
		},
	}); err != nil {
		return err
	}
	if _, err := db.Collection(BatchesCollection).Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: "batchId", Value: 1}},
			Options: options.Index().SetName("ux_sync_batches_batchId").SetUnique(true),
		},
		{
			Keys:    bson.D{{Key: "spaceId", Value: 1}, {Key: "createdAt", Value: -1}},
			Options: options.Index().SetName("ix_sync_batches_spaceId_createdAt"),
		},
	}); err != nil {
		return err
	}
	return nil
}

// newID creates a lexicographically time-ordered unique hex ID (6-byte ms timestamp + 10-byte randomness).
func newID(nowMs int64) string {
	var buf [16]byte
	var ts [8]byte
	binary.BigEndian.PutUint64(ts[:], uint64(max(nowMs, 0)))
	copy(buf[0:6], ts[2:8])
	_, _ = rand.Read(buf[6:])
	return hex.EncodeToString(buf[:])
}

func toClient(d clientDoc) api.SyncClient {
	spaceIDs := d.SpaceIDs
	if spaceIDs == nil {
		spaceIDs = []string{}
	}
	cursors := make(map[string]api.SpaceCursor, len(d.Cursors))
	for k, v := range d.Cursors {
		cursors[k] = api.SpaceCursor{
			LastRevision: v.LastRevision,
			LastACLEpoch: v.LastACLEpoch,
			UpdatedAt:    v.UpdatedAt,
		}
	}
	return api.SyncClient{
		ClientID:     d.ClientID,
		AccountID:    d.AccountID,
		DeviceName:   d.DeviceName,
		Platform:     d.Platform,
		AppVersion:   d.AppVersion,
		RootPathHint: d.RootPathHint,
		SpaceIDs:     spaceIDs,
		Cursors:      cursors,
		LastSeenAt:   d.LastSeenAt,
		CreatedAt:    d.CreatedAt,
		RevokedAt:    d.RevokedAt,
	}
}

func toBatch(d batchDoc) api.SyncBatchRecord {
	return api.SyncBatchRecord{
		BatchID:            d.BatchID,
		SpaceID:            d.SpaceID,
		ClientID:           d.ClientID,
		AccountID:          d.AccountID,
		RevisionNo:         d.RevisionNo,
		Summary:            d.Summary,
		ConflictPolicy:     d.ConflictPolicy,
		AddedCount:         d.AddedCount,
		ModifiedCount:      d.ModifiedCount,
		MovedCount:         d.MovedCount,
		DeletedCount:       d.DeletedCount,
		SkippedCount:       d.SkippedCount,
		CreatedAt:          d.CreatedAt,
		RolledBackAt:       d.RolledBackAt,
		RollbackRevisionNo: d.RollbackRevisionNo,
	}
}

func cleanStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		v := strings.TrimSpace(s)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func (s *Store) RegisterClient(ctx context.Context, in api.RegisterClientInput) (api.SyncClient, error) {
	deviceName := strings.TrimSpace(in.DeviceName)
	if in.AccountID == "" || deviceName == "" || len(deviceName) > 120 {
		return api.SyncClient{}, api.ErrInvalidInput
	}
	platform := strings.TrimSpace(in.Platform)
	if platform == "" {
		platform = "windows"
	}
	appVersion := strings.TrimSpace(in.AppVersion)
	if appVersion == "" {
		appVersion = "0.1.0"
	}
	spaceIDs := cleanStrings(in.SpaceIDs)

	clientID := strings.TrimSpace(in.ClientID)
	if clientID != "" {
		var existing clientDoc
		err := s.clientsCol().FindOne(ctx, bson.M{"clientId": clientID}).Decode(&existing)
		if err == nil {
			if existing.AccountID != in.AccountID {
				return api.SyncClient{}, api.ErrForbidden
			}
			if existing.RevokedAt != nil {
				return api.SyncClient{}, api.ErrClientRevoked
			}
			update := bson.M{
				"$set": bson.M{
					"deviceName":   deviceName,
					"platform":     platform,
					"appVersion":   appVersion,
					"rootPathHint": strings.TrimSpace(in.RootPathHint),
					"spaceIds":     spaceIDs,
					"lastSeenAt":   in.Now,
				},
			}
			if _, err := s.clientsCol().UpdateOne(ctx, bson.M{"clientId": clientID, "accountId": in.AccountID}, update); err != nil {
				return api.SyncClient{}, err
			}
			existing.DeviceName = deviceName
			existing.Platform = platform
			existing.AppVersion = appVersion
			existing.RootPathHint = strings.TrimSpace(in.RootPathHint)
			existing.SpaceIDs = spaceIDs
			existing.LastSeenAt = in.Now
			return toClient(existing), nil
		}
		if !errors.Is(err, mongo.ErrNoDocuments) {
			return api.SyncClient{}, err
		}
	}

	if clientID == "" {
		clientID = "cli_" + newID(in.Now)
	}
	doc := clientDoc{
		ClientID:     clientID,
		AccountID:    in.AccountID,
		DeviceName:   deviceName,
		Platform:     platform,
		AppVersion:   appVersion,
		RootPathHint: strings.TrimSpace(in.RootPathHint),
		SpaceIDs:     spaceIDs,
		Cursors:      map[string]cursorDoc{},
		LastSeenAt:   in.Now,
		CreatedAt:    in.Now,
	}
	if _, err := s.clientsCol().InsertOne(ctx, doc); err != nil {
		return api.SyncClient{}, err
	}
	return toClient(doc), nil
}

func (s *Store) ListClientsForAccount(ctx context.Context, accountID string, includeRevoked bool) ([]api.SyncClient, error) {
	filter := bson.M{"accountId": accountID}
	if !includeRevoked {
		filter["revokedAt"] = bson.M{"$exists": false}
	}
	cur, err := s.clientsCol().Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "lastSeenAt", Value: -1}}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]api.SyncClient, 0)
	for cur.Next(ctx) {
		var d clientDoc
		if err := cur.Decode(&d); err != nil {
			return nil, err
		}
		out = append(out, toClient(d))
	}
	return out, cur.Err()
}

func (s *Store) AdminListClients(ctx context.Context, accountID string, includeRevoked bool, page, pageSize int) ([]api.SyncClient, int64, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	filter := bson.M{}
	if strings.TrimSpace(accountID) != "" {
		filter["accountId"] = strings.TrimSpace(accountID)
	}
	if !includeRevoked {
		filter["revokedAt"] = bson.M{"$exists": false}
	}
	total, err := s.clientsCol().CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	opts := options.Find().
		SetSort(bson.D{{Key: "lastSeenAt", Value: -1}}).
		SetSkip(int64((page - 1) * pageSize)).
		SetLimit(int64(pageSize))
	cur, err := s.clientsCol().Find(ctx, filter, opts)
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	out := make([]api.SyncClient, 0)
	for cur.Next(ctx) {
		var d clientDoc
		if err := cur.Decode(&d); err != nil {
			return nil, 0, err
		}
		out = append(out, toClient(d))
	}
	return out, total, cur.Err()
}

func (s *Store) VerifyActiveClient(ctx context.Context, clientID, accountID string, now int64) error {
	var d clientDoc
	err := s.clientsCol().FindOne(ctx, bson.M{"clientId": clientID}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.ErrNotFound
	}
	if err != nil {
		return err
	}
	if d.AccountID != accountID {
		return api.ErrForbidden
	}
	if d.RevokedAt != nil {
		return api.ErrClientRevoked
	}
	_, _ = s.clientsCol().UpdateOne(ctx, bson.M{"clientId": clientID}, bson.M{"$set": bson.M{"lastSeenAt": now}})
	return nil
}

func (s *Store) UpdateClientCursor(ctx context.Context, clientID, accountID, spaceID string, lastRevision, lastACLEpoch, now int64) (api.SyncClient, error) {
	if strings.TrimSpace(spaceID) == "" || lastRevision < 0 || lastACLEpoch < 0 {
		return api.SyncClient{}, api.ErrInvalidInput
	}
	var d clientDoc
	err := s.clientsCol().FindOne(ctx, bson.M{"clientId": clientID}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.SyncClient{}, api.ErrNotFound
	}
	if err != nil {
		return api.SyncClient{}, err
	}
	if d.AccountID != accountID {
		return api.SyncClient{}, api.ErrForbidden
	}
	if d.RevokedAt != nil {
		return api.SyncClient{}, api.ErrClientRevoked
	}
	c := cursorDoc{
		LastRevision: lastRevision,
		LastACLEpoch: lastACLEpoch,
		UpdatedAt:    now,
	}
	if d.Cursors == nil {
		d.Cursors = make(map[string]cursorDoc)
	}
	d.Cursors[spaceID] = c
	d.LastSeenAt = now
	_, err = s.clientsCol().UpdateOne(ctx, bson.M{"clientId": clientID}, bson.M{
		"$set": bson.M{
			"cursors." + spaceID: c,
			"lastSeenAt":         now,
		},
		"$addToSet": bson.M{"spaceIds": spaceID},
	})
	if err != nil {
		return api.SyncClient{}, err
	}
	return toClient(d), nil
}

func (s *Store) RevokeClient(ctx context.Context, clientID, callerAccountID string, allowAny bool, now int64) error {
	filter := bson.M{"clientId": clientID}
	if !allowAny {
		filter["accountId"] = callerAccountID
	}
	res, err := s.clientsCol().UpdateOne(ctx, filter, bson.M{
		"$set": bson.M{"revokedAt": now},
	})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return api.ErrNotFound
	}
	return nil
}

func (s *Store) RevokeAllClientsForAccount(ctx context.Context, accountID string, now int64) error {
	_, err := s.clientsCol().UpdateMany(ctx,
		bson.M{"accountId": accountID, "revokedAt": bson.M{"$exists": false}},
		bson.M{"$set": bson.M{"revokedAt": now}},
	)
	return err
}

func (s *Store) SavePlan(ctx context.Context, plan api.SyncPlanRecord) (api.SyncPlanRecord, error) {
	if plan.PlanID == "" {
		plan.PlanID = "pln_" + newID(plan.CreatedAt)
	}
	if plan.ExpiresAt <= plan.CreatedAt {
		plan.ExpiresAt = plan.CreatedAt + int64(time.Hour/time.Millisecond)
	}
	ops := make([]planOpDoc, len(plan.Operations))
	for i, op := range plan.Operations {
		ops[i] = planOpDoc{
			Op:            op.Op,
			Path:          op.Path,
			OldPath:       op.OldPath,
			NodeID:        op.NodeID,
			BaseVersionNo: op.BaseVersionNo,
			BlobHash:      op.BlobHash,
			SizeBytes:     op.SizeBytes,
			MIMEType:      op.MIMEType,
		}
	}
	doc := planDoc{
		PlanID:       plan.PlanID,
		SpaceID:      plan.SpaceID,
		AccountID:    plan.AccountID,
		ClientID:     plan.ClientID,
		BaseRevision: plan.BaseRevision,
		HeadRevision: plan.HeadRevision,
		ACLEpoch:     plan.ACLEpoch,
		Operations:   ops,
		MissingCount: plan.MissingCount,
		CreatedAt:    plan.CreatedAt,
		ExpiresAt:    plan.ExpiresAt,
		ExpireDate:   time.UnixMilli(plan.ExpiresAt),
	}
	if _, err := s.plansCol().InsertOne(ctx, doc); err != nil {
		return api.SyncPlanRecord{}, err
	}
	return plan, nil
}

func (s *Store) GetPlan(ctx context.Context, spaceID, planID, accountID string, now int64) (api.SyncPlanRecord, error) {
	var d planDoc
	err := s.plansCol().FindOne(ctx, bson.M{"planId": planID, "spaceId": spaceID}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.SyncPlanRecord{}, api.ErrNotFound
	}
	if err != nil {
		return api.SyncPlanRecord{}, err
	}
	if d.AccountID != accountID {
		return api.SyncPlanRecord{}, api.ErrForbidden
	}
	if d.CommittedAt != nil || d.ExpiresAt <= now {
		return api.SyncPlanRecord{}, api.ErrPlanExpired
	}
	ops := make([]api.SyncPushOp, len(d.Operations))
	for i, op := range d.Operations {
		ops[i] = api.SyncPushOp{
			Op:            op.Op,
			Path:          op.Path,
			OldPath:       op.OldPath,
			NodeID:        op.NodeID,
			BaseVersionNo: op.BaseVersionNo,
			BlobHash:      op.BlobHash,
			SizeBytes:     op.SizeBytes,
			MIMEType:      op.MIMEType,
		}
	}
	return api.SyncPlanRecord{
		PlanID:       d.PlanID,
		SpaceID:      d.SpaceID,
		AccountID:    d.AccountID,
		ClientID:     d.ClientID,
		BaseRevision: d.BaseRevision,
		HeadRevision: d.HeadRevision,
		ACLEpoch:     d.ACLEpoch,
		Operations:   ops,
		MissingCount: d.MissingCount,
		CommittedAt:  d.CommittedAt,
		CreatedAt:    d.CreatedAt,
		ExpiresAt:    d.ExpiresAt,
	}, nil
}

func (s *Store) MarkPlanCommitted(ctx context.Context, planID string, now int64) error {
	_, err := s.plansCol().UpdateOne(ctx, bson.M{"planId": planID}, bson.M{"$set": bson.M{"committedAt": now}})
	return err
}

func (s *Store) RecordBatch(ctx context.Context, batch api.SyncBatchRecord) (api.SyncBatchRecord, error) {
	if batch.BatchID == "" {
		batch.BatchID = "bat_" + newID(batch.CreatedAt)
	}
	doc := batchDoc{
		BatchID:        batch.BatchID,
		SpaceID:        batch.SpaceID,
		ClientID:       batch.ClientID,
		AccountID:      batch.AccountID,
		RevisionNo:     batch.RevisionNo,
		Summary:        batch.Summary,
		ConflictPolicy: batch.ConflictPolicy,
		AddedCount:     batch.AddedCount,
		ModifiedCount:  batch.ModifiedCount,
		MovedCount:     batch.MovedCount,
		DeletedCount:   batch.DeletedCount,
		SkippedCount:   batch.SkippedCount,
		CreatedAt:      batch.CreatedAt,
	}
	if _, err := s.batchesCol().InsertOne(ctx, doc); err != nil {
		return api.SyncBatchRecord{}, err
	}
	return batch, nil
}

func (s *Store) ListBatches(ctx context.Context, spaceID string, page, pageSize int) ([]api.SyncBatchRecord, int64, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	filter := bson.M{"spaceId": spaceID}
	total, err := s.batchesCol().CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	opts := options.Find().
		SetSort(bson.D{{Key: "createdAt", Value: -1}}).
		SetSkip(int64((page - 1) * pageSize)).
		SetLimit(int64(pageSize))
	cur, err := s.batchesCol().Find(ctx, filter, opts)
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	out := make([]api.SyncBatchRecord, 0)
	for cur.Next(ctx) {
		var d batchDoc
		if err := cur.Decode(&d); err != nil {
			return nil, 0, err
		}
		out = append(out, toBatch(d))
	}
	return out, total, cur.Err()
}

func (s *Store) GetBatch(ctx context.Context, spaceID, batchID string) (api.SyncBatchRecord, error) {
	var d batchDoc
	err := s.batchesCol().FindOne(ctx, bson.M{"spaceId": spaceID, "batchId": batchID}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.SyncBatchRecord{}, api.ErrNotFound
	}
	if err != nil {
		return api.SyncBatchRecord{}, err
	}
	return toBatch(d), nil
}

func (s *Store) MarkBatchRolledBack(ctx context.Context, spaceID, batchID string, rollbackRevNo, now int64) error {
	res, err := s.batchesCol().UpdateOne(ctx,
		bson.M{"spaceId": spaceID, "batchId": batchID, "rolledBackAt": bson.M{"$exists": false}},
		bson.M{"$set": bson.M{"rolledBackAt": now, "rollbackRevisionNo": rollbackRevNo}},
	)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return api.ErrAlreadyRolled
	}
	return nil
}
