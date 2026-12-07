package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/identifier"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

type document struct {
	UUID              string   `bson:"UUID" json:"-"`
	UID               *int64   `bson:"uid" json:"-"`
	Email             string   `bson:"email" json:"-"`
	EmailLower        string   `bson:"emailLowerCase" json:"-"`
	Password          string   `bson:"passwordHashHash" json:"-"`
	PasswordHint      *string  `bson:"passwordHint,omitempty" json:"-"`
	Token             string   `bson:"token" json:"-"`
	Hint              string   `bson:"userDataBootstrapHint" json:"-"`
	Roles             []string `bson:"roles" json:"-"`
	Factor            string   `bson:"authenticatorType" json:"-"`
	Created           int64    `bson:"userCreateDateTime" json:"-"`
	PasswordUpdated   int64    `bson:"passwordUpdateDateTime" json:"-"`
	Edited            int64    `bson:"editDateTime" json:"-"`
	Version           int      `bson:"__v" json:"-"`
	RestrictionState        string   `bson:"restrictionState,omitempty" json:"-"`
	MutedUntil              *int64   `bson:"mutedUntil,omitempty" json:"-"`
	BannedUntil             *int64   `bson:"bannedUntil,omitempty" json:"-"`
	RestrictionReason       string   `bson:"restrictionReason,omitempty" json:"-"`
	RestrictedAt            *int64   `bson:"restrictedAt,omitempty" json:"-"`
	RestrictedBy            string   `bson:"restrictedBy,omitempty" json:"-"`
	LifecycleState          string   `bson:"lifecycleState,omitempty" json:"-"`
	DeactivationRequestedAt *int64   `bson:"deactivationRequestedAt,omitempty" json:"-"`
	CoolingOffDays          int      `bson:"coolingOffDays,omitempty" json:"-"`
	ScheduledDeletionAt     *int64   `bson:"scheduledDeletionAt,omitempty" json:"-"`
	MemorializedAt          *int64   `bson:"memorializedAt,omitempty" json:"-"`
	MemorialReason          string   `bson:"memorialReason,omitempty" json:"-"`
	MemorialCommentPolicy   string   `bson:"memorialCommentPolicy,omitempty" json:"-"`
}

type Database = dbconn.Connection

type Store struct {
	db           Database
	tx           transaction.Transactor
	jumpPolicy   identifier.IDJumpPolicy
	sessionCache hotcache.Namespace
	clock        clock.Source
}

func New(db Database, tx transaction.Transactor) *Store {
	return &Store{db: db, tx: tx, jumpPolicy: identifier.NewJumpTable()}
}

func NewWithCache(db Database, tx transaction.Transactor, cache hotcache.Factory, clk clock.Source) (*Store, error) {
	s := New(db, tx)
	s.clock = clk
	if cache != nil {
		ns, err := cache.Namespace(hotcache.Spec{
			Name:       "accounts-session",
			MaxEntries: 8192,
			DefaultTTL: 15 * time.Second,
		})
		if err != nil {
			return nil, err
		}
		s.sessionCache = ns
	}
	return s, nil
}

func (s *Store) WithJumpPolicy(policy identifier.IDJumpPolicy) *Store {
	if policy != nil {
		s.jumpPolicy = policy
	}
	return s
}

func (s *Store) nowMillis() int64 {
	return clock.Now(s.clock).UnixMilli()
}

func (s *Store) accounts() *mongo.Collection {
	return dbconn.Database(s.db).Collection("user-auths", options.Collection().SetReadPreference(readpref.Primary()))
}

func (s *Store) EmailExists(ctx context.Context, email string) (bool, error) {
	err := s.accounts().FindOne(ctx, bson.M{"emailLowerCase": strings.ToLower(email)}, options.FindOne().SetProjection(bson.M{"_id": 1})).Err()
	if errors.Is(err, mongo.ErrNoDocuments) {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) HasAnyAccount(ctx context.Context) (bool, error) {
	err := s.accounts().FindOne(ctx, bson.M{}, options.FindOne().SetProjection(bson.M{"_id": 1})).Err()
	if errors.Is(err, mongo.ErrNoDocuments) {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) ByEmail(ctx context.Context, email string) (api.Credentials, error) {
	var account document
	err := s.accounts().FindOne(ctx, bson.M{"emailLowerCase": strings.ToLower(email)}).Decode(&account)
	return api.Credentials(account), normalizeMissing(err)
}

func (s *Store) ByUID(ctx context.Context, uid int64) (api.Credentials, error) {
	if uid <= 0 {
		return api.Credentials{}, absentAccount{mongo.ErrNoDocuments}
	}
	var account document
	err := s.accounts().FindOne(ctx, bson.M{"uid": uid}).Decode(&account)
	return api.Credentials(account), normalizeMissing(err)
}

func (s *Store) BySession(ctx context.Context, uuid, token string) (api.Credentials, error) {
	if uuid == "" || token == "" {
		return api.Credentials{}, absentAccount{mongo.ErrNoDocuments}
	}
	var account document
	err := s.accounts().FindOne(ctx, bson.M{"UUID": uuid, "token": token}).Decode(&account)
	return api.Credentials(account), normalizeMissing(err)
}

func (s *Store) NextUID(ctx context.Context) (int64, error) {
	if err := s.requireTransaction(ctx); err != nil {
		return 0, err
	}
	var next struct {
		UID int64 `bson:"sequenceValue"`
	}
	seqColl := dbconn.Database(s.db).Collection("sequence-values")
	opts := options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After)
	err := seqColl.FindOneAndUpdate(ctx,
		bson.M{"_id": "user"}, bson.M{"$inc": bson.M{"sequenceValue": 1}}, opts).Decode(&next)
	if err != nil {
		return 0, err
	}
	if s.jumpPolicy != nil {
		if jumped := s.jumpPolicy.NextEligible(next.UID); jumped > next.UID {
			// Advance sequence atomically past the reserved interval in O(1) without looping.
			if _, err := seqColl.UpdateOne(ctx, bson.M{"_id": "user"}, bson.M{"$max": bson.M{"sequenceValue": jumped}}); err != nil {
				return 0, err
			}
			return jumped, nil
		}
	}
	return next.UID, nil
}

// AssignSpecificUID assigns a specific positive public UID to an existing account
// (used for reserved/vanity UID grants, guarded by the unique uid index).
func (s *Store) AssignSpecificUID(ctx context.Context, accountID string, desiredUID int64) error {
	if accountID == "" || desiredUID <= 0 || desiredUID > identifier.MaxUID {
		return errors.New("invalid account ID or desired UID")
	}
	res, err := s.accounts().UpdateOne(ctx, bson.M{"UUID": accountID}, bson.M{"$set": bson.M{"uid": desiredUID}})
	if err != nil {
		return err
	}
	if res.MatchedCount != 1 {
		return absentAccount{mongo.ErrNoDocuments}
	}
	return nil
}

func (s *Store) InsertAccount(ctx context.Context, a api.Credentials) error {
	if err := s.requireTransaction(ctx); err != nil {
		return err
	}
	_, err := s.accounts().InsertOne(ctx, document(a))
	return err
}
