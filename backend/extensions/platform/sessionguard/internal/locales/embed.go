package locales

import (
	"embed"

	"github.com/reina0721/kanri/backend/contracts/expression"
)

//go:embed *.json
var files embed.FS

var catalog = expression.LazyCatalog("auth", files)

// Catalog returns sessionguard's leaf-owned i18n catalog for auth.* codes.
func Catalog() *expression.Catalog { return catalog }
