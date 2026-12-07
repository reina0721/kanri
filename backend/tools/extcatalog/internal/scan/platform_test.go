package scan

import (
	"bytes"
	"go/format"
	"testing"
)

func TestNegatedRegionSurvivesGoFormatting(t *testing.T) {
	platforms := Platforms{
		OS:    map[string]bool{"linux": true, "windows": true},
		Arch:  map[string]bool{"amd64": true},
		Pairs: map[string]bool{"linux/amd64": true, "windows/amd64": true},
	}
	conditions := []string{"!windows", "!(!windows) && amd64"}
	regions, err := platforms.Regions(conditions)
	if err != nil || len(regions) != 2 {
		t.Fatal(regions, err)
	}
	for _, r := range regions {
		source, err := format.Source([]byte("//go:build " + r.Expr + "\n\npackage example\n"))
		if err != nil {
			t.Fatal(err)
		}
		line, _, _ := bytes.Cut(source, []byte("\n"))
		expr, err := parseConstraint(string(bytes.TrimPrefix(line, []byte("//go:build "))))
		if err != nil {
			t.Fatalf("Go rewrote region %q to invalid directive %q: %v", r.Expr, line, err)
		}
		for _, os := range []string{"linux", "windows"} {
			target := Target{OS: os, Arch: "amd64"}
			if got, want := expr.Eval(target.matches), r.Active["!windows"] == (os != "windows"); got != want {
				t.Fatalf("%s selects %s=%t, want %t", os, line, got, want)
			}
		}
	}
}
