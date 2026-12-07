package pattern

import (
	"context"
	"github.com/reina0721/kanri/backend/contracts/infra/telemetry"
	"strings"
	"testing"
)

type recorder struct {
	telemetry.Observer
	samples []telemetry.Sample
}

func (r *recorder) Record(_ context.Context, s telemetry.Sample) { r.samples = append(r.samples, s) }
func TestClassifierObservesOnceWithoutChangingSyntaxOrSafety(t *testing.T) {
	r := new(recorder)
	c := Classifier{Observer: r}
	for _, tc := range []struct {
		p, outcome  string
		valid, safe bool
	}{
		{"短い名前", "within", true, true},
		{strings.Repeat("x", 121), "over", true, true},
		{strings.Repeat("x?", 26), "over", true, false},
		{"[", "unknown", false, false},
	} {
		n := len(r.samples)
		valid, safe := c.Classify(tc.p)
		if valid != tc.valid || safe != tc.safe || len(r.samples) != n+1 {
			t.Fatal(valid, safe, n)
		}
		s := r.samples[n]
		if s.Signal != "input.work" || s.Operation != "regexp" || s.Outcome != tc.outcome {
			t.Fatal(s)
		}
	}
	literal := strings.Repeat("長いタグ", 80)
	if a := testing.AllocsPerRun(30, func() { (Classifier{}).Classify(literal) }); a != 0 {
		t.Fatalf("literal syntax allocations %v", a)
	}
}
