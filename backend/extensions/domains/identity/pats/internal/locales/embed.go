package locales

import (
	"embed"

	"github.com/reina0721/kanri/backend/contracts/expression"
)

//go:embed *.json
var files embed.FS

var catalog = expression.LazyCatalog("pats", files)

// Catalog returns the pats domain message catalog.
func Catalog() *expression.Catalog { return catalog }
