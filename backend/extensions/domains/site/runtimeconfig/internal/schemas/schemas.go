// Package schemas provides pure, storage-free runtimecfg schema collection,
// identifier validation, value constraint checking, and sensitive field redaction.
package schemas

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/api"
)

// RedactedSentinel masks sensitive field values in admin read responses.
const RedactedSentinel = "********"

// ValidationIssue describes a domain-level schema validation failure without HTTP presentation text.
type ValidationIssue struct {
	Field  string
	Code   string
	Params map[string]any
}

// ValidNamespace reports whether ns is a safe lowercase dotted namespace identifier.
func ValidNamespace(ns string) bool {
	if len(ns) == 0 || len(ns) > 64 {
		return false
	}
	if ns[0] < 'a' || ns[0] > 'z' {
		return false
	}
	prevDot := false
	for i := 0; i < len(ns); i++ {
		c := ns[i]
		isAlpha := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if isAlpha || isDigit || c == '_' || c == '-' {
			prevDot = false
			continue
		}
		if c == '.' && !prevDot && i < len(ns)-1 {
			prevDot = true
			continue
		}
		return false
	}
	return true
}

// ValidFlagKey reports whether key is a safe lowercase feature flag identifier.
func ValidFlagKey(key string) bool {
	if len(key) == 0 || len(key) > 64 {
		return false
	}
	if key[0] < 'a' || key[0] > 'z' {
		return false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' && c != '-' && c != '.' {
			return false
		}
	}
	return !strings.HasSuffix(key, ".")
}

// Schemas collects declarative namespace schemas contributed via slot "runtimecfg.schemas@1".
type Schemas struct {
	seen  map[string]bool
	items []runtimecfg.SchemaSpec
}

// NewSchemas constructs an empty schema slot receiver for assembly.
func NewSchemas() *Schemas {
	return &Schemas{seen: map[string]bool{}}
}

// Namespace returns the stable slot contribution identity required by extcatalog.
func (*Schemas) Namespace(spec runtimecfg.SchemaSpec) string {
	return spec.Namespace
}

// AddSchema validates and registers one schema contribution.
func (s *Schemas) AddSchema(spec runtimecfg.SchemaSpec) error {
	if !ValidNamespace(spec.Namespace) {
		return fmt.Errorf("invalid runtimecfg schema namespace %q", spec.Namespace)
	}
	if s.seen[spec.Namespace] {
		return fmt.Errorf("duplicate runtimecfg schema namespace %q", spec.Namespace)
	}
	fieldSeen := make(map[string]bool, len(spec.Fields))
	for _, f := range spec.Fields {
		if strings.TrimSpace(f.Key) == "" {
			return fmt.Errorf("schema %q contains empty field key", spec.Namespace)
		}
		if fieldSeen[f.Key] {
			return fmt.Errorf("schema %q contains duplicate field %q", spec.Namespace, f.Key)
		}
		if !validFieldType(f.Type) {
			return fmt.Errorf("schema %q field %q has unsupported type %q", spec.Namespace, f.Key, f.Type)
		}
		fieldSeen[f.Key] = true
	}
	s.seen[spec.Namespace] = true
	s.items = append(s.items, cloneSchema(spec))
	return nil
}

// Snapshot returns a sorted copy of registered schemas including built-in defaults.
func (s *Schemas) Snapshot() []runtimecfg.SchemaSpec {
	out := make([]runtimecfg.SchemaSpec, 0, len(s.items)+1)
	hasSecurityHeaders := false
	if s != nil {
		for _, item := range s.items {
			if item.Namespace == "security.headers" {
				hasSecurityHeaders = true
			}
			out = append(out, cloneSchema(item))
		}
	}
	if !hasSecurityHeaders {
		out = append(out, DefaultSecurityHeadersSchema())
	}
	slices.SortFunc(out, func(a, b runtimecfg.SchemaSpec) int {
		return strings.Compare(a.Namespace, b.Namespace)
	})
	return out
}

// Lookup finds the schema spec for namespace, falling back to built-in defaults.
func (s *Schemas) Lookup(namespace string) (runtimecfg.SchemaSpec, bool) {
	if s != nil {
		for _, item := range s.items {
			if item.Namespace == namespace {
				return cloneSchema(item), true
			}
		}
	}
	if namespace == "security.headers" {
		return DefaultSecurityHeadersSchema(), true
	}
	return runtimecfg.SchemaSpec{}, false
}

