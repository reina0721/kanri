package locales

import (
	"embed"

	"github.com/reina0721/kanri/backend/contracts/expression"
)

//go:embed *.json
var files embed.FS

var catalog = expression.LazyCatalog("runtimeconfig", files)

// Catalog returns runtimeconfig's leaf-owned i18n catalog for runtimeconfig.* codes.
func Catalog() *expression.Catalog { return catalog }
