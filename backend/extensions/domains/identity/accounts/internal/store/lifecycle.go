package store

import (
	"context"
	"errors"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type lifecycleDoc struct {
	UUID                  string `bson:"UUID"`
	LifecycleState        string `bson:"lifecycleState"`
	MemorializedAt        *int64 `bson:"memorializedAt"`
	MemorialCommentPolicy string `bson:"memorialCommentPolicy"`
}

func (d lifecycleDoc) toLifecycle() api.AccountLifecycle {
	state := d.LifecycleState
	if state == "" {
		state = access.LifecycleActive
	}
	var memorialAt int64
	if d.MemorializedAt != nil {
		memorialAt = *d.MemorializedAt
	}
	return api.AccountLifecycle{
		State:                 state,
		MemorializedAt:        memorialAt,
		MemorialCommentPolicy: d.MemorialCommentPolicy,
	}
}

func lifecycleProjection() bson.M {
	return bson.M{"_id": 0, "UUID": 1, "lifecycleState": 1, "memorializedAt": 1, "memorialCommentPolicy": 1}
}

type lifecycleView struct{ store *Store }

// Lifecycle returns the narrow read-only accounts.lifecycle@1.0.0 port.
func (s *Store) Lifecycle() api.Lifecycle { return lifecycleView{store: s} }

func (l lifecycleView) GetLifecycle(ctx context.Context, accountID string) (api.AccountLifecycle, bool, error) {
	if accountID == "" {
		return api.AccountLifecycle{}, false, nil
	}
	var row lifecycleDoc
	err := l.store.accounts().FindOne(ctx, bson.M{"UUID": accountID}, options.FindOne().SetProjection(lifecycleProjection())).Decode(&row)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.AccountLifecycle{}, false, nil
	}
	if err != nil {
		return api.AccountLifecycle{}, false, err
	}
	return row.toLifecycle(), true, nil
}

func (l lifecycleView) BatchLifecycle(ctx context.Context, accountIDs []string) (map[string]api.AccountLifecycle, error) {
	out := make(map[string]api.AccountLifecycle, len(accountIDs))
	if len(accountIDs) == 0 {
		return out, nil
	}
	cur, err := l.store.accounts().Find(ctx, bson.M{"UUID": bson.M{"$in": accountIDs}}, options.Find().SetProjection(lifecycleProjection()))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var row lifecycleDoc
		if err := cur.Decode(&row); err != nil {
			return nil, err
		}
		out[row.UUID] = row.toLifecycle()
	}
	return out, cur.Err()
}

// RequestDeactivation atomically transitions an active account to deactivating, revokes all active
// sessions, and invalidates the L1 session cache.
func (s *Store) RequestDeactivation(ctx context.Context, accountID string, coolingOffDays int, now, scheduledDeletionAt int64) (api.DeactivationRecord, error) {
	if accountID == "" || coolingOffDays < 7 || coolingOffDays > 30 || scheduledDeletionAt <= now {
		return api.DeactivationRecord{}, errors.New("invalid deactivation request")
	}
	filter := bson.M{
		"UUID": accountID,
		"$or": bson.A{
			bson.M{"lifecycleState": bson.M{"$exists": false}},
			bson.M{"lifecycleState": ""},
			bson.M{"lifecycleState": access.LifecycleActive},
		},
	}
	var updated document
	err := s.accounts().FindOneAndUpdate(ctx, filter,
		bson.M{"$set": bson.M{
			"lifecycleState":          access.LifecycleDeactivating,
			"deactivationRequestedAt": now,
			"coolingOffDays":          coolingOffDays,
			"scheduledDeletionAt":     scheduledDeletionAt,
			"editDateTime":            now,
		}},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	).Decode(&updated)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.DeactivationRecord{}, absentAccount{mongo.ErrNoDocuments}
	}
	if err != nil {
		return api.DeactivationRecord{}, err
	}
	if err := s.RevokeAllSessions(ctx, accountID, "", now); err != nil {
		return api.DeactivationRecord{}, err
	}
	var uid int64
	if updated.UID != nil {
		uid = *updated.UID
	}
	return api.DeactivationRecord{
		AccountID:               updated.UUID,
		UID:                     uid,
		LifecycleState:          updated.LifecycleState,
		DeactivationRequestedAt: now,
		CoolingOffDays:          coolingOffDays,
		ScheduledDeletionAt:     scheduledDeletionAt,
	}, nil
}

// CancelDeactivation restores a deactivating account to active if still inside its cooling-off window.
func (s *Store) CancelDeactivation(ctx context.Context, accountID string, now int64) (bool, error) {
	if accountID == "" {
		return false, nil
	}
	res, err := s.accounts().UpdateOne(ctx,
		bson.M{
			"UUID":                accountID,
			"lifecycleState":      access.LifecycleDeactivating,
			"scheduledDeletionAt": bson.M{"$gt": now},
		},
		bson.M{
			"$set": bson.M{
				"lifecycleState": access.LifecycleActive,
				"editDateTime":   now,
			},
			"$unset": bson.M{
				"deactivationRequestedAt": "",
				"coolingOffDays":          "",
				"scheduledDeletionAt":     "",
			},
		},
	)
	if err != nil {
		return false, err
	}
	if res.MatchedCount != 1 {
		return false, nil
	}
	s.invalidateAccountSessions(ctx, accountID)
	return true, nil
}