// DefaultSecurityHeadersSchema declares the built-in schema for "security.headers".
func DefaultSecurityHeadersSchema() runtimecfg.SchemaSpec {
	defaults := api.DefaultSecurityHeadersPolicy()
	return runtimecfg.SchemaSpec{
		Namespace: "security.headers",
		Owner:     "domains.runtimeconfig",
		Fields: []runtimecfg.FieldSpec{
			{
				Key:            "enabled",
				Type:           runtimecfg.TypeBool,
				Default:        defaults.Enabled,
				HotReload:      true,
				DescriptionKey: "security.headers.enabled",
			},
			{
				Key:            "hsts",
				Type:           runtimecfg.TypeString,
				Default:        defaults.HSTS,
				HotReload:      true,
				DescriptionKey: "security.headers.hsts",
			},
			{
				Key:            "frameOptions",
				Type:           runtimecfg.TypeString,
				Default:        defaults.FrameOptions,
				Enum:           []string{"DENY", "SAMEORIGIN", ""},
				HotReload:      true,
				DescriptionKey: "security.headers.frame_options",
			},
			{
				Key:            "referrerPolicy",
				Type:           runtimecfg.TypeString,
				Default:        defaults.ReferrerPolicy,
				HotReload:      true,
				DescriptionKey: "security.headers.referrer_policy",
			},
			{
				Key:            "permissionsPolicy",
				Type:           runtimecfg.TypeString,
				Default:        defaults.PermissionsPolicy,
				HotReload:      true,
				DescriptionKey: "security.headers.permissions_policy",
			},
		},
	}
}

// DefaultValues builds the default map from a SchemaSpec.
func DefaultValues(spec runtimecfg.SchemaSpec) map[string]any {
	out := make(map[string]any, len(spec.Fields))
	for _, f := range spec.Fields {
		out[f.Key] = f.Default
	}
	return out
}

// ValidateValues validates submitted values strictly against spec and returns normalized values.
func ValidateValues(spec runtimecfg.SchemaSpec, incoming map[string]any, existing map[string]any) (map[string]any, []ValidationIssue) {
	if incoming == nil {
		return nil, []ValidationIssue{{
			Field: "values",
			Code:  "validation.required",
		}}
	}
	fieldMap := make(map[string]runtimecfg.FieldSpec, len(spec.Fields))
	for _, f := range spec.Fields {
		fieldMap[f.Key] = f
	}
	var issues []ValidationIssue
	normalized := make(map[string]any, len(incoming))
	keys := make([]string, 0, len(incoming))
	for k := range incoming {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	for _, k := range keys {
		rawVal := incoming[k]
		fieldSpec, ok := fieldMap[k]
		if !ok {
			issues = append(issues, ValidationIssue{
				Field: "values." + k,
				Code:  "validation.unknown_field",
			})
			continue
		}
		if fieldSpec.Sensitive {
			if s, ok := rawVal.(string); ok && s == RedactedSentinel {
				if prev, exists := existing[k]; exists {
					normalized[k] = prev
				}
				continue
			}
		}
		val, issue := validateFieldValue(fieldSpec, rawVal)
		if issue != nil {
			issues = append(issues, *issue)
			continue
		}
		normalized[k] = val
	}
	if len(issues) > 0 {
		return nil, issues
	}
	return normalized, nil
}

// RedactSensitive replaces non-empty sensitive fields with RedactedSentinel for read responses.
func RedactSensitive(spec runtimecfg.SchemaSpec, values map[string]any) map[string]any {
	out := api.CloneValues(values)
	for _, f := range spec.Fields {
		if !f.Sensitive {
			continue
		}
		if v, exists := out[f.Key]; exists && v != nil {
			if s, ok := v.(string); ok && s == "" {
				continue
			}
			out[f.Key] = RedactedSentinel
		}
	}
	return out
}

func validateFieldValue(spec runtimecfg.FieldSpec, raw any) (any, *ValidationIssue) {
	fieldPath := "values." + spec.Key
	switch spec.Type {
	case runtimecfg.TypeBool:
		b, ok := raw.(bool)
		if !ok {
			return nil, &ValidationIssue{Field: fieldPath, Code: "validation.invalid_type"}
		}
		return b, nil
	case runtimecfg.TypeInt:
		n, ok := asFloat64(raw)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n {
			return nil, &ValidationIssue{Field: fieldPath, Code: "validation.invalid_integer"}
		}
		if issue := checkBounds(fieldPath, n, spec.Min, spec.Max); issue != nil {
			return nil, issue
		}
		return int64(n), nil
	case runtimecfg.TypeFloat:
		n, ok := asFloat64(raw)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, &ValidationIssue{Field: fieldPath, Code: "validation.invalid_number"}
		}
		if issue := checkBounds(fieldPath, n, spec.Min, spec.Max); issue != nil {
			return nil, issue
		}
		return n, nil
	case runtimecfg.TypeString:
		s, ok := raw.(string)
		if !ok {
			return nil, &ValidationIssue{Field: fieldPath, Code: "validation.invalid_type"}
		}
		if len(spec.Enum) > 0 && !slices.Contains(spec.Enum, s) {
			return nil, &ValidationIssue{
				Field:  fieldPath,
				Code:   "validation.invalid_enum",
				Params: map[string]any{"allowed": spec.Enum},
			}
		}
		return s, nil
	case runtimecfg.TypeDuration:
		s, ok := raw.(string)
		if !ok {
			return nil, &ValidationIssue{Field: fieldPath, Code: "validation.invalid_type"}
		}
		if _, err := time.ParseDuration(s); err != nil {
			return nil, &ValidationIssue{Field: fieldPath, Code: "validation.invalid_duration"}
		}
		return s, nil
	case runtimecfg.TypeStringList:
		list, err := asStringList(raw)
		if err != nil {
			return nil, &ValidationIssue{Field: fieldPath, Code: "validation.invalid_type"}
		}
		return list, nil
	case runtimecfg.TypeJSON:
		return raw, nil
	default:
		return nil, &ValidationIssue{Field: fieldPath, Code: "validation.invalid_type"}
	}
}

