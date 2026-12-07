package locales

import (
	"embed"

	"github.com/reina0721/kanri/backend/contracts/expression"
)

//go:embed *.json
var files embed.FS

var catalog = expression.LazyCatalog("validation", files)

// Catalog returns validation's leaf-owned i18n catalog for validation.* codes.
func Catalog() *expression.Catalog { return catalog }
