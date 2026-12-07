package arch_test

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStorageReadinessWithoutNativePool(t *testing.T) {
	f := platformCheckout(t, "storage-write-readiness-replacement")
	const profile = "writercheck"
	selected := []string{"system.config.source", "system.telemetry.logger", "system.http.accept", "domains.probes.http", "domains.probes.require-writer"}
	consumer, err := os.ReadFile(filepath.Join(f.root, "tests/arch/testdata/favoritesremoval/plan/main.go"))
	if err != nil {
		t.Fatal(err)
	}
	writeRemovalFile(t, filepath.Join(f.dir, "cmd", profile, "main.go"), bytes.ReplaceAll(consumer, []byte("/catalog/testshape"), []byte("/catalog/"+profile)))
	// Confirm the positive dependency control before deleting any native source.
	native := string(f.command("full dependencies", "go", []string{"list", "-deps", "./cmd/server"}, 0))
	for _, path := range []string{product + "/extensions/system/storage", "go.mongodb.org/mongo-driver/v2/mongo"} {
		if !strings.Contains(native, path+"\n") {
			t.Fatal("missing positive native control", path)
		}
	}
	f.remove("extensions/system/storage")
	f.remove("extensions/integrations/datastoredoc")
	writeRemovalProfile(f, profile, selected)
	regenerateRemovalProfile(f, profile)
	if diagnostic := f.catalog("check", profile, 1); !strings.Contains(diagnostic, "storage.write-readiness") || !strings.Contains(diagnostic, "domains.probes.require-writer") {
		t.Fatal("missing writer accepted or wrong diagnostic", diagnostic)
	}
	missing := f.binary(profile)
	if diagnostic := string(f.command("missing writer preflight", missing, nil, 1)); !strings.Contains(diagnostic, "storage.write-readiness") {
		t.Fatal("missing writer started", diagnostic)
	}
	const alt = "system.altwriter"
	dir := filepath.Join(f.dir, "extensions/system/altwriter")
	writeRemovalFile(t, filepath.Join(dir, "extension.json"), []byte(`{
  "format":2, "id":"system.altwriter","version":"1.0.0","spi":{"major":1,"minMinor":0,"maxMinor":0},
  "units":[{"id":"system.altwriter","register":"Register","provides":[{"name":"storage.write-readiness","version":"1.0.0","from":"check"}]}]
}`))
	writeRemovalFile(t, filepath.Join(dir, "extension.go"), []byte(`package altwriter
import ("context"; "errors"; "sync/atomic")
func Register() (check func(context.Context) error, err error) {
	var calls atomic.Int32
	return func(ctx context.Context) error {
		if err := ctx.Err(); err != nil { return err }
		if calls.Add(1) != 1 { return errors.New("writer unavailable") }
		return nil
	}, nil
}
`))
	writeRemovalProfile(f, profile, append(selected, alt))
	regenerateRemovalProfile(f, profile)
	f.catalog("check", profile, 0)
	f.startCold()
	exe := f.binary(profile)
	deps := string(f.command("replacement dependencies", "go", []string{"list", "-deps", "./cmd/" + profile}, 0))
	binary, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{product + "/extensions/system/storage", "go.mongodb.org/mongo-driver/"} {
		if strings.Contains(deps, forbidden) || bytes.Contains(binary, []byte(forbidden)) {
			t.Fatal("native writer still linked", forbidden)
		}
	}
	checkCopyRoutes(t, exe,
		copyRequest{"/healthz", http.StatusOK, `{"status":"ok"}`},
		copyRequest{"/readyz", http.StatusOK, `{"status":"ready"}`},
		copyRequest{"/readyz", http.StatusServiceUnavailable, `{"status":"unavailable"}`})
	t.Log("removed native pool; missing writer diagnosed; cold replacement has no Mongo dependency; health 200, ready 200 then 503")
}
