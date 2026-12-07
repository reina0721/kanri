package arch_test

import (
	"go/ast"
	"go/parser"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/spi"
)

func TestIndependentProjectionDeclaration(t *testing.T) {
	unit := spi.Declaration{ID: "catalog.cards", Register: "Build", Provides: []spi.Capability{{Name: "cards.page", From: "page"}}, Requires: []spi.Need{{Name: "database.connection", To: "settings.Store"}}}
	cases := []struct {
		name string
		edit func(*spi.Manifest)
		want bool
	}{
		{"renamed data provider", func(*spi.Manifest) {}, true},
		{"HTTP contribution", func(m *spi.Manifest) { m.Units[0].Contributes = []spi.Contribution{{Slot: "transport.http.routes"}} }, false},
		{"duplicate provider", func(m *spi.Manifest) { m.Units = append(m.Units, unit) }, false},
		{"unrelated HTTP unit", func(m *spi.Manifest) {
			m.Units = append(m.Units, spi.Declaration{ID: "cards.http", Register: "Routes", Contributes: []spi.Contribution{{Slot: "transport.http.routes"}}})
		}, true},
		{"second output", func(m *spi.Manifest) {
			m.Units[0].Provides = append(m.Units[0].Provides, spi.Capability{Name: "items.writer", From: "writer"})
		}, false},
		{"second input", func(m *spi.Manifest) {
			m.Units[0].Requires = append(m.Units[0].Requires, spi.Need{Name: "items.writer", To: "in.Writer"})
		}, false},
		{"resource lifecycle", func(m *spi.Manifest) { m.Units[0].UnitSink = "in.Lifecycle" }, false},
		{"non-native input", func(m *spi.Manifest) { m.Units[0].Requires = []spi.Need{{Name: "orders", To: "in.Orders"}} }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := spi.Manifest{Format: spi.NamedFormat, Units: []spi.Declaration{unit}}
			tc.edit(&m)
			if (projectionRegister(m) != "") != tc.want {
				t.Fatal("unexpected projection eligibility")
			}
		})
	}
}

