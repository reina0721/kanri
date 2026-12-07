package pattern

import "regexp"

// Keep escapes, character classes, group prefixes and lazy quantifiers together.
// The final alternative always consumes one character, including a newline.
var blockToken = regexp.MustCompile(`(?s)\\.|\[(?:\\.|[^\\\]])*(?:\]|$)|\(\?(?:[:=!]|<[=!]|<[^>]+>|[ims-]+:)?|(?:[?*+]|\{[0-9]+(?:,[0-9]*)?\})\??|[^\\[()+*?{]+|.`)

func repetitions(pattern string) (valid, safe bool) {
	// Track repetitions on the source tokens because syntax.Parse optimizes its tree.
	var smallGroups [16]bool // Requests allow at most 30 UTF-16 code units.
	groupHasRepeat := smallGroups[:1]
	atomHasRepeat, repeats := false, 0
	for len(pattern) > 0 {
		token := blockToken.FindString(pattern)
		pattern = pattern[len(token):]
		switch token[0] {
		case '(':
			if token == "(?" {
				return false, false
			}
			groupHasRepeat = append(groupHasRepeat, false)
			atomHasRepeat = false
		case ')':
			last := len(groupHasRepeat) - 1
			if last == 0 {
				return false, false
			}
			atomHasRepeat = groupHasRepeat[last]
			groupHasRepeat = groupHasRepeat[:last]
			groupHasRepeat[last-1] = groupHasRepeat[last-1] || atomHasRepeat
		case '*', '+', '?', '{':
			if token == "{" {
				atomHasRepeat = false
				continue
			}
			repeats++
			if atomHasRepeat || repeats > 25 {
				return true, false
			}
			groupHasRepeat[len(groupHasRepeat)-1], atomHasRepeat = true, true
		default:
			atomHasRepeat = false
		}
	}
	return true, true
}
