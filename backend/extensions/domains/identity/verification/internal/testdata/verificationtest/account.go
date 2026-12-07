package verificationtest

import (
	"context"
	"errors"
	"strings"
	"sync"
)

// Account is the verification fixture's single test subject. The full-site tests
// use the generated accounts provider for transactions and credential changes.
type Account struct {
	mu                                   sync.Mutex
	UUID, Token, Email, Method, Password string
}

// The production address grammar belongs to accounts. These are the addresses
// selected as valid by this fixture's delivery scenarios.
func (*Account) ValidEmail(email string) bool {
	return strings.Contains(email, "@") && strings.HasSuffix(strings.ToLower(email), ".test")
}

func (a *Account) FactorSession(_ context.Context, uuid, token string) (string, string, string, string, string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.read(uuid != "" && a.UUID == uuid && (token == "" || a.Token == token))
}
func (a *Account) FactorByEmail(_ context.Context, lower string) (string, string, string, string, string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.read(lower != "" && strings.ToLower(a.Email) == lower)
}
func (a *Account) read(found bool) (string, string, string, string, string, error) {
	if !found {
		return "", "", "", "", "", errors.New("unknown fixture subject")
	}
	return a.UUID, a.Email, strings.ToLower(a.Email), a.Method, a.Password, nil
}
func (a *Account) EnrollFactor(_ context.Context, uuid, token, method string, _ int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.UUID != uuid || a.Token != token || a.Method == "email" || a.Method == "totp" {
		return errors.New("invalid fixture transition")
	}
	a.Method = method
	return nil
}
func (a *Account) FinishTOTPLogin(_ context.Context, uuid, token string, recovered bool, _ int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.UUID != uuid || a.Token != token || a.Method != "totp" {
		return errors.New("invalid fixture login")
	}
	if recovered {
		a.Method = "none"
	}
	return nil
}
func (a *Account) DisableFactor(_ context.Context, uuid, token, password, method string, _ int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.UUID != uuid || a.Token != token || a.Password != password || a.Method != method {
		return errors.New("invalid fixture disable")
	}
	a.Method = "none"
	return nil
}
