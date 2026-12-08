package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

type FactorAccount struct {
	UUID       string `ds:"UUID"`
	Email      string `ds:"email"`
	EmailLower string `ds:"emailLowerCase"`
	Type       string `ds:"authenticatorType"`
	Password   string `ds:"passwordHashHash"`
}

type TOTPDevice struct {
	ID           string   `ds:"_id,omitempty"`
	UUID         string   `ds:"UUID"`
	Enabled      bool     `ds:"enabled"`
	Secret       string   `ds:"secret"`
	OTPAuth      string   `ds:"otpAuth"`
	Backups      []string `ds:"backupCodeHash"`
	Recovery     string   `ds:"recoveryCodeHash"`
	Created      int64    `ds:"createDateTime"`
	LastUsedStep int64    `ds:"lastUsedStep,omitempty"`
}

type EmailChallenge struct {
	ID          string `ds:"_id,omitempty"`
	Code        string `ds:"verificationCode"`
	Created     int64  `ds:"verificationCreatedDate"`
	LastAttempt *int64 `ds:"lastVerifierAttemptDate,omitempty"`
	Sends       int    `ds:"totalCreateTimesToday"`
	Attempts    int    `ds:"totalVerifierTimesToday"`
	Used        bool   `ds:"used"`
}

// VerifiedTOTP identifies the claimed device and single-use proof the caller checked.
type VerifiedTOTP struct {
	Device      TOTPDevice
	BackupHash  string
	Recovery    bool
	MatchedStep int64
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

func Matched(matchedCount int64, err error) error {
	if err != nil {
		return err
	}
	if matchedCount != 1 {
		return staleFactor{}
	}
	return nil
}

// NewHexID generates a 24-character lowercase hex identifier (12 random bytes).
func NewHexID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// ValidHexID reports whether id is a canonical non-zero 24-character lowercase hex identifier.
func ValidHexID(id string) bool {
	if len(id) != 24 {
		return false
	}
	allZero := true
	for i := 0; i < len(id); i++ {
		c := id[i]
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')
		if !isHex {
			return false
		}
		if c != '0' {
			allZero = false
		}
	}
	return !allZero && strings.ToLower(id) == id
}

// staleFactor marks a conditional write which no longer matched its proof.
type staleFactor struct{}

func (staleFactor) Error() string { return "factor state changed during update" }
func (staleFactor) Unwrap() error { return datastore.ErrNotFound }
