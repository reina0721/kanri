package store

import (
	"context"

	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

type FactorAccount struct {
	UUID       string `bson:"UUID"`
	Email      string `bson:"email"`
	EmailLower string `bson:"emailLowerCase"`
	Type       string `bson:"authenticatorType"`
	Password   string `bson:"passwordHashHash"`
}
type TOTPDevice struct {
	ID       bson.ObjectID `bson:"_id"`
	UUID     string        `bson:"UUID"`
	Enabled  bool          `bson:"enabled"`
	Secret   string        `bson:"secret"`
	OTPAuth  string        `bson:"otpAuth"`
	Backups  []string      `bson:"backupCodeHash"`
	Recovery string        `bson:"recoveryCodeHash"`
	Created  int64         `bson:"createDateTime"`
}
type EmailChallenge struct {
	ID          bson.ObjectID `bson:"_id"`
	Code        string        `bson:"verificationCode"`
	Created     int64         `bson:"verificationCreatedDate"`
	LastAttempt *int64        `bson:"lastVerifierAttemptDate"`
	Sends       int           `bson:"totalCreateTimesToday"`
	Attempts    int           `bson:"totalVerifierTimesToday"`
	Used        bool          `bson:"used"`
}

// VerifiedTOTP identifies the claimed device and single-use proof the caller checked.
type VerifiedTOTP struct {
	Device     TOTPDevice
	BackupHash string
	Recovery   bool
}
type EmailReservationInput struct {
	Bound                              bool
	Owner, Email, Purpose, Actor, Code string
}
type Accounts interface {
	ValidEmail(string) bool
	FactorSession(context.Context, string, string) (string, string, string, string, string, error)
	FactorByEmail(context.Context, string) (string, string, string, string, string, error)
	EnrollFactor(context.Context, string, string, string, int64) error
	FinishTOTPLogin(context.Context, string, string, bool, int64) error
	DisableFactor(context.Context, string, string, string, string, int64) error
}
type AccountReader struct{ Accounts }

func account(uuid, email, lower, kind, password string, err error) (FactorAccount, error) {
	return FactorAccount{uuid, email, lower, kind, password}, err
}
func (a AccountReader) Session(ctx context.Context, uuid, token string) (FactorAccount, error) {
	return account(a.FactorSession(ctx, uuid, token))
}
func (a AccountReader) AccountByEmail(ctx context.Context, lower string) (FactorAccount, error) {
	return account(a.FactorByEmail(ctx, lower))
}
func Matched(result *mongo.UpdateResult, err error) error {
	if err != nil {
		return err
	}
	if result.MatchedCount != 1 {
		return staleFactor{}
	}
	return nil
}

type Database = dbconn.Connection

func Primary(db Database, collection string) *mongo.Collection {
	return dbconn.Database(db).Collection(collection, options.Collection().SetReadPreference(readpref.Primary()))
}

// staleFactor marks a conditional write which no longer matched its proof.
type staleFactor struct{}

func (staleFactor) Error() string { return "factor state changed during update" }
func (staleFactor) Unwrap() error { return mongo.ErrNoDocuments }
