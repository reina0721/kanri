package locales

import (
	"embed"

	"github.com/reina0721/kanri/backend/contracts/expression"
)

//go:embed *.json
var files embed.FS

var catalog = expression.LazyCatalog("jobsadmin", files)

// Catalog returns jobsadmin's leaf-owned i18n catalog for jobsadmin.* codes.
func Catalog() *expression.Catalog { return catalog }
