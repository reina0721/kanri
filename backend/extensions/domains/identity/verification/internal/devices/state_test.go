package devices

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
)

type lookupRepository struct {
	Repository
	email, uuid, token   string
	account              api.FactorAccount
	lookupErr, deviceErr error
	deviceReads          int
}

func (r *lookupRepository) AccountByEmail(ctx context.Context, lower string) (api.FactorAccount, error) {
	r.email = lower
	if err := ctx.Err(); err != nil {
		return api.FactorAccount{}, err
	}
	return r.account, r.lookupErr
}

func (r *lookupRepository) Session(ctx context.Context, uuid, token string) (api.FactorAccount, error) {
	r.uuid, r.token = uuid, token
	if err := ctx.Err(); err != nil {
		return api.FactorAccount{}, err
	}
	return r.account, r.lookupErr
}

func (r *lookupRepository) EnabledTOTP(context.Context, string) (api.TOTPDevice, error) {
	r.deviceReads++
	return api.TOTPDevice{Created: 0}, r.deviceErr
}

func TestFactorStateKeepsLookupAuthorityAndCause(t *testing.T) {
	repo := &lookupRepository{account: api.FactorAccount{UUID: "account", Type: "totp"}}
	s := Actions{Devices: repo}
	if got := s.StateByEmail(t.Context(), ""); got.Condition != api.FactorEmailRequired || got.Created != nil || repo.deviceReads != 0 {
		t.Fatal("empty lookup reached device or gained optional creation time")
	}
	got := s.StateByEmail(t.Context(), "Mixed@Example.Test")
	if got.Condition != api.FactorTOTPEnabled || got.Created == nil || *got.Created != 0 || repo.email != "mixed@example.test" || repo.uuid != "" {
		t.Fatal("public lookup lost normalized email or present zero timestamp")
	}
	repo.deviceErr = datastore.ErrNotFound
	got = s.StateBySession(t.Context(), "account", "session")
	if got.Condition != api.FactorDeviceUnavailable || !errors.Is(got.Cause, datastore.ErrNotFound) || got.Created != nil || repo.uuid != "account" || repo.token != "session" {
		t.Fatal("missing promised device lost the repository cause")
	}
	repo.lookupErr = datastore.ErrNotFound
	got = s.StateByEmail(t.Context(), "other@example.test")
	if got.Condition != api.FactorAccountUnavailable || !errors.Is(got.Cause, datastore.ErrNotFound) || repo.deviceReads != 2 {
		t.Fatal("absent account reached device lookup")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	got = s.StateBySession(ctx, "account", "old")
	if got.Condition != api.FactorSessionUnavailable || !errors.Is(got.Cause, context.Canceled) || repo.deviceReads != 2 {
		t.Fatal("session lookup lost cancellation")
	}
}
