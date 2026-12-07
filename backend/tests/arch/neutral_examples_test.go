package arch_test

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/spi"
)

func TestNeutralPortExamples(t *testing.T) {
	const neutral = product + "/extensions/domains/site/illustration/api"
	const owner = "extensions/domains/site/illustration"
	const filename = owner + "/api/ports.go"
	files := token.NewFileSet()
	source := `package api
import(
 "context"
 "database/sql"
 private "` + product + `/extensions/internal/dbconn"
 native "go.mongodb.org/mongo-driver/v2/mongo"
 doc "go.mongodb.org/mongo-driver/v2/bson"
)
type Alias = native.Database
type Wrapper[T any] struct {Value T}
type Nested struct { Leaf []map[string]Wrapper[*native.Cursor] }
type Parent interface{ Reader() (*sql.Rows,error) }
type Facade struct{}
func (Facade) Open() *native.Database {return nil}
type FacadeAlias=Facade
type ExternalNested = Wrapper[CrossAlias]
type Repository interface{ Parent; Values(context.Context)(Nested,error) }
func EscapedAccessor() any {return private.Database}
func SafeConnection(conn private.Connection)private.Connection{return conn}
type SQLStore interface {Begin(context.Context)(*sql.Tx,error)}
type Tagged struct{ Name string ` + "`bson:\"name\"`" + ` }
func PrivateWire()string{return "Tus-Resumable"}
func DriverError()string{return "UnknownTransactionCommitResult"}
type Safe interface{ Find(context.Context,int64)(bool,error) }
type Branded struct{ AWSAccess string; Original string ` + "`json:\"cloudflareStreamUid\"`" + ` }
func Wrapped() any {return map[string]any{"engine":doc.NewObjectID()}}
func Pipeline() map[string]any {key:="$"+"match"; alias:=key; return map[string]any{"filters":map[string]any{alias:42}}}
func Assign() map[string]any {m:=map[string]any{};k:="$lookup";m[k]=1;return m}
func IndirectMap() map[string]any { k:=privateOp(0); result:=map[string]any{}; result[k]=true; return result }
func PassValue() map[string]int { return map[string]int{pass("$unwind"):3} }
func Static() map[string]any{return map[string]any{"$gt":1}}
func QueryDialect() string{return "SELECT id FROM videos"}
func Input(k string) map[string]any{return map[string]any{k:true}}
func CloudflareStream(ctx context.Context) error{return nil}
func Hardcoded() string {return "cfstream"}
func AuditAction() string{return "request.accepted"}
func Raw(nativeStore *native.Database) *native.Database{return nativeStore}
`
	f, err := parser.ParseFile(files, filename, source, 0)
	if err != nil {
		t.Fatal(err)
	}
	helpers, err := parser.ParseFile(files, owner+"/api/selection.go", `package api
import driver "go.mongodb.org/mongo-driver/v2/mongo"
type CrossAlias = *driver.Cursor
var names = map[int]string{0:"match"}
func privateOp(i int) string { return "$"+names[i] }
func pass(input string) string {return input}
`, 0)
	if err != nil {
		t.Fatal(err)
	}
	input := []*ast.File{f, helpers}
	data := goOutput(t, projectRoot(t), "list", "-deps", "-export", "-json=ImportPath,Export", "context", "database/sql", product+"/extensions/internal/dbconn", "go.mongodb.org/mongo-driver/v2/mongo", "go.mongodb.org/mongo-driver/v2/bson")
	var pkgs []listedPackage
	dec := json.NewDecoder(bytes.NewReader(data))
	for dec.More() {
		var p listedPackage
		if err := dec.Decode(&p); err != nil {
			t.Fatal(err)
		}
		pkgs = append(pkgs, p)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}, Defs: map[*ast.Ident]types.Object{}}
	cfg := types.Config{Importer: archiveImports(pkgs, files)}
	if _, err := cfg.Check(neutral, files, input, info); err != nil {
		t.Fatal(err)
	}
	flow := packageOperatorFlow(input, info)
	all := portIssues{}
	for _, d := range f.Decls {
		switch decl := d.(type) {
		case *ast.GenDecl:
			for _, v := range decl.Specs {
				if sp, ok := v.(*ast.TypeSpec); ok {
					portDeclaration(all, owner, neutral, filename, sp.Name.Name, info.Defs[sp.Name].Type(), sp, info, flow, false)
				}
			}
		case *ast.FuncDecl:
			fn := directCall(info, decl.Name)
			pkg, private := neutral, false
			if fn.Name() == "Raw" {
				pkg = product + "/" + owner + "/internal/store"
				private = nativeAdapter(pkg)
			}
			portDeclaration(all, owner, pkg, filename, fn.Name(), fn.Type(), decl, info, flow, private)
		}
	}
	check := func(symbol, rule, part string, want bool) {
		t.Helper()
		found := false
		for i := range all {
			if i.File != filename || i.Owner != owner {
				t.Fatalf("incomplete diagnostic: %s", i.String())
			}
			if i.Symbol == symbol && (rule == "" || i.Rule == rule) && strings.Contains(i.Evidence, part) {
				found = true
			}
		}
		if found != want {
			t.Errorf("%s %s %s: found=%v want=%v", symbol, rule, part, found, want)
		}
	}
	check("Alias", "native signature", "mongo.Database", true)
	check("FacadeAlias", "native signature", "mongo.Database", true)
	check("Nested", "native signature", "mongo.Cursor", true)
	check("Repository", "native signature", "database/sql.Rows", true)
	check("Repository", "native signature", "mongo.Cursor", true)
	check("SQLStore", "native signature", "database/sql.Tx", true)
	check("Wrapped", "native use", "bson.NewObjectID", true)
	check("Pipeline", "query operator", "$match", true)
	check("ExternalNested", "native signature", "mongo.Cursor", true)
	check("IndirectMap", "query operator", "$match", true)
	check("PassValue", "query operator", "$unwind", true)
	check("Assign", "query operator", "$lookup", true)
	check("Static", "query operator", "$gt", true)
	check("QueryDialect", "SQL statement", "SELECT", true)
	check("CloudflareStream", "vendor public symbol", "cloudflare", true)
	check("Hardcoded", "vendor term", "cfstream", true)
	check("Branded", "vendor field", "AWSAccess", true)
	check("Branded", "vendor term", "cloudflare", true)
	check("Tagged", "native serialization tag", "bson", true)
	check("PrivateWire", "provider wire protocol", "Tus-Resumable", true)
	check("DriverError", "driver error label", "UnknownTransactionCommitResult", true)
	check("EscapedAccessor", "private connection operation", "Database", true)
	for _, safe := range []string{"Raw", "SafeConnection", "Safe", "Input", "AuditAction"} {
		check(safe, "", "", false)
	}
}

func TestVendorCapabilitiesAndHTTPNativeNeeds(t *testing.T) {
	u := gateUnit{owner: "extensions/domains/site/illustration", file: "extensions/domains/site/illustration/extension.json", Declaration: spi.Declaration{ID: "fixture", Register: "Register", Provides: []spi.Capability{{Name: "media.image-upload"}, {Name: "cfstream.create"}}, Requires: []spi.Need{{Name: "mongo.database"}, {Name: "video.search"}}, Contributes: []spi.Contribution{{Slot: "transport.http.routes"}}}}
	v := gateInventory{units: map[string]gateUnit{u.ID: u}}
	issues := graphNeutralPorts(v)
	if len(issues) != 3 {
		t.Fatalf("expected separate vendor key and raw HTTP needs, got %v", issues)
	}
	u.Contributes = []spi.Contribution{{Slot: "database.setup"}}
	u.Provides = nil
	u.Requires = []spi.Need{{Name: "database.connection"}}
	v.units[u.ID] = u
	if r := graphNeutralPorts(v); len(r) != 0 {
		t.Fatalf("private native setup: %v", r)
	}
}
