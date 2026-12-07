package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/spi"
)

// Each v1 variant compiles and runs a real generated catalog. The values and
// collector labels are independent witnesses to where the two inputs went.
func TestV1SameTypeBindingOrder(t *testing.T) {
	root := wiringModule(t)
	testV1Orders(t, root)
}

func wiringModule(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	_, toolFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("could not locate the workspace modules")
	}
	backend := filepath.Dir(filepath.Dir(filepath.Dir(toolFile)))
	put(t, root, "go.mod", "module example.org/wiring\n\ngo 1.27.4\n\nrequire (\n"+
		"github.com/reina0721/kanri/backend/kernel v0.0.0\n"+
		"github.com/reina0721/kanri/backend/contracts v0.0.0\n)\n")
	put(t, root, "go.work", "go 1.27.4\n\nuse (\n.\n"+
		strconv.Quote(filepath.ToSlash(filepath.Join(backend, "kernel")))+"\n"+
		strconv.Quote(filepath.ToSlash(filepath.Join(backend, "contracts")))+"\n)\n")
	if err := cli(t, root, "template"); err != nil {
		t.Fatal(err)
	}
	profile(t, root, "platform.source", "domains.use", "system.collector")
	put(t, root, "main.go", `package main
import ("context"; "fmt"; "os"; "example.org/wiring/components/assemble"; "example.org/wiring/components/catalog/jobs")
func main() {
	if _,err := assemble.Build(context.Background(),jobs.Catalog(),nil); err != nil {
		fmt.Fprintln(os.Stderr,err)
		os.Exit(1)
	}
}
`)
	return root
}

func testV1Orders(t *testing.T, root string) {
	const providerCode = `package source
type Value string
func (v Value) Text() string { return string(v) }
func Bind() (Value,Value,error) { return Value("A"),Value("B"),nil }
`
	const collectorCode = `package collector
import "fmt"
type Set struct { label, value string }
func NewFirst() *Set { return &Set{label:"first"} }
func NewSecond() *Set { return &Set{label:"second"} }
func (*Set) Identity(string) string { return "item" }
func (s *Set) Add(v string) error { s.value=v; return nil }
func Bind(first, second *Set) error {
	fmt.Printf("%s=%s %s=%s\n", first.label,first.value,second.label,second.value)
	if first.label!="first" || first.value!="primary-A" || second.label!="second" || second.value!="replica-B" {
		return fmt.Errorf("semantic wiring mismatch")
	}
	return nil
}
`
	const consumerCode = `package use
type Reader interface { Text() string }
type Sink interface { Add(string) error }
type Inputs struct { Primary Reader; Replica Reader }
func Bind(first, second Sink, in Inputs) error {
	if err := first.Add("primary-" + in.Primary.Text()); err != nil { return err }
	return second.Add("replica-" + in.Replica.Text())
}
func BindFlat(first, second Sink, primary, replica Reader) error {
	return Bind(first, second, Inputs{Primary:primary, Replica:replica})
}
`

	const correct = "first=primary-A second=replica-B"
	const reversedValues = "first=primary-B second=replica-A"
	cases := []struct{ change, want string }{
		{"unchanged", correct},
		{"flat-inputs", correct},
		{"reverse-flat-requires", reversedValues},
		{"reverse-bundle-requires", reversedValues},
		{"reverse-bundle-fields", reversedValues},
		{"reverse-provides", reversedValues},
		{"reverse-contributes", "first=replica-B second=primary-A"},
		{"reverse-accepts", "second=replica-B first=primary-A"},
	}

	for _, tc := range cases {
		t.Run(tc.change, func(t *testing.T) {
			source := spi.Declaration{ID: "platform.source", Register: "Bind"}
			consume := spi.Declaration{ID: "domains.use", Register: "Bind"}
			collect := spi.Declaration{ID: "system.collector", Register: "Bind"}
			for _, name := range []string{"reading.primary", "reading.replica"} {
				source.Provides = append(source.Provides, spi.Capability{Name: name, Version: spi.Version{Major: 1}})
				consume.Requires = append(consume.Requires, spi.Need{Name: name, Range: spi.Span{Major: 1}})
			}
			for _, slot := range []struct{ name, factory string }{{"writing.first", "NewFirst"}, {"writing.second", "NewSecond"}} {
				consume.Contributes = append(consume.Contributes, spi.Contribution{Slot: slot.name, Major: 1, IDs: []string{"item"}})
				collect.Accepts = append(collect.Accepts, spi.Contribution{
					Slot: slot.name, Major: 1, Factory: slot.factory, Method: "Add", Identity: "Identity", AfterContributors: true,
				})
			}
			code := consumerCode
			switch tc.change {
			case "flat-inputs":
				consume.Register = "BindFlat"
			case "reverse-flat-requires":
				consume.Register = "BindFlat"
				slices.Reverse(consume.Requires)
			case "reverse-bundle-requires":
				slices.Reverse(consume.Requires)
			case "reverse-bundle-fields":
				code = strings.Replace(code, "Primary Reader; Replica Reader", "Replica Reader; Primary Reader", 1)
			case "reverse-provides":
				slices.Reverse(source.Provides)
			case "reverse-contributes":
				slices.Reverse(consume.Contributes)
			case "reverse-accepts":
				slices.Reverse(collect.Accepts)
			}
			leaf(t, root, "platform/source", source, providerCode)
			leaf(t, root, "system/collector", collect, collectorCode)
			leaf(t, root, "domains/example/use", consume, code)
			if err := cli(t, root, "generate"); err != nil {
				t.Fatal(err)
			}
			if err := cli(t, root, "check"); err != nil {
				t.Fatal(err)
			}
			data, runErr := runWiring(root)
			observation, diagnostic, _ := strings.Cut(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
			if observation != tc.want {
				t.Fatalf("v1 binding result = %q, want %q (semantic baseline %q); %v, %s", observation, tc.want, correct, runErr, diagnostic)
			}
			if tc.want == correct && runErr != nil {
				t.Fatalf("correct bindings failed: %v, %s", runErr, diagnostic)
			}
			if tc.want != correct && (runErr == nil || !strings.Contains(diagnostic, "register unit system.collector: semantic wiring mismatch")) {
				t.Fatalf("mutation missed the consumer's semantic check: %v, %s", runErr, diagnostic)
			}
			t.Logf("generated and compiled v1 wiring: %s (baseline %s)", observation, correct)
		})
	}
}

func runWiring(root string) ([]byte, error) {
	cmd := exec.Command("go", "run", "-mod=readonly", ".")
	cmd.Dir = root
	cmd.Env = append(slices.DeleteFunc(os.Environ(), func(pair string) bool {
		return strings.HasPrefix(strings.ToUpper(pair), "GOWORK=")
	}), "GOWORK="+filepath.Join(root, "go.work"))
	return cmd.CombinedOutput()
}
