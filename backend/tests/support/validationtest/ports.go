package validationtest

import (
	"context"

	"github.com/reina0721/kanri/backend/extensions/assemble"
	"github.com/reina0721/kanri/backend/tests/compat/testdata/validationfixture/extensions/catalog/ports"
	"github.com/reina0721/kanri/backend/tests/compat/testdata/validationfixture/extensions/system/testports"
)

// The generated providers and contribution receiver are identical for each tester.
// Only the terminal observation points at a caller-local return value.
func validationPorts() testports.Ports {
	var result testports.Ports
	c := ports.Catalog()
	install := c.NewBindings
	c.NewBindings = func(c *assemble.Catalog) {
		install(c)
		c.Bindings["system.testports.capture"] = func(s *assemble.Scope) error {
			var err error
			result, err = testports.Capture(s)
			return err
		}
	}
	if _, err := assemble.Build(context.Background(), c, nil); err != nil {
		panic(err)
	}
	return result
}
func Validator() testports.Validator { return validationPorts().Validator }
func Patterns() testports.Classifier { return validationPorts().Patterns }
