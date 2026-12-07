package accounts

import (
	"context"
	"strconv"

	"github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
)

type PasswordSettings = credentials.PasswordSettings

// Passwords exposes comparison to other selected owners. Hashing and proof
// reservation stay inside the account registration and credential mutation paths.
type Passwords struct{ work *credentials.Passwords }

func (p *Passwords) accountWork() *credentials.Passwords {
	if p == nil {
		return nil
	}
	return p.work
}

func (p *Passwords) Compare(ctx context.Context, stored, value string) error {
	return p.accountWork().Compare(ctx, stored, value)
}

func LoadPasswords(ctx context.Context, s config.Section) (PasswordSettings, error) {
	cfg := PasswordSettings{
		MemoryKiB: credentials.DefaultArgonMemory,
		Time:      credentials.DefaultArgonTime,
		Threads:   credentials.DefaultArgonThreads,
	}
	if raw, _ := s.Lookup("ACCOUNTS_PASSWORD_MEMORY_KIB"); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n < 1024 || n > 1024*1024 {
			return PasswordSettings{}, &config.FieldError{Field: "ACCOUNTS_PASSWORD_MEMORY_KIB"}
		}
		cfg.MemoryKiB = uint32(n)
	}
	if raw, _ := s.Lookup("ACCOUNTS_PASSWORD_TIME"); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || n < 1 || n > 32 {
			return PasswordSettings{}, &config.FieldError{Field: "ACCOUNTS_PASSWORD_TIME"}
		}
		cfg.Time = uint32(n)
	}
	if raw, _ := s.Lookup("ACCOUNTS_PASSWORD_THREADS"); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 8)
		if err != nil || n < 1 || n > 16 {
			return PasswordSettings{}, &config.FieldError{Field: "ACCOUNTS_PASSWORD_THREADS"}
		}
		cfg.Threads = uint8(n)
	}
	if raw, _ := s.Lookup("ACCOUNTS_PASSWORD_MAX_IN_FLIGHT"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return PasswordSettings{}, &config.FieldError{Field: "ACCOUNTS_PASSWORD_MAX_IN_FLIGHT"}
		}
		cfg.MaxInFlight = n
	}
	return cfg, ctx.Err()
}

type PasswordInputs struct {
	Settings PasswordSettings
	Observer telemetry.Observer
}

func BindPasswords(in PasswordInputs) (result *Passwords, err error) {
	work, err := credentials.NewPasswords(in.Settings, in.Observer)
	if err != nil {
		return nil, err
	}
	return &Passwords{work: work}, nil
}

func RegisterPasswords(cfg PasswordSettings, observer telemetry.Observer) (*Passwords, error) {
	return BindPasswords(PasswordInputs{
		Settings: cfg,
		Observer: observer,
	})
}
