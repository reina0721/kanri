package dependency

import (
	"errors"
	"strings"
)

// Descriptor belongs to the selected adapter. The metrics exporter may retain a
// previous operation label for its already-deployed dashboards.
type Descriptor struct{ Purpose string }

const MaxOperations = 64

func ValidName(name string) bool {
	if len(name) == 0 || len(name) > 48 || name[0] < 'a' || name[0] > 'z' {
		return false
	}
	return strings.IndexFunc(name, func(c rune) bool { return (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '.' && c != '-' }) < 0
}

type Factory interface {
	Open(Descriptor, Policy) (Gate, error)
}

func Open(f Factory, d Descriptor, p Policy) (Gate, error) {
	if f != nil {
		return f.Open(d, p)
	}
	if p != (Policy{}) {
		return nil, errors.New("configured dependency budget requires a gate provider")
	}
	return nil, nil
}
