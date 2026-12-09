package verificationtest

import (
	"context"
	"errors"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"strings"
	"sync"
)

// Account is the verification fixture's single test subject. The full-site tests
// use the generated accounts provider for transactions and credential changes.
type Account struct {
	resetPending                         bool
	resetKey                             string
	Revision                             int64
	mu                                   sync.Mutex
	UUID, Token, Email, Method, Password string
}

// The production address grammar belongs to accounts. These are the addresses
// selected as valid by this fixture's delivery scenarios.
func (*Account) ValidEmail(email string) bool {
	return strings.Contains(email, "@") && strings.HasSuffix(strings.ToLower(email), ".test")
}

func (a *Account) FactorSession(_ context.Context, uuid, token string) (string, string, string, string, string, int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.read(!a.resetPending && uuid != "" && a.UUID == uuid && (token == "" || a.Token == token))
}
func (a *Account) FactorByEmail(_ context.Context, lower string) (string, string, string, string, string, int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.read(lower != "" && strings.ToLower(a.Email) == lower)
}
func (a *Account) read(found bool) (string, string, string, string, string, int64, error) {
	if !found {
		return "", "", "", "", "", 0, datastore.ErrNotFound
	}
	return a.UUID, a.Email, strings.ToLower(a.Email), a.Method, a.Password, a.Revision, nil
}
func (a *Account) BeginFactorReset(_ context.Context, _ int64, key string, _ int64) (string, int64, bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.resetPending && a.resetKey != key {
		a.Revision++
		a.resetPending = true
		a.resetKey = key
	}
	return a.UUID, a.Revision, a.resetPending, nil
}
func (a *Account) FinishFactorReset(_ context.Context, uuid string, rev, at int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.UUID == uuid && a.Revision == rev && a.resetPending {
		a.Method = "none"
		a.resetPending = false
	}
	return nil
}
func (a *Account) EnrollEmail(ctx context.Context, uuid, token, email, password string, revision, now int64) error {
	if !strings.EqualFold(a.Email, email) || a.Password != password {
		return errors.New("stale email")
	}
	return a.enroll(ctx, uuid, token, "email", revision, now)
}
func (a *Account) EnrollTOTP(ctx context.Context, uuid, token string, revision, now int64) error {
	return a.enroll(ctx, uuid, token, "totp", revision, now)
}
func (a *Account) enroll(_ context.Context, uuid, token, method string, revision, _ int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.resetPending || revision != a.Revision || a.UUID != uuid || a.Token != token || a.Method == "email" || a.Method == "totp" {
		return errors.New("invalid fixture transition")
	}
	a.Revision++
	a.Method = method
	return nil
}
func (a *Account) FinishTOTPLogin(_ context.Context, uuid, token string, recovered bool, rev, _ int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.resetPending || a.Revision != rev || a.UUID != uuid || a.Token != token || a.Method != "totp" {
		return errors.New("invalid fixture login")
	}
	if recovered {
		a.Method = "none"
	}
	return nil
}
func (a *Account) DisableFactor(_ context.Context, uuid, token, password, method string, rev, _ int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.Revision != rev || a.UUID != uuid || a.Token != token || a.Password != password || a.Method != method {
		return errors.New("invalid fixture disable")
	}
	a.Method = "none"
	return nil
}
