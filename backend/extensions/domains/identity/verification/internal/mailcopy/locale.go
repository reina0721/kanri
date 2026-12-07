package mailcopy

import (
	"slices"
	"strings"
)

// ResolveLocale negotiates the best supported verification mail locale from a
// prioritized BCP-47 preference list, always falling back to "en" (Decision D2).
func ResolveLocale(accepted []string) string {
	for _, raw := range accepted {
		tag := normalizeTag(raw)
		if tag == "" {
			continue
		}
		if slices.Contains(supportedLocales[:], tag) {
			return tag
		}
		// Base-language fallback (e.g., fr-CA -> fr, ja-JP -> ja).
		if base, _, ok := strings.Cut(tag, "-"); ok && slices.Contains(supportedLocales[:], base) {
			return base
		}
	}
	return "en"
}

func normalizeTag(raw string) string {
	t := strings.TrimSpace(strings.ReplaceAll(raw, "_", "-"))
	if t == "" {
		return ""
	}
	lower := strings.ToLower(t)
	switch {
	case lower == "zh" || lower == "zh-cn" || lower == "zh-sg" || strings.HasPrefix(lower, "zh-hans"):
		return "zh-Hans"
	case lower == "zh-tw" || lower == "zh-hk" || lower == "zh-mo" || strings.HasPrefix(lower, "zh-hant"):
		return "zh-Hant"
	case strings.HasPrefix(lower, "yue"):
		return "yue"
	default:
		if idx := strings.IndexByte(lower, '-'); idx > 0 {
			return lower[:idx]
		}
		return lower
	}
}
