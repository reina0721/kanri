package store

import (
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

// absentAccount retains the native no-match cause for independent Go embedders.
type absentAccount struct{ cause error }

func (e absentAccount) Error() string     { return "account not found" }
func (e absentAccount) Unwrap() error     { return e.cause }
func (absentAccount) AccountAbsent() bool { return true }

func normalizeMissing(err error) error {
	if errors.Is(err, datastore.ErrNotFound) {
		return absentAccount{err}
	}
	return err
}
