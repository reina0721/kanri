package locales

import (
	"embed"

	"github.com/reina0721/kanri/backend/contracts/expression"
)

//go:embed *.json
var files embed.FS

var catalog = expression.LazyCatalog("setup", files)

// Catalog returns setup's leaf-owned i18n catalog for setup.* codes.
func Catalog() *expression.Catalog { return catalog }
