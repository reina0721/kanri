package validate

import (
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/tools/extcatalog/internal/scan"
)

func TestPreflightDescribesMissingSelectionAndSymbols(t *testing.T) {
	p := spi.Profile{Format: 1, ID: "portable", Selected: []string{"system.work"}}
	input := scan.Inputs{Profile: p}
	region := scan.Region{Active: map[string]bool{"": true}}
	plan, err := PlanFor(input, region)
	if err != nil || !strings.Contains(plan.Diagnostic, "system.work") {
		t.Fatalf("missing owner: %+v, %v", plan, err)
	}
	input.Leaves = []scan.Leaf{{Path: "ext/system/work", Manifest: spi.Manifest{Format: 1, ID: "system.work", Version: spi.Version{Major: 1}, SPI: spi.Span{Major: 1}, Units: []spi.Declaration{{ID: "system.work", Register: "Missing"}}}}}
	plan, err = PlanFor(input, region)
	if err != nil || !strings.Contains(plan.Diagnostic, "Missing") {
		t.Fatalf("missing symbol: %+v, %v", plan, err)
	}
	input.Leaves[0].Manifest.Units[0].Requires = []spi.Need{{Name: "invalid", Range: spi.Span{Major: 1, MinMinor: 2, MaxMinor: 1}}}
	if _, err := PlanFor(input, region); err == nil || !strings.Contains(err.Error(), "invalid") {
		t.Fatalf("invalid version accepted: %v", err)
	}
}
