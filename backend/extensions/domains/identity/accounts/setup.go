package accounts

import (
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/store"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
)

type SetupInputs struct{ Setups dbconn.Preparations }

func RegisterSetups(in SetupInputs) error { return in.Setups.AddSetup(store.Preparation()) }
