// Package formula evaluates safe, deterministic Kanri Base Formula 2.0 expressions
// powered by github.com/expr-lang/expr (MIT) with DAG cycle detection.
package formula

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/expr-lang/expr"
	"github.com/reina0721/kanri/backend/extensions/domains/library/bitable/api"
)

var (
	propCallRe = regexp.MustCompile(`prop\(\s*["']([^"']+)["']\s*\)`)
	braceRefRe = regexp.MustCompile(`\{([^{}]+)\}`)
)

// normalizeExpression rewrites Feishu/Airtable `{FieldName}` references into `prop("FieldName")`.
func normalizeExpression(raw string) string {
	return braceRefRe.ReplaceAllStringFunc(raw, func(match string) string {
		inner := strings.TrimSpace(match[1 : len(match)-1])
		if inner == "" {
			return match
		}
		escaped := strings.ReplaceAll(inner, `\`, `\\`)
		escaped = strings.ReplaceAll(escaped, `"`, `\"`)
		return `prop("` + escaped + `")`
	})
}

// ValidateFormulaDAG verifies that formula fields in fields do not form a circular dependency.
func ValidateFormulaDAG(fields []api.BaseField) error {
	nameToID := make(map[string]string, len(fields))
	idSet := make(map[string]bool, len(fields))
	for _, f := range fields {
		idSet[f.FieldID] = true
		nameToID[strings.ToLower(strings.TrimSpace(f.Name))] = f.FieldID
	}

	deps := make(map[string][]string)
	for _, f := range fields {
		if f.Type != api.FieldFormula {
			continue
		}
		exprStr, _ := f.Config["expression"].(string)
		exprStr = normalizeExpression(exprStr)
		for _, m := range propCallRe.FindAllStringSubmatch(exprStr, -1) {
			ref := strings.TrimSpace(m[1])
			if idSet[ref] {
				deps[f.FieldID] = append(deps[f.FieldID], ref)
			} else if targetID, ok := nameToID[strings.ToLower(ref)]; ok {
				deps[f.FieldID] = append(deps[f.FieldID], targetID)
			}
		}
	}

	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	state := make(map[string]int, len(fields))
	var dfs func(id string) error
	dfs = func(id string) error {
		state[id] = visiting
		for _, next := range deps[id] {
			if state[next] == visiting {
				return api.ErrFormulaCycle
			}
			if state[next] == unvisited {
				if err := dfs(next); err != nil {
					return err
				}
			}
		}
		state[id] = visited
		return nil
	}
	for id := range deps {
		if state[id] == unvisited {
			if err := dfs(id); err != nil {
				return err
			}
		}
	}
	return nil
}

// EvaluateRecord computes all Formula 2.0 fields for one record in dependency order.
func EvaluateRecord(fields []api.BaseField, cells map[string]any, now time.Time) map[string]any {
	computed := make(map[string]any)
	nameToID := make(map[string]string, len(fields))
	for _, f := range fields {
		nameToID[strings.ToLower(strings.TrimSpace(f.Name))] = f.FieldID
	}

	values := make(map[string]any, len(cells)+len(fields))
	for k, v := range cells {
		values[k] = v
	}

	// Up to 4 relaxation passes resolve chained formulas cleanly without recursion risks.
	for pass := 0; pass < 4; pass++ {
		changed := false
		for _, f := range fields {
			if f.Type != api.FieldFormula {
				continue
			}
			exprStr, _ := f.Config["expression"].(string)
			exprStr = strings.TrimSpace(exprStr)
			if exprStr == "" {
				continue
			}
			val, err := evalOne(exprStr, values, nameToID, now)
			if err != nil {
				val = "#ERR: " + err.Error()
			}
			if prev, exists := computed[f.FieldID]; !exists || fmt.Sprint(prev) != fmt.Sprint(val) {
				computed[f.FieldID] = val
				values[f.FieldID] = val
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	return computed
}

func evalOne(expression string, values map[string]any, nameToID map[string]string, now time.Time) (any, error) {
	expression = normalizeExpression(expression)
	if len(expression) > 1024 {
		return nil, errors.New("expression too long")
	}
	lookup := func(key string) any {
		if v, ok := values[key]; ok {
			return v
		}
		if id, ok := nameToID[strings.ToLower(strings.TrimSpace(key))]; ok {
			return values[id]
		}
		return nil
	}
	toFloat := func(v any) float64 {
		switch x := v.(type) {
		case float64:
			return x
		case float32:
			return float64(x)
		case int:
			return float64(x)
		case int64:
			return float64(x)
		case int32:
			return float64(x)
		case bool:
			if x {
				return 1
			}
			return 0
		default:
			return 0
		}
	}
	toBool := func(v any) bool {
		switch x := v.(type) {
		case bool:
			return x
		case string:
			return strings.TrimSpace(x) != ""
		case float64:
			return x != 0
		case int:
			return x != 0
		case int64:
			return x != 0
		default:
			return v != nil
		}
	}
	env := map[string]any{
		"prop": lookup,
		"IF": func(cond any, a, b any) any {
			if toBool(cond) {
				return a
			}
			return b
		},
		"COALESCE": func(args ...any) any {
			for _, a := range args {
				if a != nil && fmt.Sprint(a) != "" {
					return a
				}
			}
			return ""
		},
		"SUM": func(args ...any) float64 {
			var s float64
			for _, a := range args {
				if arr, ok := a.([]any); ok {
					for _, item := range arr {
						s += toFloat(item)
					}
				} else {
					s += toFloat(a)
				}
			}
			return s
		},
		"AVG": func(args ...any) float64 {
			var s float64
			var n int
			for _, a := range args {
				if arr, ok := a.([]any); ok {
					for _, item := range arr {
						s += toFloat(item)
						n++
					}
				} else {
					s += toFloat(a)
					n++
				}
			}
			if n == 0 {
				return 0
			}
			return s / float64(n)
		},
		"ROUND": func(val any, places int) float64 {
			p := math.Pow(10, float64(max(0, min(places, 8))))
			return math.Round(toFloat(val)*p) / p
		},
		"ABS": func(val any) float64 {
			return math.Abs(toFloat(val))
		},
		"CONCAT": func(args ...any) string {
			var b strings.Builder
			for _, a := range args {
				if a != nil {
					b.WriteString(fmt.Sprint(a))
				}
			}
			return b.String()
		},
		"LEN": func(val any) int {
			if val == nil {
				return 0
			}
			if arr, ok := val.([]any); ok {
				return len(arr)
			}
			return len([]rune(fmt.Sprint(val)))
		},
		"UPPER": func(val any) string { return strings.ToUpper(fmt.Sprint(val)) },
		"LOWER": func(val any) string { return strings.ToLower(fmt.Sprint(val)) },
		"TRIM":  func(val any) string { return strings.TrimSpace(fmt.Sprint(val)) },
		"CONTAINS": func(haystack, needle any) bool {
			return strings.Contains(strings.ToLower(fmt.Sprint(haystack)), strings.ToLower(fmt.Sprint(needle)))
		},
		"TODAY": func() string { return now.UTC().Format("2006-01-02") },
		"NOW":   func() string { return now.UTC().Format(time.RFC3339) },
		"DAYS": func(a, b any) float64 {
			ta, errA := parseFlexDate(fmt.Sprint(a))
			tb, errB := parseFlexDate(fmt.Sprint(b))
			if errA != nil || errB != nil {
				return 0
			}
			return math.Round(ta.Sub(tb).Hours() / 24)
		},
	}

	program, err := expr.Compile(expression, expr.Env(env), expr.MaxNodes(256))
	if err != nil {
		return nil, err
	}
	return expr.Run(program, env)
}

func parseFlexDate(raw string) (time.Time, error) {
	s := strings.TrimSpace(raw)
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, errors.New("invalid date")
}
