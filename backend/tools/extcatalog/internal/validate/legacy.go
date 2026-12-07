package validate

import (
	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/tools/extcatalog/internal/scan"
	"reflect"
	"strings"
)

// Only format 1 infers a sink, grouped inputs and the order of register results.
func legacyUnit(d spi.Declaration, importPath string, register scan.Function, scoped bool, records recordTypes, mismatch func(string)) Unit {
	expected := len(d.Requires) + len(d.Contributes) + len(d.Accepts)
	if d.Load != "" {
		expected++
	}
	var fields []scan.Field
	if len(d.Requires) > 1 && len(register.Params) > 0 {
		last := register.Params[len(register.Params)-1]
		candidate := records.fields[strings.TrimPrefix(last.Code, "*")]
		grouped := expected - len(d.Requires) + 1
		sinkType := reflect.TypeFor[spi.UnitSink]()
		hasUnitSink := register.Params[0].Code == scan.Alias(sinkType.PkgPath())+"."+sinkType.Name()
		if len(candidate) == len(d.Requires) && (len(register.Params) == grouped || len(register.Params) == grouped+1 && (len(register.Params) != expected || hasUnitSink)) {
			fields = candidate
			expected = grouped
		}
	}
	sink := len(register.Params) == expected+1
	if !sink && len(register.Params) != expected {
		mismatch("register parameters do not match declared inputs")
	}
	if len(register.Results) != len(d.Provides)+1 || register.Results[len(register.Results)-1].Code != "error" {
		mismatch("register results do not match declared capabilities and final error")
	}
	return Unit{Declaration: d, Import: importPath, Register: register, Sink: sink, ScopedConfig: scoped, DependencyFields: fields}
}
