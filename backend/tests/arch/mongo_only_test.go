package arch_test

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/tests/support/testcheckout"
)

func TestMongoPoolWithoutHTTPReceiver(t *testing.T) {
	f := productCheckout(t, "mongo-only", true)
	f.remove("extensions/system/http")
	writeRemovalProfile(f, "mongoonly", []string{"system.database.pool"})
	f.catalog("generate", "mongoonly", 0)
	f.catalog("check", "mongoonly", 0)
	fixture := filepath.Join(f.root, "tests/arch/testdata/mongo-only")
	if err := testcheckout.Copy(filepath.Join(f.dir, "tests/mongoonly"), fixture); err != nil {
		t.Fatal(err)
	}
	deps := f.command("list Mongo-only product closure", "go", []string{"list", "-mod=readonly", "-deps", "-test", "-f", "{{.ImportPath}}", "./tests/mongoonly"}, 0)
	for _, dep := range strings.Fields(string(deps)) {
		for _, owner := range []string{"extensions/system/http", "extensions/system/outboundhttp", "extensions/system/observability", "extensions/domains"} {
			if under(dep, product+"/"+owner) {
				t.Fatal("Mongo-only product imports unrelated owner", dep)
			}
		}
	}
	out := f.databaseTest("start and drain Mongo-only product", "mongoonly")
	if !bytes.Contains(out, []byte("--- PASS: TestGeneratedMongoOnlyPool ")) {
		t.Fatal("Mongo-only fixture did not execute")
	}
}
