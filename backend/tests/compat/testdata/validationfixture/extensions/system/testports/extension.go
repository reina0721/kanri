package testports

import (
	"errors"

	"github.com/reina0721/kanri/backend/extensions/assemble"
)

type Validator interface {
	ValidDTO(any, ...string) bool
	ValidHexColor(string) bool
}
type Classifier interface{ Classify(string) (bool, bool) }
type Ports struct {
	Validator Validator
	Patterns  Classifier
}

func Capture(s *assemble.Scope) (Ports, error) {
	v, err := assemble.Require[Validator](s, "validation.dto", 1)
	if err != nil {
		return Ports{}, err
	}
	p, err := assemble.Require[Classifier](s, "patterncheck.classifier", 1)
	if err != nil {
		return Ports{}, err
	}
	return Ports{Validator: v, Patterns: p}, nil
}

// Register is replaced only at the terminal observation point by the test's own closure.
func Register(v Validator, p Classifier) error { return errors.New("test port receiver missing") }
