package locales

import (
	"embed"

	"github.com/reina0721/kanri/backend/contracts/expression"
)

//go:embed *.json
var files embed.FS

var catalog = expression.LazyCatalog("invitations", files)

// Catalog returns the invitations leaf's compiled decentralized locale catalog.
func Catalog() *expression.Catalog { return catalog }
