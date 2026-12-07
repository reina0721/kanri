package storage

import "strings"

// IsKeyLocked evaluates Stalwart-style localKeys patterns (supporting `*` wildcard
// and `!` negation exclusions, processed in order with last matching rule winning).
//
// Examples:
//   - "stores.*" locks all stores
//   - "stores.*", "!stores.temp-*" locks all stores except IDs starting with "temp-"
//   - "roles.config" locks the control-plane config role
//   - "bindings.domains.spaces" locks domain override for domains.spaces
func IsKeyLocked(localKeys []string, key string) bool {
	key = strings.TrimSpace(key)
	if key == "" || len(localKeys) == 0 {
		return false
	}
	locked := false
	for _, raw := range localKeys {
		pat := strings.TrimSpace(raw)
		if pat == "" {
			continue
		}
		negate := false
		if strings.HasPrefix(pat, "!") {
			negate = true
			pat = strings.TrimSpace(pat[1:])
		}
		if pat == "" {
			continue
		}
		if globMatch(pat, key) {
			locked = !negate
		}
	}
	return locked
}

func globMatch(pattern, s string) bool {
	if pattern == "*" {
		return true
	}
	pi, si := 0, 0
	starIdx, matchIdx := -1, 0
	for si < len(s) {
		if pi < len(pattern) && (pattern[pi] == '?' || pattern[pi] == s[si]) {
			pi++
			si++
		} else if pi < len(pattern) && pattern[pi] == '*' {
			starIdx = pi
			matchIdx = si
			pi++
		} else if starIdx != -1 {
			pi = starIdx + 1
			matchIdx++
			si = matchIdx
		} else {
			return false
		}
	}
	for pi < len(pattern) && pattern[pi] == '*' {
		pi++
	}
	return pi == len(pattern)
}
