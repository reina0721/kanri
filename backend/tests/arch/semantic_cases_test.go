package arch_test

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/types"
	"slices"
	"strings"
	"testing"
)

type semanticImports struct {
	types.Importer
	local map[string]*types.Package
}

func (s semanticImports) Import(name string) (*types.Package, error) {
	if p := s.local[name]; p != nil {
		return p, nil
	}
	return s.Importer.Import(name)
}

func TestBusinessResultGuardExamples(t *testing.T) {
	const owner = product + "/extensions/domains/site/illustration/"
	g := newSemanticGraph()
	data := goOutput(t, projectRoot(t), "list", "-export", "-deps", "-json=ImportPath,Export", "fmt", "log", "errors", "net/http", "encoding/json", product+"/contracts/transport")
	dec := json.NewDecoder(bytes.NewReader(data))
	var pkgs []listedPackage
	for dec.More() {
		var p listedPackage
		if err := dec.Decode(&p); err != nil {
			t.Fatal(err)
		}
		pkgs = append(pkgs, p)
	}
	imports := semanticImports{archiveImports(pkgs, g.files), map[string]*types.Package{}}
	add := func(suffix, source string) {
		f, err := parser.ParseFile(g.files, suffix+"/example.go", source, 0)
		if err != nil {
			t.Fatal(err)
		}
		p, err := g.check(owner+suffix, []*ast.File{f}, imports)
		if err != nil {
			t.Fatal(err)
		}
		imports.local[p.Path()] = p
	}
	add("internal/httpapi", `package present
type Wire struct{ Content string }
func Choose() Wire {return Wire{Content:"Leaf-owned display resource"}}
`)
	add("internal/bridge", `package bridge
import (
	delivery "`+owner+`internal/httpapi"
	t "`+product+`/contracts/transport"
	"context"
)
func Third() string { return delivery.Choose().Content }
func Record(ctx context.Context){ report:=t.ReportResult; report(ctx,t.DependencyFailure) }
`)
	add("internal/usecase", `package work
import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"context"
	web "net/http"
	via "`+owner+`internal/bridge"
	display "`+owner+`internal/httpapi"
)
type Alias = display.Wire
type LegacyDTO struct { Code int }
type Tagged struct { Data int `+"`json:\"data\"`"+` }
type Map map[string]any
const field="mes"+"sage"
func folder(s string) Map {return Map{field:s}}
func forward(s string) string {return s}
func Folded() Map {const first="Can't ";return folder(forward(first+"continue"))}
func Escaped() Map {return Map{field:"\u5931\u8d25"}}
func RawLiteral() Map {return Map{field:`+"`Operation refused`"+`}}
func Formatted(n int) Map {return folder(fmt.Sprintf("Missing %d rows",n))}
func RawError(err error) Map {data:=Map{};m:=err.Error();data[field]=m;return data}
func PrintError(err error) Map {return folder(fmt.Sprint(err))}
func Detail(err error) Map {return Map{"reason":err.Error()}}
func Notice() Map{return Map{"notice":"Rendered business sentence"}}
func Stored(constructor func()string) Map {var dst Map=Map{}; dst[field]="Denied";return dst}
func fill(out Map, text string){alias:=out;alias[field]=text}
func Mutated() Map {out:=Map{};fill(out,"Closed");return out}
var table = map[int]string{1:"A private English sentence."}
func Dictionary(id int) Map {return folder(table[id])}
var describe = fmt.Sprintf
func FormatAlias(id int) Map{return folder(describe("Unknown record %d",id))}
func Closure() Map {makeMap:=func(t string) Map {return folder(t)};return makeMap("Unauthorized")}
func Swapped() Map {some:=folder;return some("Declined")}
func Indirect() string {return via.Third()}
func Report(c context.Context){ via.Record(c) }
func Wire() Alias {return Alias{Content:"reply"}}
func Labeled() Tagged {return Tagged{3}}
func LabeledList() []Tagged{return []Tagged{{3}}}
func Direct(ctx context.Context) string{return "A completed operation"}
func Web(*web.Request) {}
func StatusCode() int{return web.StatusUnauthorized}
type Model struct{Title string}
type Event struct{Action string}
func Technical(value string) Model {log.Print("后台诊断 ",value);return Model{Title:value}}
func Safe() error {return fmt.Errorf("dependency failed: %w",errors.New("private reason"))}
func Audit() Event {return Event{Action:"policy.refused"}}
func Input(text string) Map {return folder(text)}
func Echo(text string) Map {return folder(fmt.Sprintf("%s",text))}
type Op string
const Saved Op="saved"
func Status() Op {return Saved}
func Redacted(input string) struct{ Input string `+"`json:\"-\"`"+` } {return struct{Input string `+"`json:\"-\"`"+`}{input}}
func RawBusinessCopy() string {return "Internal wording"}
func Marshaled(input any)([]byte,error){return json.Marshal(input)}
`)
	add("internal/http", `package edge
import (
	"encoding/json"
	"net/http"
	work "`+owner+`internal/usecase"
)
func Resource() map[string]any {return map[string]any{"message":"本叶显示短句"}}
func UserText(input string)map[string]any{return map[string]any{"message":input}}
func RawUpstream(err error)map[string]any{return map[string]any{"message":err.Error()}}
func FinalWriter(w http.ResponseWriter){_ =json.NewEncoder(w).Encode(map[string]any{"message":work.RawBusinessCopy()})}
func ErrorBody(w http.ResponseWriter,err error){http.Error(w,err.Error(),500)}
`)
	bySymbol := map[string][]string{}
	for _, f := range g.analyze() {
		if f.owner != "extensions/domains/site/illustration" || !strings.HasSuffix(f.file, "/example.go") {
			t.Fatalf("diagnostic lacks physical evidence: %s", f.String())
		}
		sym := f.symbol[strings.LastIndex(f.symbol, ".")+1:]
		bySymbol[sym] = append(bySymbol[sym], f.rule)
	}
	for _, symbol := range []string{"Alias", "LegacyDTO", "Folded", "Escaped", "RawLiteral", "Formatted", "PrintError", "RawError", "Detail", "Notice", "Stored", "Mutated", "Dictionary", "FormatAlias", "Closure", "Swapped", "Indirect", "Report", "Wire", "Labeled", "LabeledList", "Direct", "Web", "StatusCode", "RawUpstream", "FinalWriter", "ErrorBody"} {
		if len(bySymbol[symbol]) == 0 {
			t.Errorf("missed illegal %s: %v", symbol, bySymbol)
		}
	}
	for _, symbol := range []string{"Choose", "Technical", "Safe", "Audit", "Input", "Echo", "Status", "Redacted", "Marshaled", "Resource", "UserText"} {
		if rules := bySymbol[symbol]; len(rules) > 0 {
			t.Errorf("false positive %s: %s", symbol, strings.Join(rules, ", "))
		}
	}
	if !slices.Contains(bySymbol["Indirect"], "business function depends on HTTP presentation or transport result reporting") {
		t.Error("indirect HTTP dependency not attributed to caller")
	}
}
