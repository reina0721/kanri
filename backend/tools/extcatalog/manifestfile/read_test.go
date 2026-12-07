package manifestfile_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/tools/extcatalog/manifestfile"
)

func TestReadManifestPreservesTheLastValidInventory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "extension.json")
	const document = `{"format":2,"id":"system.fixture","version":"1.0.0","spi":{"major":1,"minMinor":0,"maxMinor":0},
"units":[{"id":"system.fixture","register":"Bind","requires":[{"name":"clock.read","range":"1.2","to":"in.Clock"}]}]}`
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(document)
	var m spi.Manifest
	if err := manifestfile.Read(path, &m); err != nil {
		t.Fatal(err)
	}
	original := m.Units[0].Requires[0]
	if original.Range != (spi.Span{Major: 1, MinMinor: 2, MaxMinor: 2}) || original.To != "in.Clock" {
		t.Fatal(original)
	}
	write(strings.Replace(document, `"range":"1.2"`, `"range":"2.0","range":"1.2"`, 1))
	if err := manifestfile.Read(path, &m); err == nil || !strings.Contains(err.Error(), "duplicate field") || m.Units[0].Requires[0] != original {
		t.Fatalf("invalid source changed a usable inventory: %v", err)
	}
	for _, unsupported := range []any{nil, (*spi.Manifest)(nil), &struct{}{}} {
		if err := manifestfile.Read(path, unsupported); err == nil {
			t.Fatalf("unexpectedly accepted %T", unsupported)
		}
	}
}
