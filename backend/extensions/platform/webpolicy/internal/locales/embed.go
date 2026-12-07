package locales

import (
	"embed"

	"github.com/reina0721/kanri/backend/contracts/expression"
)

//go:embed *.json
var files embed.FS

var catalog = expression.LazyCatalog("http,admission", files)

// Catalog returns webpolicy's leaf-owned i18n catalog for http.* and admission.* codes.
func Catalog() *expression.Catalog { return catalog }
