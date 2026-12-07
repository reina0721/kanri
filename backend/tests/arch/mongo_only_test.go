package arch_test

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/tests/support/testcheckout"
)

func TestMongoPoolWithoutHTTPReceiver(t *testing.T) {
	f := productCheckout(t, "storage-only", true)
	f.remove("extensions/system/http")
	writeRemovalProfile(f, "mongoonly", []string{
		"integrations.datastoreembedded.driver",
		"system.config.topology-store",
		"system.storage.drivers",
		"system.storage.registry",
	})
	f.catalog("generate", "mongoonly", 0)
	f.catalog("check", "mongoonly", 0)
	fixture := filepath.Join(f.root, "tests/arch/testdata/mongo-only")
	if err := testcheckout.Copy(filepath.Join(f.dir, "tests/mongoonly"), fixture); err != nil {
		t.Fatal(err)
	}
	deps := f.command("list storage-only product closure", "go", []string{"list", "-mod=readonly", "-deps", "-test", "-f", "{{.ImportPath}}", "./tests/mongoonly"}, 0)
	for _, dep := range strings.Fields(string(deps)) {
		for _, owner := range []string{"extensions/system/http", "extensions/system/outboundhttp", "extensions/system/observability", "extensions/domains"} {
			if under(dep, product+"/"+owner) {
				t.Fatal("storage-only product imports unrelated owner", dep)
			}
		}
	}
	out := f.command("start and drain storage-only product", "go", []string{"test", "-v", "./tests/mongoonly"}, 0)
	if !bytes.Contains(out, []byte("--- PASS: TestGeneratedMongoOnlyPool ")) {
		t.Fatal("storage-only fixture did not execute")
	}
}
