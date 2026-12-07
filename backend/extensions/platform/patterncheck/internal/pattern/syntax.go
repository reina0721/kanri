package pattern

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dlclark/regexp2/v2/syntax"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
)

type Classifier struct{ Observer telemetry.Observer }

func (c Classifier) Classify(value string) (valid, safe bool) {
	if c.Observer == nil {
		return classify(value)
	}
	start := time.Now()
	valid, safe = classify(value)
	outcome := "within"
	switch {
	case len(value) > 120 || (valid && !safe):
		// Existing block writes admit at most 30 UTF-16 code units and check
		// the repetition budget. Tag search also accepts longer patterns.
		outcome = "over"
	case !valid:
		outcome = "unknown"
	}
	telemetry.RecordWork(context.Background(), c.Observer, "regexp", outcome, time.Since(start))
	return valid, safe
}

func classify(pattern string) (valid, safe bool) {
	// The ECMAScript parser has no operators to interpret in literal text.
	// Avoid allocating its syntax tree for ordinary (including long) tag names.
	if !strings.ContainsAny(pattern, `\.^$*+?()[]{}|`) && utf8.ValidString(pattern) {
		return true, true
	}
	if _, err := syntax.Parse(pattern, syntax.ParseOptions{RegexOptions: syntax.ECMAScript}); err != nil {
		return false, false
	}
	if !strings.ContainsAny(pattern, "()?+*{") {
		return true, true
	}
	return repetitions(pattern)
}
