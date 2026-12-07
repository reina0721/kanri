package locales

import (
	"embed"

	"github.com/reina0721/kanri/backend/contracts/expression"
)

//go:embed *.json
var files embed.FS

var catalog = expression.LazyCatalog("gateway", files)

// Catalog returns gateway's leaf-owned i18n catalog for gateway.* codes.
func Catalog() *expression.Catalog { return catalog }
