package store

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// SetRoles updates an account's RBAC roles inside the caller's transaction.
// Always invalidates session cache; force-revokes all active sessions whenever any
// previously granted role is removed (demotion / role revocation).
func (s *Store) SetRoles(ctx context.Context, accountID string, roles []string, now int64) error {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return absentAccount{mongo.ErrNoDocuments}
	}
	if err := s.requireTransaction(ctx); err != nil {
		return err
	}
	var prev struct {
		Roles []string `bson:"roles"`
	}
	err := s.accounts().FindOneAndUpdate(ctx,
		bson.M{"UUID": accountID},
		bson.M{"$set": bson.M{"roles": roles, "editDateTime": now}},
		options.FindOneAndUpdate().SetReturnDocument(options.Before).SetProjection(bson.M{"_id": 0, "roles": 1}),
	).Decode(&prev)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return absentAccount{mongo.ErrNoDocuments}
	}
	if err != nil {
		return err
	}
	if roleRevoked(prev.Roles, roles) {
		if err := s.RevokeAllSessions(ctx, accountID, "", now); err != nil {
			return err
		}
	} else {
		s.invalidateAccountSessions(ctx, accountID)
	}
	return nil
}

func roleRevoked(oldRoles, newRoles []string) bool {
	for _, oldRole := range oldRoles {
		if !slices.Contains(newRoles, oldRole) {
			return true
		}
	}
	return false
}

// SetRestriction applies a timed or permanent mute/ban to an account by UID.
// Banned accounts have all active sessions immediately revoked; muted accounts
// have their session cache invalidated so active tokens observe mutedUntil immediately.
func (s *Store) SetRestriction(ctx context.Context, uid int64, state string, until *int64, reason, actorID string, now int64) (api.RestrictedAccount, error) {
	if uid <= 0 || (state != "muted" && state != "banned") {
		return api.RestrictedAccount{}, errors.New("invalid restriction input")
	}
	setFields := bson.M{
		"restrictionState":  state,
		"restrictionReason": strings.TrimSpace(reason),
		"restrictedAt":      now,
		"restrictedBy":      actorID,
		"editDateTime":      now,
	}
	unsetFields := bson.M{}
	if state == "banned" {
		if until != nil && *until > 0 {
			setFields["bannedUntil"] = *until
		} else {
			setFields["bannedUntil"] = int64(0)
		}
		unsetFields["mutedUntil"] = ""
	} else {
		if until != nil && *until > 0 {
			setFields["mutedUntil"] = *until
		} else {
			setFields["mutedUntil"] = int64(0)
		}
		unsetFields["bannedUntil"] = ""
	}
	update := bson.M{"$set": setFields}
	if len(unsetFields) > 0 {
		update["$unset"] = unsetFields
	}
	var updated document
	err := s.accounts().FindOneAndUpdate(ctx,
		bson.M{"uid": uid},
		update,
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	).Decode(&updated)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.RestrictedAccount{}, absentAccount{mongo.ErrNoDocuments}
	}
	if err != nil {
		return api.RestrictedAccount{}, err
	}
	if state == "banned" {
		if err := s.RevokeAllSessions(ctx, updated.UUID, "", now); err != nil {
			return api.RestrictedAccount{}, err
		}
	} else {
		s.invalidateAccountSessions(ctx, updated.UUID)
	}
	return toRestrictedAccount(updated), nil
}

// ClearRestriction lifts any active mute/ban on an account by UID and invalidates its session cache.
func (s *Store) ClearRestriction(ctx context.Context, uid int64, actorID string, now int64) (api.RestrictedAccount, error) {
	if uid <= 0 {
		return api.RestrictedAccount{}, errors.New("invalid uid")
	}
	var updated document
	err := s.accounts().FindOneAndUpdate(ctx,
		bson.M{"uid": uid},
		bson.M{
			"$set": bson.M{
				"restrictionState": "active",
				"restrictedBy":     actorID,
				"editDateTime":     now,
			},
			"$unset": bson.M{
				"mutedUntil":        "",
				"bannedUntil":       "",
				"restrictionReason": "",
				"restrictedAt":      "",
			},
		},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	).Decode(&updated)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return api.RestrictedAccount{}, absentAccount{mongo.ErrNoDocuments}
	}
	if err != nil {
		return api.RestrictedAccount{}, err
	}
	s.invalidateAccountSessions(ctx, updated.UUID)
	return toRestrictedAccount(updated), nil
}

// ListRestricted lists currently active muted/banned accounts (excluding expired restrictions).
func (s *Store) ListRestricted(ctx context.Context, state string, page, pageSize int, now int64) ([]api.RestrictedAccount, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	activeBan := bson.M{
		"restrictionState": "banned",
		"$or": bson.A{
			bson.M{"bannedUntil": nil},
			bson.M{"bannedUntil": bson.M{"$lte": int64(0)}},
			bson.M{"bannedUntil": bson.M{"$gt": now}},
		},
	}
	activeMute := bson.M{
		"restrictionState": "muted",
		"$or": bson.A{
			bson.M{"mutedUntil": nil},
			bson.M{"mutedUntil": bson.M{"$lte": int64(0)}},
			bson.M{"mutedUntil": bson.M{"$gt": now}},
		},
	}
	var filter bson.M
	switch state {
	case "banned":
		filter = activeBan
	case "muted":
		filter = activeMute
	default:
		filter = bson.M{"$or": bson.A{activeBan, activeMute}}
	}
	total, err := s.accounts().CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []api.RestrictedAccount{}, 0, nil
	}
	cur, err := s.accounts().Find(ctx, filter,
		options.Find().
			SetSort(bson.D{{Key: "restrictedAt", Value: -1}, {Key: "uid", Value: 1}}).
			SetSkip(int64(page-1)*int64(pageSize)).
			SetLimit(int64(pageSize)),
	)
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	out := make([]api.RestrictedAccount, 0, pageSize)
	for cur.Next(ctx) {
		var row document
		if err := cur.Decode(&row); err != nil {
			return nil, 0, err
		}
		out = append(out, toRestrictedAccount(row))
	}
	return out, total, cur.Err()
}

func toRestrictedAccount(d document) api.RestrictedAccount {
	var uid int64
	if d.UID != nil {
		uid = *d.UID
	}
	return api.RestrictedAccount{
		AccountID:         d.UUID,
		UID:               uid,
		Email:             d.Email,
		Roles:             d.Roles,
		RestrictionState:  d.RestrictionState,
		MutedUntil:        d.MutedUntil,
		BannedUntil:       d.BannedUntil,
		RestrictionReason: d.RestrictionReason,
		RestrictedAt:      d.RestrictedAt,
	}
}
