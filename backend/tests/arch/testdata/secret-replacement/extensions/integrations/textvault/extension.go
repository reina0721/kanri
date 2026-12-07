package textvault

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
)

type Mode string

func Load(ctx context.Context, s config.Section) (Mode, error) {
	v, _ := s.Lookup("TEXT_VAULT_STATE")
	return Mode(v), ctx.Err()
}

type reader struct{ mode Mode }

func Bind(mode Mode) (value secrets.Reader, err error) { return reader{mode}, nil }
func (r reader) Configured() bool                      { return true }
func (r reader) ReadResource(ctx context.Context, id secrets.Resource) (secrets.Text, error) {
	if err := ctx.Err(); err != nil {
		return secrets.Text{}, err
	}
	if id != secrets.Resource("console.staging-backend") {
		return secrets.Text{}, errors.New("wrong logical resource")
	}
	switch r.mode {
	case "unbound":
		return secrets.Text{State: secrets.Unbound}, nil
	case "absent":
		return secrets.Text{State: secrets.Absent}, nil
	case "invalid":
		return secrets.Text{State: secrets.Present, Value: "[]"}, nil
	case "down":
		return secrets.Text{}, errors.New("private-fixture-diagnostic")
	}
	return secrets.Text{State: secrets.Present, Value: `{"served":"by external vault"}`}, nil
}