// ListDueDeactivations returns account IDs whose cooling-off period has elapsed (scheduledDeletionAt <= now).
func (s *Store) ListDueDeactivations(ctx context.Context, now int64, limit int) ([]string, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	cur, err := s.accounts().Find(ctx,
		bson.M{
			"lifecycleState":      access.LifecycleDeactivating,
			"scheduledDeletionAt": bson.M{"$lte": now},
		},
		options.Find().
			SetProjection(bson.M{"_id": 0, "UUID": 1}).
			SetSort(bson.D{{Key: "scheduledDeletionAt", Value: 1}}).
			SetLimit(int64(limit)),
	)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]string, 0, 16)
	for cur.Next(ctx) {
		var row struct {
			UUID string `bson:"UUID"`
		}
		if err := cur.Decode(&row); err != nil {
			return nil, err
		}
		if row.UUID != "" {
			out = append(out, row.UUID)
		}
	}
	return out, cur.Err()
}

// FinalizeDeactivation atomically transitions a due deactivating account to anonymized,
// scrubs PII/credentials, and revokes all active sessions.
func (s *Store) FinalizeDeactivation(ctx context.Context, accountID string, now int64) (bool, error) {
	if accountID == "" {
		return false, nil
	}
	anonEmail := "deleted-" + accountID + "@anonymized.invalid"
	res, err := s.accounts().UpdateOne(ctx,
		bson.M{
			"UUID":                accountID,
			"lifecycleState":      access.LifecycleDeactivating,
			"scheduledDeletionAt": bson.M{"$lte": now},
		},
		bson.M{
			"$set": bson.M{
				"lifecycleState":   access.LifecycleAnonymized,
				"email":            anonEmail,
				"emailLowerCase":   strings.ToLower(anonEmail),
				"passwordHashHash": "",
				"token":            "",
				"editDateTime":     now,
			},
			"$unset": bson.M{
				"passwordHint":            "",
				"deactivationRequestedAt": "",
				"coolingOffDays":          "",
				"scheduledDeletionAt":     "",
			},
		},
	)
	if err != nil {
		return false, err
	}
	if res.MatchedCount != 1 {
		return false, nil
	}
	if err := s.RevokeAllSessions(ctx, accountID, "", now); err != nil {
		return true, err
	}
	return true, nil
}

// SetMemorialized marks a non-anonymized account as permanently protected memorial state
// and immediately revokes all active sessions.
func (s *Store) SetMemorialized(ctx context.Context, uid int64, reason, commentPolicy, _ string, now int64) (api.MemorialRecord, error) {
	if uid <= 0 {
		return api.MemorialRecord{}, errors.New("invalid uid")
	}
	switch commentPolicy {
	case api.MemorialCommentsOpen, api.MemorialCommentsFollowersOnly, api.MemorialCommentsClosed:
	default:
		return api.MemorialRecord{}, errors.New("invalid memorial comment policy")
	}
	var updated document
	err := s.accounts().FindOneAndUpdate(ctx,
		bson.M{"uid": uid, "lifecycleState": bson.M{"$ne": access.LifecycleAnonymized}},
		bson.M{
			"$set": bson.M{
				"lifecycleState":        access.LifecycleMemorialized,
				"memorializedAt":        now,
				"memorialReason":        strings.TrimSpace(reason),
				"memorialCommentPolicy": commentPolicy,
				"editDateTime":          now,
			},
			"$unset": bson.M{
				"deactivationRequestedAt": "",
				"coolingOffDays":          "",
				"scheduledDeletionAt":     "",
			},
		},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	).Decode(&updated)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.MemorialRecord{}, absentAccount{mongo.ErrNoDocuments}
	}
	if err != nil {
		return api.MemorialRecord{}, err
	}
	if err := s.RevokeAllSessions(ctx, updated.UUID, "", now); err != nil {
		return api.MemorialRecord{}, err
	}
	return toMemorialRecord(updated), nil
}

// ClearMemorialized restores a memorialized account back to active and invalidates session cache.
func (s *Store) ClearMemorialized(ctx context.Context, uid int64, _ string, now int64) (api.MemorialRecord, error) {
	if uid <= 0 {
		return api.MemorialRecord{}, errors.New("invalid uid")
	}
	var updated document
	err := s.accounts().FindOneAndUpdate(ctx,
		bson.M{"uid": uid, "lifecycleState": bson.M{"$ne": access.LifecycleAnonymized}},
		bson.M{
			"$set": bson.M{
				"lifecycleState": access.LifecycleActive,
				"editDateTime":   now,
			},
			"$unset": bson.M{
				"memorializedAt":        "",
				"memorialReason":        "",
				"memorialCommentPolicy": "",
			},
		},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	).Decode(&updated)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.MemorialRecord{}, absentAccount{mongo.ErrNoDocuments}
	}
	if err != nil {
		return api.MemorialRecord{}, err
	}
	s.invalidateAccountSessions(ctx, updated.UUID)
	return toMemorialRecord(updated), nil
}

func toMemorialRecord(d document) api.MemorialRecord {
	var uid int64
	if d.UID != nil {
		uid = *d.UID
	}
	state := d.LifecycleState
	if state == "" {
		state = access.LifecycleActive
	}
	return api.MemorialRecord{
		AccountID:             d.UUID,
		UID:                   uid,
		LifecycleState:        state,
		MemorializedAt:        d.MemorializedAt,
		MemorialReason:        d.MemorialReason,
		MemorialCommentPolicy: d.MemorialCommentPolicy,
	}
}
