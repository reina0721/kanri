package locales

import (
	"embed"

	"github.com/reina0721/kanri/backend/contracts/expression"
)

//go:embed *.json
var files embed.FS

var catalog = expression.LazyCatalog("systemupdate", files)

// Catalog returns systemupdate's leaf-owned i18n catalog for systemupdate.* codes.
func Catalog() *expression.Catalog { return catalog }
