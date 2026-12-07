package rbacfixture

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
)

type Reader struct{ file string }
type Policy struct {
	Accounts []struct {
		UUID  string
		UID   int64
		Roles []string
	}
	Roles []struct {
		Name  string
		Paths []string
	}
}

func Load(ctx context.Context, s config.Section) (string, error) {
	n, ok := s.Lookup("EFFECTIVE_PERMISSIONS_FILE")
	if !ok || n == "" {
		return "", errors.New("permissions file missing")
	}
	return n, ctx.Err()
}
func Open(file string) (paths Reader, err error) { return Reader{file}, nil }
func (r Reader) LookupPath(ctx context.Context, subject access.Subject, path string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	b, err := os.ReadFile(r.file)
	if err != nil {
		return false, err
	}
	var rules Policy
	if err = json.Unmarshal(b, &rules); err != nil {
		return false, err
	}
	for _, a := range rules.Accounts {
		if subject.UID != nil && (subject.UUID != "" || *subject.UID < 0 || *subject.UID > 1<<53-1 || a.UID != *subject.UID) {
			continue
		}
		if subject.UID == nil && (subject.UUID == "" || a.UUID != subject.UUID) {
			continue
		}
		for _, r := range rules.Roles {
			if slices.Contains(a.Roles, r.Name) && slices.Contains(r.Paths, path) {
				return true, nil
			}
		}
	}
	return false, nil
}

type Secret struct{}

func (Secret) Configured() bool { return true }
func (Secret) ReadResource(ctx context.Context, r secrets.Resource) (secrets.Text, error) {
	if r != "console.staging-backend" {
		return secrets.Text{}, errors.New("unexpected purpose")
	}
	return secrets.Text{State: secrets.Present, Value: `{"fixture":true}`}, ctx.Err()
}

type AccessInputs struct {
	Sessions interface {
		AddSession(access.SessionProof) error
	}
}

func Access(in AccessInputs) (reader Secret, err error) {
	return Secret{}, in.Sessions.AddSession(func(ctx context.Context, s access.Subject, token string) (bool, error) {
		return token == "ok" && s.UUID == "reader", ctx.Err()
	})
}
