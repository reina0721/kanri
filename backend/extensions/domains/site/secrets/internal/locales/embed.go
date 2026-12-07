package locales

import (
	"embed"

	"github.com/reina0721/kanri/backend/contracts/expression"
)

//go:embed *.json
var files embed.FS

var catalog = expression.LazyCatalog("secrets", files)

// Catalog returns secrets' leaf-owned i18n catalog for secrets.* codes.
func Catalog() *expression.Catalog { return catalog }
