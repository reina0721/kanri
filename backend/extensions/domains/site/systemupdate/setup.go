package systemupdate

import (
	"github.com/reina0721/kanri/backend/extensions/domains/site/systemupdate/internal/store"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
)

type SetupInputs struct {
	Setups dbconn.Preparations
}

func RegisterSetups(in SetupInputs) error {
	return in.Setups.AddSetup(store.Preparation())
}
