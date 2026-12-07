package pattern

import (
	"strings"
	"testing"
)

func TestBlockPatternClassification(t *testing.T) {
	for _, tc := range []struct {
		pattern     string
		valid, safe bool
	}{
		{strings.Repeat("a?", 25), true, true}, {strings.Repeat("a?", 26), true, false},
		{"(?i-i:a)", true, true}, {"(a*)*(?>c)", true, false}, {"(?>c)", false, false},
		{"番組", true, true}, {`cat(?=fish)`, true, true}, {`(?<=part)2`, true, true}, {`(?<letter>a)\k<letter>`, true, true},
		{`[+?*]{1,3}?`, true, true}, {`\(v2\)\+`, true, true}, {`(a{2}b){3}`, true, false},
		{`(?:A{1,2})?B`, true, false}, {`ab{2}c{3}`, true, true}, {"(", false, false}, {"[z-a]", false, false},
	} {
		v, s := (Classifier{}).Classify(tc.pattern)
		if v != tc.valid || s != tc.safe {
			t.Errorf("%q: valid=%t safe=%t", tc.pattern, v, s)
		}
	}
}
