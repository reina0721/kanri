package transport

import (
	"context"
	"net/http"
	"slices"
	"strings"
)

// DefaultLocale is the hard fallback locale when a request omits language
// preferences or requests untranslated locales (Decision D2).
const DefaultLocale = "en"

type acceptedLocalesKey struct{}

// WithAcceptedLocales attaches an ordered preference list of canonical BCP-47
// locale tags (ending with DefaultLocale) to ctx.
func WithAcceptedLocales(ctx context.Context, locales []string) context.Context {
	if len(locales) == 0 {
		return context.WithValue(ctx, acceptedLocalesKey{}, []string{DefaultLocale})
	}
	copied := slices.Clone(locales)
	return context.WithValue(ctx, acceptedLocalesKey{}, copied)
}

// AcceptedLocales returns the request's negotiated locale preference chain,
// guaranteed to contain at least DefaultLocale.
func AcceptedLocales(ctx context.Context) []string {
	if locales, ok := ctx.Value(acceptedLocalesKey{}).([]string); ok && len(locales) > 0 {
		return locales
	}
	return []string{DefaultLocale}
}

// MergeVary appends header tokens to Vary case-insensitively without duplicates
// and without clobbering existing Vary tokens (such as Origin from CORS).
func MergeVary(h http.Header, tokens ...string) {
	if h == nil || len(tokens) == 0 {
		return
	}
	seen := make(map[string]struct{})
	for _, existing := range h.Values("Vary") {
		for part := range strings.SplitSeq(existing, ",") {
			trimmed := strings.TrimSpace(part)
			if trimmed != "" {
				seen[strings.ToLower(trimmed)] = struct{}{}
			}
		}
	}
	for _, token := range tokens {
		trimmed := strings.TrimSpace(token)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		h.Add("Vary", trimmed)
	}
}
