// Package locale negotiates request-level BCP-47 locales purely from HTTP headers and query parameters.
package locale

import (
	"net/http"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/transport"
	"golang.org/x/text/language"
)

// Middleware resolves the ordered BCP-47 locale preference chain for each request:
//  1. Explicit ?locale= query parameter (when valid BCP-47)
//  2. Accept-Language header tags sorted by quality weight
//  3. Canonical parent fallbacks and hard fallback to "en" (Decision D2)
//
// This middleware is 100% stateless and performs zero DB or session lookups.
func Middleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			chain := Negotiate(r.URL.Query().Get("locale"), r.Header.Get("Accept-Language"))
			next.ServeHTTP(w, r.WithContext(transport.WithAcceptedLocales(r.Context(), chain)))
		})
	}
}

// Negotiate parses an optional explicit locale override and an Accept-Language
// header into a deduplicated, canonical BCP-47 fallback chain ending in "en".
func Negotiate(explicit, acceptHeader string) []string {
	var out []string
	appendTag := func(tag language.Tag) {
		if tag == language.Und {
			return
		}
		for _, candidate := range canonicalChain(tag) {
			if candidate != "" && !slices.Contains(out, candidate) {
				out = append(out, candidate)
			}
		}
	}
	if raw := strings.TrimSpace(explicit); raw != "" {
		if tag, err := language.Parse(strings.ReplaceAll(raw, "_", "-")); err == nil {
			appendTag(tag)
		}
	}
	if raw := strings.TrimSpace(acceptHeader); raw != "" {
		if tags, _, err := language.ParseAcceptLanguage(raw); err == nil {
			for _, tag := range tags {
				appendTag(tag)
			}
		}
	}
	if !slices.Contains(out, transport.DefaultLocale) {
		out = append(out, transport.DefaultLocale)
	}
	return out
}

func canonicalChain(tag language.Tag) []string {
	base, baseConf := tag.Base()
	if baseConf == language.No {
		return nil
	}
	script, scriptConf := tag.Script()
	region, regionConf := tag.Region()
	lang := base.String()
	// Chinese script normalization: zh-CN/zh-SG -> zh-Hans, zh-TW/zh-HK/zh-MO -> zh-Hant.
	if lang == "zh" {
		if scriptConf == language.Exact {
			switch script.String() {
			case "Hans":
				return []string{"zh-Hans"}
			case "Hant":
				return []string{"zh-Hant"}
			}
		}
		if regionConf == language.Exact {
			switch region.String() {
			case "TW", "HK", "MO":
				return []string{"zh-Hant"}
			case "CN", "SG":
				return []string{"zh-Hans"}
			}
		}
		return []string{"zh-Hans"}
	}
	var chain []string
	if scriptConf == language.Exact && regionConf == language.Exact {
		chain = append(chain, lang+"-"+script.String()+"-"+region.String())
	}
	if scriptConf == language.Exact {
		chain = append(chain, lang+"-"+script.String())
	} else if regionConf == language.Exact {
		chain = append(chain, lang+"-"+region.String())
	}
	chain = append(chain, lang)
	return chain
}