func TestProjectionCollectionOwnershipExamples(t *testing.T) {
	const preamble = `package warehouse
import (
 "context"
 native "go.mongodb.org/mongo-driver/v2/mongo"
 data "go.mongodb.org/mongo-driver/v2/bson"
 "go.mongodb.org/mongo-driver/v2/mongo/options"
)
func read(ctx context.Context, db *native.Database, supplied native.Pipeline) {
  _ = data.M{}
  _ = options.Collection
`
	const end = "\n}"
	const opening = `c:=db.Collection("orders")`
	const safe = `sub:=data.A{data.M{"$lookup":data.M{"from":"users","as":"matches","localField":"uuid","foreignField":"id"}}}
 pipe:=native.Pipeline{data.D{{Key:"$facet",Value:data.M{"rows":sub}}}}`
	const read = `_,_ = c.Aggregate(ctx,pipe)`
	const rawOpening = `_,_ = db.Collection("orders").Aggregate(ctx,`
	const facets = `native.Pipeline{data.D{{Key:"$facet",Value:data.M{"rows":data.A{data.M{`
	cases := []struct {
		name, body string
		want       []string
	}{
		{"independent reader and joined collection", opening + "\n" + safe + "\n" + read, []string{"orders", "users"}},
		{"direct local expression", rawOpening + `native.Pipeline{data.D{{Key:"$match",Value:data.M{"active":true}}}})`, []string{"orders"}},
		{"write", opening + `; _,_=c.InsertOne(ctx,data.M{})`, nil},
		{"additional writer", opening + "\n" + safe + "\n" + read + `; _,_=db.Collection("elsewhere").DeleteOne(ctx,data.M{})`, nil},
		{"mixed read and write on same handle", opening + "\n" + safe + "\n" + read + `; _,_=c.DeleteOne(ctx,data.M{})`, nil},
		{"escaped to helper", opening + `; sink(c)`, nil},
		{"escaped through closure", opening + `; f:=func(){_,_=c.Aggregate(ctx,native.Pipeline{})}; f()`, nil},
		{"escaped to interface", opening + `; var holder any=c; _=holder`, nil},
		{"detached read method", opening + `; aggregate:=c.Aggregate; _,_=aggregate(ctx,native.Pipeline{})`, nil},
		{"untracked collection parameter", opening + `; sink(c)` + end + `
func hidden(ctx context.Context, c *native.Collection) { _,_ = c.DeleteMany(ctx,data.M{})`, nil},
		{"promoted native writer", opening + "; sink(c)" + end + "\nfunc hidden(ctx context.Context,wrapped struct{*native.Collection}) { _,_=wrapped.DeleteMany(ctx,data.M{})", nil},
		{"additional promoted native writer", opening + "\n" + safe + "\n" + read + end + "\nfunc hidden(ctx context.Context,wrapped struct{*native.Collection}) { _,_=wrapped.DeleteMany(ctx,data.M{})", nil},
		{"custom BSON registry", `_,_=db.Collection("orders",options.Collection().SetRegistry(data.NewRegistry())).Aggregate(ctx,native.Pipeline{})`, nil},
		{"raw database command", `_ = db.RunCommand(ctx,data.M{})`, nil},
		{"escaped database", `sink(db)`, nil},
		{"dynamic name", `c:=db.Collection(string([]byte("orders"))); _,_=c.Aggregate(ctx,native.Pipeline{})`, nil},
		{"output stage", rawOpening + `native.Pipeline{data.D{{Key:"$out", Value:"copy"}}})`, nil},
		{"merge stage", rawOpening + `native.Pipeline{data.D{{Key:"$merge", Value:"copy"}}})`, nil},
		{"nested output", rawOpening + facets + `"$out":"copy"}}}}}})`, nil},
		{"nested merge", rawOpening + facets + `"$merge":"copy"}}}}}})`, nil},
		{"future unproved operation", rawOpening + `native.Pipeline{data.D{{Key:"$unionWith",Value:"more"}}})`, nil},
		{"dynamic pipeline", rawOpening + `supplied)`, nil},
		{"dynamic stage name", `key:="$match"; ` + rawOpening + `native.Pipeline{data.D{{Key:key,Value:data.M{}}}})`, nil},
		{"mutated nested stage", opening + `; stage:=data.M{"$limit":4}; sub:=data.A{stage}; pipe:=native.Pipeline{data.D{{Key:"$facet",Value:data.M{"rows":sub}}}}; stage["$out"]="copy"; ` + read, nil},
		{"pipeline passed to helper", opening + "\n" + safe + `; sink(pipe); ` + read, nil},
		{"appended pipeline", opening + `; pipe:=append(supplied,data.D{{Key:"$limit",Value:6}}); ` + read, nil},
		{"custom BSON stage", opening + `; _,_=c.Aggregate(ctx,custom{})`, nil},
	}
	root := projectRoot(t)
	pkgs := packages(t, root, "-export", "context", "go.mongodb.org/mongo-driver/v2/mongo", "go.mongodb.org/mongo-driver/v2/bson")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := newSemanticGraph()
			f, err := parser.ParseFile(g.files, "warehouse.go", preamble+tc.body+end+`
type custom struct{}
func (custom) MarshalBSON()([]byte,error){return nil,nil}
func sink(any){}
`, 0)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := g.check(product+"/extensions/domains/site/warehouse", []*ast.File{f}, archiveImports(pkgs, g.files)); err != nil {
				t.Fatal(err)
			}
			reads := map[string][]string{}
			err = verifyProjectionFile(g.files, g.units[0], reads)
			if tc.want == nil {
				if err == nil {
					t.Fatalf("unproved reader accepted: %v", reads)
				}
				if !strings.Contains(err.Error(), "warehouse.go:") {
					t.Fatal(err)
				}
				return
			}
			if err != nil || len(reads) != 1 {
				t.Fatalf("reads=%v: %v", reads, err)
			}
			for _, resources := range reads {
				if !slices.Equal(resources, tc.want) {
					t.Fatalf("reads %v, want %v", resources, tc.want)
				}
			}
		})
	}
}

func TestJoinedProjectionUsesItsBoundConnection(t *testing.T) {
	const owner = "extensions/domains/library/spaces"
	for _, tc := range []struct {
		body string
		want bool
	}{
		{"return projection.New(in.Database), nil", true},
		{"return projection.New(in.Other), nil", false},
		{"return projection.New(in.Database), failure", false},
		{"return projection.New(other.Database), nil", false},
		{"projection:=in; return projection.New(in.Database),nil", false},
	} {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, owner), 0700); err != nil {
			t.Fatal(err)
		}
		source := "package spaces\nimport projection \"" + product + "/" + owner + "/internal/projection\"\nfunc Register(in Ports)(Page,error){" + tc.body + "}\n"
		if err := os.WriteFile(filepath.Join(dir, owner, "extension.go"), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		if got := bindsProjection(t, dir, owner, "Register", "in.Database"); got != tc.want {
			t.Errorf("%s: %v", tc.body, got)
		}
	}
}
