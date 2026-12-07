package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/tools/extcatalog/internal/scan"
)

func TestConfigInventoryUsesSelectedRulesWithoutReadingValues(t *testing.T) {
	root := t.TempDir()
	put(t, root, "go.mod", "module example.org/portable\n\ngo 1.27.4\n")
	profile(t, root, "platform.first", "platform.second")
	for _, id := range []string{"first", "second", "absent"} {
		leaf(t, root, "platform/"+id, spi.Declaration{
			ID: "platform." + id, Register: "Bind", Config: []string{"SHARED", strings.ToUpper(id)},
		}, "package x\nfunc Bind() error { return nil }\n")
	}
	t.Setenv("SHARED", "private-environment-sentinel")
	put(t, root, ".env", "FIRST=private-file-sentinel\n")
	platforms, err := scan.ToolPlatforms()
	if err != nil {
		t.Fatal(err)
	}
	input, err := scan.Discover(root, "components", "jobs", platforms, true)
	if err != nil {
		t.Fatal(err)
	}
	var report bytes.Buffer
	if err := writeInventory(&report, input, scan.Target{OS: "linux", Arch: "amd64"}, "config"); err != nil {
		t.Fatal(err)
	}
	var entries []struct {
		Owner, Package, Reader string
		Inputs                 []string
	}
	if err := json.Unmarshal(report.Bytes(), &entries); err != nil || len(entries) != 2 || strings.Contains(report.String(), "sentinel") {
		t.Fatal("unexpected inventory contents")
	}
	for i, id := range []string{"first", "second"} {
		if entries[i].Owner != "platform."+id || entries[i].Package != "example.org/portable/components/platform/"+id || entries[i].Reader != "Bind" || !slices.Equal(entries[i].Inputs, []string{strings.ToUpper(id), "SHARED"}) {
			t.Errorf("unexpected inventory for %s: %+v", id, entries[i])
		}
	}
}

func put(t *testing.T, root, name, text string) {
	t.Helper()
	target := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}
func putJSON(t *testing.T, root, name string, v any) {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	put(t, root, name, string(data))
}
func cli(t *testing.T, root, command string, extra ...string) error {
	t.Helper()
	args := []string{command, "-root", root, "-extensions", "components"}
	if command != "template" {
		args = append(args, "-profile", "jobs")
	}
	return run(context.Background(), append(args, extra...))
}
func leaf(t *testing.T, root, subdir string, d spi.Declaration, source string) {
	t.Helper()
	path := "components/" + subdir + "/"
	putJSON(t, root, path+"extension.json", spi.Manifest{Format: 1, ID: d.ID, Version: spi.Version{Major: 1}, SPI: spi.Span{Major: 1}, Units: []spi.Declaration{d}})
	put(t, root, path+"extension.go", source)
}
func profile(t *testing.T, root string, selected ...string) {
	t.Helper()
	if selected == nil {
		selected = []string{}
	}
	putJSON(t, root, "components/catalog/jobs/profile.json", spi.Profile{Format: 1, ID: "jobs", Selected: selected})
}

