package api

import "reflect"

// Rule binds a named application predicate to the DTO validator of one host.
type Rule = struct {
	ID    string
	Valid func(reflect.Value) bool
}

type Rules interface{ AddRule(Rule) error }
