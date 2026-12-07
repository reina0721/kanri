package rbac

import (
	"github.com/reina0721/kanri/backend/extensions/domains/identity/rbac/internal/store"
	"github.com/reina0721/kanri/backend/extensions/internal/dbconn"
)

type SetupInputs struct{ Setups dbconn.Preparations }

func RegisterSetup(in SetupInputs) error { return in.Setups.AddSetup(store.Preparation()) }