func TestDiscoveryOrderStalenessAndBuildConditions(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	var original []byte
	for _, root := range []string{first, second} {
		put(t, root, "go.mod", "module example.org/portable\n\ngo 1.27.4\n")
		profile(t, root, "platform.one")
		leaf(t, root, "platform/first", spi.Declaration{ID: "platform.one", Register: "Bind"}, "package one\nfunc Bind()error{return nil}\n")
		leaf(t, root, "domains/archive/second", spi.Declaration{ID: "domains.two", Register: "Bind"}, "package two\nfunc Bind()error{return nil}\n")
		put(t, root, "components/domains/archive/second/internal/extension.json", "invalid; discovery stops at root")
		args := []string{"-goos", "linux", "-goarch", "arm64"}
		if root == second {
			args = append(args, "-reverse")
		}
		if err := cli(t, root, "generate", args...); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, "components/catalog/jobs/catalog_gen.go")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if original != nil && !bytes.Equal(original, data) {
			t.Fatal("checkout or enumeration order changed output")
		}
		original = data
		if err := cli(t, root, "check", "-goos", "windows", "-goarch", "amd64"); err != nil {
			t.Fatal(err)
		}
	}
	// With a conditional symbol the two disjoint sources must coexist across builds.
	put(t, first, "components/platform/first/extension.go", "package one\n")
	put(t, first, "components/platform/first/entry_linux.go", "package one\nfunc Bind()error{return nil}\n")
	if err := cli(t, first, "check"); err == nil {
		t.Fatal("accepted old unconditional registration")
	}
	if err := cli(t, first, "generate"); err != nil {
		t.Fatal(err)
	}
	err := cli(t, first, "check", "-goos", "windows", "-goarch", "amd64")
	if err == nil {
		t.Fatal("Windows checked absent func Bind")
	}
	var message bytes.Buffer
	printFailure(&message, err)
	for _, fragment := range []string{"missing registration symbol Bind", filepath.Join("components", "catalog", "jobs", "profile.json"),
		filepath.Join("components", "assemble"), "extcatalog template", "extcatalog generate", "extcatalog check", `-goos "windows" -goarch "amd64"`} {
		if !strings.Contains(message.String(), fragment) {
			t.Fatalf("missing %q in actionable Windows diagnostic: %s", fragment, message.String())
		}
	}
	if err := cli(t, first, "check", "-goos", "linux", "-goarch", "arm64"); err != nil {
		t.Fatal(err)
	}
	generated, err := filepath.Glob(filepath.Join(first, "components/catalog/jobs/*_gen.go"))
	if err != nil || len(generated) != 2 {
		t.Fatalf("expected two variants: %v, %v", generated, err)
	}
	put(t, first, "components/platform/first/entry_other.go", "//go:build !linux\n\npackage one\nfunc Bind()error{return nil}\n")
	if err := cli(t, first, "generate"); err != nil {
		t.Fatal(err)
	}
	generated, _ = filepath.Glob(filepath.Join(first, "components/catalog/jobs/*_gen.go"))
	if len(generated) != 1 || filepath.Base(generated[0]) != "catalog_gen.go" {
		t.Fatalf("equivalent bindings not collapsed: %v", generated)
	}
	// A forged manifest cannot claim another partition or claim an existing owner.
	leaf(t, first, "platform/impostor", spi.Declaration{ID: "domains.impersonated", Register: "Bind"}, "package forged\nfunc Bind()error{return nil}\n")
	if err := cli(t, first, "generate"); err == nil || !strings.Contains(err.Error(), "owner") {
		t.Fatalf("accepted foreign owner: %v", err)
	}
	leaf(t, first, "platform/impostor", spi.Declaration{ID: "platform.one", Register: "Bind"}, "package forged\nfunc Bind()error{return nil}\n")
	if err := cli(t, first, "generate"); err == nil || !strings.Contains(err.Error(), "first") || !strings.Contains(err.Error(), "impostor") {
		t.Fatalf("missing both duplicate paths: %v", err)
	}
}

