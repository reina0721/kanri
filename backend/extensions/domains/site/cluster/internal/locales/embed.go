package locales

import (
	"embed"

	"github.com/reina0721/kanri/backend/contracts/expression"
)

//go:embed *.json
var files embed.FS

var catalog = expression.LazyCatalog("cluster", files)

// Catalog returns cluster's leaf-owned i18n catalog for cluster.* codes.
func Catalog() *expression.Catalog { return catalog }
