package locales

import (
	"embed"

	"github.com/reina0721/kanri/backend/contracts/expression"
)

//go:embed *.json
var files embed.FS

var catalog = expression.LazyCatalog("maintenanceadmin", files)

// Catalog returns maintenanceadmin's leaf-owned i18n catalog for maintenanceadmin.* codes.
func Catalog() *expression.Catalog { return catalog }
