package scan

import (
	"fmt"
	"go/build"
	"go/build/constraint"
	"os"
	"os/exec"
	"sort"
	"strings"
)

type Platforms struct{ OS, Arch, Pairs map[string]bool }
type Target struct {
	OS, Arch string
	Tags     []string
}
type Region struct {
	Expr   string
	Active map[string]bool
}

func ToolPlatforms() (Platforms, error) {
	data, e := exec.Command("go", "tool", "dist", "list").Output()
	if e != nil {
		return Platforms{}, e
	}
	p := Platforms{map[string]bool{}, map[string]bool{}, map[string]bool{}}
	for _, line := range strings.Fields(string(data)) {
		os, arch, ok := strings.Cut(line, "/")
		if ok {
			p.OS[os] = true
			p.Arch[arch] = true
			p.Pairs[line] = true
		}
	}
	return p, nil
}

// WithToolTags asks the native Go command for the target compiler's feature
// tags. The builtin unsafe package has no product source or module dependencies.
func (t Target) WithToolTags() (Target, error) {
	cmd := exec.Command("go", "list", "-mod=readonly", "-f", "{{if context.CgoEnabled}}cgo {{end}}{{join context.ToolTags \" \"}}", "unsafe")
	cmd.Env = append(os.Environ(), "GOOS="+t.OS, "GOARCH="+t.Arch, "GOWORK=off", "GOPROXY=off")
	data, err := cmd.Output()
	if err != nil {
		return t, fmt.Errorf("reading target build tags: %w", err)
	}
	t.Tags = append(t.Tags, strings.Fields(string(data))...)
	return t, nil
}

func parseConstraint(expr string) (constraint.Expr, error) {
	return constraint.Parse("//go:build " + expr)
}

func constraintText(expr constraint.Expr) string {
	// NotExpr.String drops the parentheses in !(!tag). Go rejects !!tag.
	// A pair of adjacent negations always cancels; tags cannot contain '!'.
	return strings.ReplaceAll(expr.String(), "!!", "")
}

func (p Platforms) SourceCondition(filename, src string) (string, error) {
	var terms []string
	for _, line := range strings.Split(src, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "package ") {
			break
		}
		if strings.HasPrefix(line, "//go:build ") {
			e, err := constraint.Parse(line)
			if err != nil {
				return "", err
			}
			terms = append(terms, constraintText(e))
			break
		}
	}
	if len(terms) == 0 {
		for _, line := range strings.Split(src, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "package ") {
				break
			}
			if constraint.IsPlusBuild(line) {
				e, err := constraint.Parse(line)
				if err != nil {
					return "", err
				}
				terms = append(terms, constraintText(e))
			}
		}
	}
	parts := strings.Split(strings.TrimSuffix(filename, ".go"), "_")
	if len(parts) > 1 {
		last := parts[len(parts)-1]
		if p.Arch[last] || p.OS[last] {
			terms = append(terms, last)
		}
		if len(parts) > 2 && p.Arch[last] && p.OS[parts[len(parts)-2]] {
			terms = append(terms, parts[len(parts)-2])
		}
	}
	if len(terms) == 0 {
		return "", nil
	}
	for i, term := range terms {
		terms[i] = "(" + term + ")"
	}
	e, err := parseConstraint(strings.Join(terms, " && "))
	if err != nil {
		return "", err
	}
	return constraintText(e), nil
}

func (t Target) matches(tag string) bool {
	if tag == t.OS || tag == t.Arch || tag == build.Default.Compiler {
		return true
	}
	switch t.OS {
	case "android":
		if tag == "linux" {
			return true
		}
	case "ios":
		if tag == "darwin" {
			return true
		}
	case "illumos":
		if tag == "solaris" {
			return true
		}
	}
	if tag == "unix" {
		switch t.OS {
		case "aix", "android", "darwin", "dragonfly", "freebsd", "hurd", "illumos", "ios", "linux", "netbsd", "openbsd", "solaris":
			return true
		}
	}
	for _, v := range build.Default.ReleaseTags {
		if tag == v {
			return true
		}
	}
	for _, v := range t.Tags {
		if tag == v {
			return true
		}
	}
	return false
}
func (t Target) Allows(expr string) bool {
	if expr == "" {
		return true
	}
	e, err := parseConstraint(expr)
	return err == nil && e.Eval(t.matches)
}

// Regions are mutually exclusive truth vectors of the declarations' build
// predicates. Compute all outputs together so concurrent cross-builds never
// discard another target's binding. No platform-specific files are emitted
// when none of the input signatures or manifests is conditional.
func (p Platforms) Regions(conditions []string) ([]Region, error) {
	if len(conditions) == 0 {
		return []Region{{Active: map[string]bool{"": true}}}, nil
	}
	parsed := make([]constraint.Expr, len(conditions))
	tagSet := map[string]bool{}
	for i, condition := range conditions {
		expr, e := parseConstraint(condition)
		if e != nil {
			return nil, e
		}
		parsed[i] = expr
		expr.Eval(func(tag string) bool { tagSet[tag] = true; return true })
	}
	// Eval visits both operands (go/build/constraint contract).
	var custom []string
	for tag := range tagSet {
		if !p.OS[tag] && !p.Arch[tag] && tag != "unix" && tag != "gc" && !strings.HasPrefix(tag, "go1.") {
			custom = append(custom, tag)
		}
	}
	sort.Strings(custom)
	regions := map[string]Region{}
	var masks func(Target, int)
	masks = func(target Target, i int) {
		if i < len(custom) {
			masks(target, i+1)
			target.Tags = append(append([]string{}, target.Tags...), custom[i])
			masks(target, i+1)
			return
		}
		active := map[string]bool{"": true}
		var terms []string
		for i, expr := range parsed {
			ok := expr.Eval(target.matches)
			active[conditions[i]] = ok
			s := "(" + constraintText(expr) + ")"
			if !ok {
				if negated, ok := expr.(*constraint.NotExpr); ok {
					s = "(" + constraintText(negated.X) + ")"
				} else {
					s = "!" + s
				}
			}
			terms = append(terms, s)
		}
		text := strings.Join(terms, " && ")
		if _, ok := regions[text]; !ok {
			regions[text] = Region{text, active}
		}
	}
	seen := map[string]bool{}
	for pair := range p.Pairs {
		os, arch, _ := strings.Cut(pair, "/")
		target := Target{OS: os, Arch: arch}
		var tags []string
		for tag := range tagSet {
			if target.matches(tag) {
				tags = append(tags, tag)
			}
		}
		sort.Strings(tags)
		key := strings.Join(tags, "/")
		if !seen[key] {
			seen[key] = true
			masks(target, 0)
		}
	}
	if len(regions) == 0 {
		return nil, fmt.Errorf("no build target for conditions")
	}
	var result []Region
	for _, r := range regions {
		result = append(result, r)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Expr < result[j].Expr })
	return result, nil
}
