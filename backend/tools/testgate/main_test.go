package main

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

func TestEventAccounting(t *testing.T) {
	start := `{"Action":"start","Package":"p"}
{"Action":"run","Package":"p","Test":"T"}
{"Action":"output","Package":"p","Output":"private test output"}
`
	end := `{"Action":"pass","Package":"p","Test":"T"}
{"Action":"pass","Package":"p"}`
	empty := `{"Action":"start","Package":"empty"}
{"Action":"output","Package":"empty","Output":"?   \tempty\t[no test files]\n"}
{"Action":"skip","Package":"empty"}
`
	for _, tc := range []struct {
		name, input string
		pass        bool
	}{
		{"complete", start + end, true}, {"test-skip", start + strings.Replace(end, "pass", "skip", 1), false},
		{"test-fail", start + strings.Replace(end, "pass", "fail", 1), false}, {"truncated", start, false},
		{"no-test-files-alongside-tests", empty + start + end, true},
		{"only-no-test-files", empty, false},
		{"unexplained-package-skip", strings.Replace(empty, "[no test files]", "other reason", 1) + start + end, false},
		{"named-skip-alongside-empty-package", empty + start + strings.Replace(end, "pass", "skip", 1), false},
		{"empty-package", `{"Action":"start","Package":"p"} {"Action":"skip","Package":"p"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			err := verify(strings.NewReader(tc.input), &out)
			if (err == nil) != tc.pass || strings.Contains(out.String(), "private") {
				t.Fatalf("err=%v evidence=%s", err, out.String())
			}
		})
	}
}

func TestShortTierAllowsExplicitSkipsWhenOtherTestsPass(t *testing.T) {
	input := `{"Action":"start","Package":"p"}
{"Action":"run","Package":"p","Test":"Static"}
{"Action":"pass","Package":"p","Test":"Static"}
{"Action":"run","Package":"p","Test":"ColdBuild"}
{"Action":"skip","Package":"p","Test":"ColdBuild"}
{"Action":"pass","Package":"p"}`
	var out bytes.Buffer
	if err := verifyMode(strings.NewReader(input), &out, true); err != nil {
		t.Fatalf("expected short mode to allow cold-build skip when static test passes: %v", err)
	}
	allSkipped := `{"Action":"start","Package":"p"}
{"Action":"run","Package":"p","Test":"ColdBuild"}
{"Action":"skip","Package":"p","Test":"ColdBuild"}
{"Action":"pass","Package":"p"}`
	out.Reset()
	if err := verifyMode(strings.NewReader(allSkipped), &out, true); err == nil {
		t.Fatal("expected short mode to fail when zero tests passed")
	}
}

func TestCollectAutoInputsNormalizesLeaves(t *testing.T) {
	inputs, err := collectAutoInputs(".", runOptions{
		leaves:  []string{"domains/site/secrets", "extensions/domains/video/tags"},
		changed: []string{"backend/extensions/catalog/serverfull/profile.json"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"extensions/domains/site/secrets/extension.json",
		"extensions/domains/video/tags/extension.json",
		"backend/extensions/catalog/serverfull/profile.json",
	}
	if strings.Join(inputs, ",") != strings.Join(want, ",") {
		t.Fatalf("inputs = %v, want %v", inputs, want)
	}
}

func TestOrthogonalSubprocessOutcomeNeverMasksTimeoutExitZero(t *testing.T) {
	trappedTimeout := SubprocessOutcome{TimedOut: true, ExitCode: 0}
	if !trappedTimeout.Failed() {
		t.Fatal("expected timed-out process with exitCode=0 to be marked Failed")
	}
	facts := trappedTimeout.FormatFacts()
	if !strings.Contains(facts, "timedOut=true") || !strings.Contains(facts, "exitCode=0") {
		t.Fatalf("expected independent timeout and exitCode facts, got %q", facts)
	}

	nominal := SubprocessOutcome{ExitCode: 0}
	if nominal.Failed() {
		t.Fatalf("nominal exit 0 should not fail: %+v", nominal)
	}
}

func TestCollectDescendantsAndTaskkillOrder(t *testing.T) {
	raw := "100 1\n200 100\n201 100\n300 200\n999 50\n100 300\n"
	rows := ParsePidPpidLines(raw)
	desc := CollectDescendants(100, rows)
	if !slices.Equal(desc, []int{200, 201, 300}) {
		t.Fatalf("descendants = %v, want [200 201 300]", desc)
	}
	kills := TaskkillArgLists(100, desc)
	if len(kills) != 4 || kills[0][1] != "100" || kills[3][1] != "300" {
		t.Fatalf("unexpected taskkill invocation sequence: %v", kills)
	}
}
