package accounts

import (
	"math"
	"reflect"
)

type Rule = struct {
	ID    string
	Valid func(reflect.Value) bool
}
type Rules interface{ AddRule(Rule) error }

func RegisterIdentifier(out Rules) error {
	return out.AddRule(Rule{
		ID: "uid",
		Valid: func(field reflect.Value) bool {
			if field.Kind() != reflect.Float32 && field.Kind() != reflect.Float64 {
				return false
			}
			id := field.Float()
			return id > 0 && id <= float64(int64(1<<53-1)) && math.Trunc(id) == id
		},
	})
}
