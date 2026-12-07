// Package runtimecfg defines vendor-neutral contracts for dynamic console-editable
// runtime configuration namespaces, declarative schema registration, and runtime
// feature flag evaluation with rollout bucketing and kill-switch support.
package runtimecfg

import (
	"context"
	"encoding/json"
)

// FieldType constrains the scalar or structured type of a dynamic console setting.
type FieldType string

const (
	TypeBool       FieldType = "bool"
	TypeInt        FieldType = "int"
	TypeFloat      FieldType = "float"
	TypeString     FieldType = "string"
	TypeDuration   FieldType = "duration"
	TypeStringList FieldType = "string_list"
	TypeJSON       FieldType = "json"
)

// FieldSpec describes one console-editable setting field within a namespace.
type FieldSpec struct {
	Key            string    `json:"key"`
	Type           FieldType `json:"type"`
	Default        any       `json:"default"`
	Min            *float64  `json:"min,omitempty"`
	Max            *float64  `json:"max,omitempty"`
	Enum           []string  `json:"enum,omitempty"`
	Sensitive      bool      `json:"sensitive,omitempty"`
	HotReload      bool      `json:"hotReload"`
	DescriptionKey string    `json:"descriptionKey,omitempty"`
}

// SchemaSpec is contributed passively by domain/platform leaves to slot
// "runtimecfg.schemas@1" so the admin console can render forms and validate edits.
type SchemaSpec struct {
	Namespace string      `json:"namespace"`
	Owner     string      `json:"owner"`
	Fields    []FieldSpec `json:"fields"`
}

// SchemaSink collects namespace schemas during assembly.
type SchemaSink interface {
	AddSchema(SchemaSpec) error
}

// Reader reads dynamic configuration namespaces with bounded caching.
type Reader interface {
	GetRaw(ctx context.Context, namespace string) (raw []byte, version int64, found bool, err error)
}

// Load overlays the persisted JSON document for namespace onto defaults.
// When r is nil or the namespace has no persisted overrides, defaults are returned unchanged.
func Load[T any](ctx context.Context, r Reader, namespace string, defaults T) (T, int64, error) {
	if r == nil || namespace == "" {
		return defaults, 0, nil
	}
	raw, version, found, err := r.GetRaw(ctx, namespace)
	if err != nil || !found || len(raw) == 0 {
		return defaults, version, err
	}
	out := defaults
	if err := json.Unmarshal(raw, &out); err != nil {
		return defaults, version, err
	}
	return out, version, nil
}

// FlagSubject identifies the evaluation target for a runtime feature flag.
type FlagSubject struct {
	AccountID string
	UID       int64
	Roles     []string
	Anonymous bool
}

// FlagResult captures the deterministic evaluation result for a feature flag.
type FlagResult struct {
	Key          string `json:"key"`
	Enabled      bool   `json:"enabled"`
	Reason       string `json:"reason"`
	KillSwitched bool   `json:"killSwitched,omitempty"`
	Variant      string `json:"variant,omitempty"`
}

// FlagEvaluator evaluates runtime feature flags by UID/account hash rollout,
// role match, explicit allow/deny list, or emergency kill-switch.
type FlagEvaluator interface {
	Evaluate(ctx context.Context, key string, subject FlagSubject) (FlagResult, error)
}

// IsEnabled is a nil-safe helper returning the flag decision or defaultEnabled on absence/error.
func IsEnabled(ctx context.Context, eval FlagEvaluator, key string, subject FlagSubject, defaultEnabled bool) bool {
	if eval == nil || key == "" {
		return defaultEnabled
	}
	res, err := eval.Evaluate(ctx, key, subject)
	if err != nil || res.Reason == "not_found" {
		return defaultEnabled
	}
	return res.Enabled
}