func checkBounds(fieldPath string, n float64, minVal, maxVal *float64) *ValidationIssue {
	if minVal != nil && n < *minVal {
		return &ValidationIssue{
			Field:  fieldPath,
			Code:   "validation.out_of_range",
			Params: map[string]any{"min": *minVal},
		}
	}
	if maxVal != nil && n > *maxVal {
		return &ValidationIssue{
			Field:  fieldPath,
			Code:   "validation.out_of_range",
			Params: map[string]any{"max": *maxVal},
		}
	}
	return nil
}

func asFloat64(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case int32:
		return float64(x), true
	default:
		return 0, false
	}
}

func asStringList(v any) ([]string, error) {
	switch arr := v.(type) {
	case []string:
		return slices.Clone(arr), nil
	case []any:
		out := make([]string, 0, len(arr))
		for _, item := range arr {
			s, ok := item.(string)
			if !ok {
				return nil, errors.New("non-string element")
			}
			out = append(out, s)
		}
		return out, nil
	default:
		return nil, errors.New("not a string array")
	}
}

func validFieldType(t runtimecfg.FieldType) bool {
	switch t {
	case runtimecfg.TypeBool,
		runtimecfg.TypeInt,
		runtimecfg.TypeFloat,
		runtimecfg.TypeString,
		runtimecfg.TypeDuration,
		runtimecfg.TypeStringList,
		runtimecfg.TypeJSON:
		return true
	default:
		return false
	}
}

func cloneSchema(spec runtimecfg.SchemaSpec) runtimecfg.SchemaSpec {
	cp := runtimecfg.SchemaSpec{
		Namespace: spec.Namespace,
		Owner:     spec.Owner,
		Fields:    make([]runtimecfg.FieldSpec, len(spec.Fields)),
	}
	for i, f := range spec.Fields {
		fc := f
		if f.Min != nil {
			m := *f.Min
			fc.Min = &m
		}
		if f.Max != nil {
			m := *f.Max
			fc.Max = &m
		}
		if len(f.Enum) > 0 {
			fc.Enum = slices.Clone(f.Enum)
		}
		cp.Fields[i] = fc
	}
	return cp
}
