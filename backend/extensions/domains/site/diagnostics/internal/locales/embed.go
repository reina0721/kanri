package locales

import (
	"embed"

	"github.com/reina0721/kanri/backend/contracts/expression"
)

//go:embed *.json
var files embed.FS

var catalog = expression.LazyCatalog("diagnostics", files)

// Catalog returns diagnostics's leaf-owned i18n catalog for diagnostics.* codes.
func Catalog() *expression.Catalog { return catalog }
