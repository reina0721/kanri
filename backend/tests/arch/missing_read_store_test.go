package arch_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Keep the normal host and its actual routes. Poison the configuration reader
// so a late rejection cannot look like a successful preflight.
func requireMissingStoreBeforeIO(t *testing.T, f *archiveFixture, shape string, chosen []string, owner, missing string) {
	t.Helper()
	writeRemovalProfile(f, shape, chosen)
	f.catalog("generate", shape, 0)
	if diagnostic := f.catalog("check", shape, 1); !strings.Contains(diagnostic, owner) || !strings.Contains(diagnostic, missing) {
		t.Fatal(diagnostic)
	}
	main := filepath.Join(f.dir, "cmd", shape, "main.go")
	data, err := os.ReadFile(main)
	if err != nil {
		t.Fatal(err)
	}
	const hook = "return map[string]string{\"SERVER_TLS_MODE\""
	if strings.Count(string(data), hook) != 1 {
		t.Fatal("missing configuration instrumentation point")
	}
	const trip = "panic(\"configuration I/O before missing store rejection\")\n"
	writeRemovalFile(t, main, []byte(strings.Replace(string(data), hook, trip+hook, 1)))
	exe := filepath.Join(f.binDir, exeName("without-store"))
	f.command("compile missing store", "go", []string{"build", "-mod=readonly", "-o", exe, "./cmd/" + shape}, 0)
	diagnostic := string(f.command("refuse before loading configuration", exe, nil, 1))
	if !strings.Contains(diagnostic, owner) || !strings.Contains(diagnostic, missing) || strings.Contains(diagnostic, "panic:") {
		t.Fatal(diagnostic)
	}
	writeRemovalFile(t, main, data)
}
