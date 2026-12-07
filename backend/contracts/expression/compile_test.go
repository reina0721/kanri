package expression_test

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/expression"
)

var messageKey = expression.Key{Locale: "en", Name: "welcome"}

func example() expression.Definition {
	return expression.Definition{
		Programs: map[string]expression.Source{
			"title": {Body: "{{.Title}}", Static: true},
			"body":  {Body: "<p>{{.Title}}: {{.Value}}</p>", HTML: true},
		},
		Messages:   map[expression.Key]map[string]string{messageKey: {"Title": "One & two"}},
		Parameters: []string{"Value"},
	}
}

func resource(d expression.Definition) expression.Resource {
	return expression.Resource{ID: "fixture.one", Load: func() (expression.Definition, error) { return d, nil }}
}

func TestImmutableStaticAndDynamicPrograms(t *testing.T) {
	d := example()
	view, err := expression.Compile(resource(d))
	if err != nil {
		t.Fatal(err)
	}
	d.Messages[messageKey]["Title"] = "other"
	d.Programs["body"] = expression.Source{Body: "other"}
	d.Parameters[0] = "other"
	known := map[string]string{"Value": "ignored-by-title"}
	if got := testing.AllocsPerRun(1000, func() {
		if title, err := view.Render("en", "welcome", "title", known); err != nil || title != "One & two" {
			t.Fatal("compiled static program changed")
		}
	}); got != 0 {
		t.Fatalf("static render allocated %v objects", got)
	}
	for _, tc := range []struct{ value, want string }{{"0012", "0012"}, {"<a>", "&lt;a&gt;"}} {
		got, err := view.Render("en", "welcome", "body", map[string]string{"Value": tc.value})
		if err != nil || got != "<p>One &amp; two: "+tc.want+"</p>" {
			t.Fatal("dynamic escaping or immutable authored fields changed")
		}
	}
	for _, tc := range []struct {
		locale, name, program string
		values                map[string]string
	}{
		{"private-fixture", "welcome", "body", nil}, {"en", "private-fixture", "title", nil},
		{"en", "welcome", "private-fixture", nil}, {"en", "welcome", "body", nil},
		{"en", "welcome", "title", map[string]string{"Title": "private-fixture"}},
		{"en", "welcome", "body", map[string]string{"": "private-fixture"}},
	} {
		got, err := view.Render(tc.locale, tc.name, tc.program, tc.values)
		if err == nil || got != "" || strings.Contains(err.Error(), "private-fixture") {
			t.Fatal("unknown key, missing input or static override did not fail safely")
		}
	}
}

func TestCompilationRejectsInvalidSourcesAndNeverExposesContents(t *testing.T) {
	for _, corrupt := range []func(*expression.Definition){
		func(d *expression.Definition) { d.Programs = nil },
		func(d *expression.Definition) { d.Messages = nil },
		func(d *expression.Definition) { d.Parameters = []string{"Value", "Value"} },
		func(d *expression.Definition) { d.Parameters = []string{"Title"} },
		func(d *expression.Definition) { d.Messages[expression.Key{}] = nil },
		func(d *expression.Definition) { d.Messages[messageKey][""] = "private-fixture" },
		func(d *expression.Definition) { d.Programs["title"] = expression.Source{Body: ""} },
		func(d *expression.Definition) { d.Programs["body"] = expression.Source{Body: "  \n ", HTML: true} },
		func(d *expression.Definition) {
			d.Programs["body"] = expression.Source{Body: "<a href=\"private-fixture", HTML: true}
		},
		func(d *expression.Definition) { d.Programs["title"] = expression.Source{Body: "{{.unknown}}"} },
		func(d *expression.Definition) {
			d.Programs["title"] = expression.Source{Body: `{{index . "private-fixture"}}`}
		},
		func(d *expression.Definition) {
			d.Programs["title"] = expression.Source{Body: "{{.Value}}", Static: true}
		},
		func(d *expression.Definition) { d.Programs["title"] = expression.Source{Body: "private-fixture {{"} },
	} {
		d := example()
		corrupt(&d)
		v, err := expression.Compile(resource(d))
		if err == nil || v != nil || strings.Contains(err.Error(), "private-fixture") {
			t.Fatal("invalid definition did not fail at compilation with a safe diagnostic")
		}
	}
	for _, load := range []func() (expression.Definition, error){
		func() (expression.Definition, error) { return expression.Definition{}, errors.New("private-fixture") },
		func() (expression.Definition, error) { panic("private-fixture") },
	} {
		if v, err := expression.Compile(expression.Resource{ID: "fixture.one", Load: load}); err == nil || v != nil || strings.Contains(err.Error(), "private-fixture") {
			t.Fatal("owner load exposed its error or panic")
		}
	}
}

func TestParallelViewsUseOnlyTheirRequestArguments(t *testing.T) {
	v, err := expression.Compile(resource(example()))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for n := range 32 {
		wg.Go(func() {
			value := strings.Repeat("x", n+1)
			for range 20 {
				got, err := v.Render("en", "welcome", "body", map[string]string{"Value": value})
				if err != nil || got != "<p>One &amp; two: "+value+"</p>" {
					t.Error("request parameters escaped their render")
					return
				}
			}
		})
	}
	wg.Wait()
}

func BenchmarkExpression(b *testing.B) {
	r := resource(example())
	b.Run("compile", func(b *testing.B) {
		for b.Loop() {
			if _, err := expression.Compile(r); err != nil {
				b.Fatal(err)
			}
		}
	})
	v, err := expression.Compile(r)
	if err != nil {
		b.Fatal(err)
	}
	params := map[string]string{"Value": "001234"}
	for _, program := range []string{"title", "body"} {
		b.Run("parallel-"+program, func(b *testing.B) {
			b.ReportAllocs()
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					if _, err := v.Render("en", "welcome", program, params); err != nil {
						b.Error(err)
						return
					}
				}
			})
		})
	}
}
