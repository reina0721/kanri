package binding

import (
	"errors"
	"fmt"
	"go/token"
	"strings"

	"github.com/go-playground/validator/v10"
	"github.com/reina0721/kanri/backend/extensions/platform/validation/api"
)

type Rules struct {
	rules  []api.Rule
	frozen bool
}

func (r *Rules) RuleID(rule api.Rule) string { return rule.ID }
func (r *Rules) AddRule(rule api.Rule) error {
	if r.frozen {
		return errors.New("validation rules already frozen")
	}
	if !token.IsIdentifier(rule.ID) || rule.Valid == nil {
		return errors.New("invalid validation rule")
	}
	for _, old := range r.rules {
		if old.ID == rule.ID {
			return fmt.Errorf("duplicate validation rule %q", rule.ID)
		}
	}
	r.rules = append(r.rules, rule)
	return nil
}

type Validator struct{ engine *validator.Validate }

// go-playground permits overwriting builtins. Ask it to parse a tag while
// omitting a nil test value, so discovery never invokes the rule on fake data.
func existingTag(v *validator.Validate, tag string) (exists bool) {
	defer func() {
		if failure := recover(); failure != nil {
			exists = !strings.HasPrefix(fmt.Sprint(failure), "Undefined validation function '"+tag+"'")
		}
	}()
	_ = v.Var((*string)(nil), "omitnil,"+tag)
	return true
}

func Bind(r *Rules) (Validator, error) {
	if r == nil || r.frozen {
		return Validator{}, errors.New("invalid or frozen validation rule set")
	}
	v := validator.New(validator.WithRequiredStructEnabled())
	for _, rule := range r.rules {
		if existingTag(v, rule.ID) {
			return Validator{}, fmt.Errorf("validation rule %q is already registered", rule.ID)
		}
		if err := v.RegisterValidation(rule.ID, func(f validator.FieldLevel) bool { return rule.Valid(f.Field()) }); err != nil {
			return Validator{}, fmt.Errorf("register validation rule %q: %w", rule.ID, err)
		}
	}
	r.frozen = true
	return Validator{v}, nil
}
func (v Validator) ValidDTO(dto any, fields ...string) bool {
	if len(fields) > 0 {
		return v.engine.StructPartial(dto, fields...) == nil
	}
	return v.engine.Struct(dto) == nil
}
func (v Validator) ValidHexColor(value string) bool { return v.engine.Var(value, "hexcolor") == nil }
