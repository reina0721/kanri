package validationtest

import (
	"os/exec"
	"testing"

	"github.com/reina0721/kanri/backend/tests/support/testcheckout"
)

func TestGeneratedValidationPorts(t *testing.T) {
	validator, patterns := Validator(), Patterns()
	type input struct {
		UID float64 `validate:"uid"`
	}
	if !validator.ValidDTO(input{UID: 1}) || validator.ValidDTO(input{UID: 0.5}) {
		t.Fatal("UID provider or validation rule is missing")
	}
	if valid, safe := patterns.Classify("hello"); !valid || !safe {
		t.Fatal("valid regular expression rejected")
	}
	if valid, safe := patterns.Classify("(a+)+"); !valid || safe {
		t.Fatal("unsafe regular expression accepted")
	}
	if valid, _ := patterns.Classify("["); valid {
		t.Fatal("invalid regular expression accepted")
	}
}

func TestValidationFixtureGeneration(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "go", "run", "./tools/extcatalog", "check", "-root", ".", "-extensions", "tests/compat/testdata/validationfixture/extensions", "-profile", "ports", "-reverse")
	cmd.Dir = "../../.."
	cmd.Env = testcheckout.BuildEnv()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture catalog is stale: %v, %s", err, out)
	}
}