func TestPortableTypedBindingsAndCollectionLifetime(t *testing.T) {
	root := t.TempDir()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate public modules")
	}
	backend := filepath.Dir(filepath.Dir(filepath.Dir(file)))
	shared := "github.com/reina0721/kanri/backend/"
	put(t, root, "go.mod", "module example.org/independent\n\ngo 1.27.4\n\nrequire (\n"+shared+"contracts v0.0.0\n"+shared+"kernel v0.0.0\n)\n")
	put(t, root, "go.work", "go 1.27.4\n\nuse (\n.\n"+strconv.Quote(filepath.ToSlash(filepath.Join(backend, "kernel")))+"\n"+strconv.Quote(filepath.ToSlash(filepath.Join(backend, "contracts")))+"\n)\n")
	if err := cli(t, root, "template"); err != nil {
		t.Fatal(err)
	}
	// Installing the same version is idempotent.
	if err := cli(t, root, "template"); err != nil {
		t.Fatal(err)
	}
	const supply, collector, worker = "platform.source", "system.collector", "domains.report"
	profile(t, root, supply, collector, worker)
	leaf(t, root, "platform/source", spi.Declaration{ID: supply, Register: "Register", Provides: []spi.Capability{{Name: "records", Version: spi.Version{Major: 1}}}}, `package source
type Input struct{}
func(Input) Text() string{return "report"}
func Register()(Input,error){return Input{},nil}
`)
	slot := spi.Contribution{Slot: "reports", Major: 1, Factory: "NewRecords", Method: "AddRecord", Identity: "RecordID"}
	const receiver = `package receiver
import "fmt"
type Set struct{seen map[string]bool}
func NewRecords()*Set{return &Set{seen:map[string]bool{}}}
func(*Set)RecordID(s string)string{return s}
func(r *Set)AddRecord(s string)error{if r.seen[s]{return fmt.Errorf("duplicate %s",s)};r.seen[s]=true;return nil}
func Register(r *Set)error{if r==nil{return fmt.Errorf("nil set")};return nil}
`
	leaf(t, root, "system/receiver", spi.Declaration{ID: collector, Register: "Register", Accepts: []spi.Contribution{slot}}, receiver)
	needs := []spi.Need{{Name: "records", Range: spi.Span{Major: 1}}, {Name: "annotation", Range: spi.Span{Major: 1}, Optional: true, Fallback: "empty"}}
	declaration := spi.Declaration{ID: worker, Register: "Register", Contributes: []spi.Contribution{{Slot: "reports", Major: 1, IDs: []string{"report"}}}, Requires: needs}
	const src = `package report
import "fmt"
type Sink interface{AddRecord(string)error}
type Reader interface{Text()string}
type Ports struct{ Source Reader; Annotation *string }
func Register(r Sink,ports Ports)error{if ports.Annotation!=nil{return fmt.Errorf("optional absent binding")};return r.AddRecord(ports.Source.Text())}
`
	leaf(t, root, "domains/archive/report", declaration, src)
	put(t, root, "main.go", `package main
import("context";"fmt";"os";"example.org/independent/components/assemble";"example.org/independent/components/catalog/jobs")
func main(){c:=jobs.Catalog();for i:=0;i<2;i++{if _,err:=assemble.Build(context.Background(),c,nil);err!=nil{fmt.Fprint(os.Stderr,err);os.Exit(1)}};fmt.Print("two complete assemblies")}
`)
	runConsumer := func() (string, error) {
		cmd := exec.Command("go", "run", "-mod=readonly", ".")
		cmd.Dir = root
		env := slices.DeleteFunc(os.Environ(), func(entry string) bool { return strings.HasPrefix(strings.ToUpper(entry), "GOWORK=") })
		cmd.Env = append(env, "GOWORK="+filepath.Join(root, "go.work"))
		data, err := cmd.CombinedOutput()
		return string(data), err
	}
	if err := cli(t, root, "generate"); err != nil {
		t.Fatal(err)
	}
	if err := cli(t, root, "check"); err != nil {
		t.Fatal(err)
	}
	if out, err := runConsumer(); err != nil || out != "two complete assemblies" {
		t.Fatalf("independent build: %s %v", out, err)
	}
	// Different item IDs claim the same private position. Only generated bindings
	// supply the unit IDs that identify the two parties.
	slot.OwnedMethod = "AddOwnedRecord"
	withOwner := strings.Replace(receiver, "seen map[string]bool", "seen map[string]bool; first string", 1) + `
func(r *Set)AddOwnedRecord(owner,item string)error{
 if r.first!=""{return fmt.Errorf("position 1: owners %s and %s",r.first,owner)}
 r.first=owner
 return r.AddRecord(item)
}
`
	leaf(t, root, "system/receiver", spi.Declaration{ID: collector, Register: "Register", Accepts: []spi.Contribution{slot}}, withOwner)
	const second = "platform.second"
	leaf(t, root, "platform/second", spi.Declaration{ID: second, Register: "Register", Contributes: []spi.Contribution{{Slot: "reports", Major: 1, IDs: []string{"forged"}}}}, `package second
type Sink interface{AddRecord(string)error}
func Register(s Sink)error{return s.AddRecord("forged")}
`)
	profile(t, root, supply, collector, worker, second)
	if err := cli(t, root, "generate"); err != nil {
		t.Fatal(err)
	}
	if out, err := runConsumer(); err == nil || !strings.Contains(out, "position 1: owners") || !strings.Contains(out, worker) || !strings.Contains(out, second) {
		t.Fatalf("wrong contribution source: %s %v", out, err)
	}
	profile(t, root, supply, collector, worker)
	leaf(t, root, "domains/archive/report", declaration, strings.ReplaceAll(src, "Text()", "Other()"))
	if err := cli(t, root, "generate"); err != nil {
		t.Fatal(err)
	}
	if out, err := runConsumer(); err == nil || !strings.Contains(out, "missing method Other") {
		t.Fatalf("compiler accepted wrong consumer interface: %v %s", err, out)
	}
	leaf(t, root, "domains/archive/report", declaration, src)
	profile(t, root, supply, worker)
	if err := cli(t, root, "generate"); err != nil {
		t.Fatal(err)
	}
	orphan := cli(t, root, "check")
	if orphan == nil || !strings.Contains(orphan.Error(), "orphan contribution") {
		t.Fatalf("orphan: %v", orphan)
	}
	out, err := runConsumer()
	if err == nil || !strings.Contains(out, orphan.Error()) {
		t.Fatalf("preflight disagrees with strict check: %v, %s", err, out)
	}
}
