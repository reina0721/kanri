package store

import (
	"errors"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// absentAccount retains the native no-match cause for independent Go embedders.
type absentAccount struct{ cause error }

func (e absentAccount) Error() string     { return "account not found" }
func (e absentAccount) Unwrap() error     { return e.cause }
func (absentAccount) AccountAbsent() bool { return true }
func normalizeMissing(err error) error {
	if errors.Is(err, mongo.ErrNoDocuments) {
		return absentAccount{err}
	}
	return err
}
