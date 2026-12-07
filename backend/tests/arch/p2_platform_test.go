package arch_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/spi"

	"github.com/reina0721/kanri/backend/tests/support/testcheckout"
	"github.com/reina0721/kanri/backend/tools/extcatalog/manifestfile"
)

// Both experiments use a private copy of the product and its generator. Only
// testdata is rewritten to point at the local module. Product files keep their bytes.
func platformCheckout(t *testing.T, scenario string) *archiveFixture {
	return productCheckout(t, scenario, false)
}

func productCheckout(t *testing.T, scenario string, withoutDomains bool) *archiveFixture {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping cold-build architecture test in -short (L1) mode")
	}
	root, dir := projectRoot(t), t.TempDir()
	// The command's test closure imports the generated DTO fixture even in a
	// checkout without the HTTP owner. Keep that independent profile available
	// for the -deps -test query, alongside the code under test.
	parts := []string{"kernel", "contracts", "extensions", "cmd/server", "tools/extcatalog"}
	if !withoutDomains {
		parts = append(parts, "tests/compat", "tests/support")
	}
	for _, rel := range parts {
		source := filepath.Join(root, rel)
		if !withoutDomains {
			if err := testcheckout.Copy(filepath.Join(dir, rel), source); err != nil {
				t.Fatal(err)
			}
			continue
		}
		err := testcheckout.Walk(source, func(name string, entry fs.DirEntry) error {
			if entry.IsDir() && (entry.Name() == "testdata" || rel == "extensions" && name == "domains") {
				return filepath.SkipDir
			}
			if entry.IsDir() || strings.HasSuffix(name, "_test.go") || emittedFixtureFile.MatchString(entry.Name()) {
				return nil
			}
			data, err := os.ReadFile(filepath.Join(source, filepath.FromSlash(name)))
			if err != nil {
				return err
			}
			writeRemovalFile(t, filepath.Join(dir, rel, filepath.FromSlash(name)), data)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, rel := range []string{"go.mod", "go.sum"} {
		b, err := testcheckout.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		if rel == "go.mod" {
			b = append(b, []byte("\nreplace "+product+"/kernel => ./kernel\nreplace "+product+"/contracts => ./contracts\n")...)
		}
		if err = os.WriteFile(filepath.Join(dir, rel), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	f := &archiveFixture{t: t, root: root, dir: dir, sdk: dir, binDir: t.TempDir(), data: archiveAudit{Case: scenario, Selected: map[string][]string{}, Dependencies: map[string][]archivePackage{}}}
	f.tool = filepath.Join(f.binDir, exeName("extcatalog"))
	f.command("build generator", "go", []string{"build", "-mod=readonly", "-o", f.tool, "./tools/extcatalog"}, 0)
	return f
}

func TestProductWithoutDomains(t *testing.T) {
	f := productCheckout(t, "matrix1-product-without-domains", true)
	stageArchiveTask(t, f.root, f.dir)
	for _, path := range []string{"extensions/domains", "tests/compat", ".env"} {
		if _, err := os.Stat(filepath.Join(f.dir, path)); !os.IsNotExist(err) {
			t.Fatalf("unexpected checkout input %s: %v", path, err)
		}
	}
	if generated := f.catalogs(); len(generated) != 0 {
		t.Fatalf("checkout already contains generated variants: %v", generated)
	}
	f.data.SourceBefore = f.sources()
	f.startCold()
	f.catalog("generate", "minimal", 0)
	f.catalog("check", "minimal", 0)
	f.binary("minimal")
	f.observeListeners = true
	f.run("minimal", true, 0)
	f.platformDependencies("minimal", "extensions/domains", "extensions/system/http", "extensions/system/storage", "extensions/catalog/serverfull")
	f.catalog("generate", "serverfull", 0)
	f.checkFullPreflight("full preflight without domains", f.removedSelectedUnits("extensions/domains"),
		`missing selected unit "domains.probes.http"`, `missing selected unit "domains.probes.require-writer"`)
	f.data.SourceAfter = f.sources()
	f.data.CatalogAfter = f.catalogs()
	writeMatrixEvidence(t, f.data.Case, f.data)
}

// extcatalog diagnoses the broken topology. The actual binary emits one bounded
// terminal event even when assembly fails before an instance logger exists.
func (f *archiveFixture) checkFullPreflight(step string, missingUnits []string, missing ...string) {
	f.t.Helper()
	strict := f.catalog("check", "serverfull", 1)
	for _, detail := range append([]string{`profile "serverfull"`}, missing...) {
		if !strings.Contains(strict, detail) {
			f.t.Fatalf("static preflight missed %q", detail)
		}
	}
	raw := f.command(step, f.binary("server"), nil, 1)
	assertSafeAssemblyFailure(f.t, raw, missingUnits)
}

// Derive the expected diagnostic independently from the removed physical leaf
// declarations and the selection used to generate this fixture's executable.
func (f *archiveFixture) removedSelectedUnits(directory string) []string {
	f.t.Helper()
	if _, err := os.Stat(filepath.Join(f.dir, directory)); !os.IsNotExist(err) {
		f.t.Fatal("expected a physically removed extension directory", directory)
	}
	profileData, err := testcheckout.ReadFile(filepath.Join(f.dir, "extensions/catalog/serverfull/profile.json"))
	if err != nil {
		f.t.Fatal(err)
	}
	var profile spi.Profile
	if err := json.Unmarshal(profileData, &profile); err != nil {
		f.t.Fatal(err)
	}
	declared := make(map[string]bool)
	dir := filepath.Join(f.root, directory)
	err = testcheckout.Walk(dir, func(name string, entry fs.DirEntry) error {
		if entry.IsDir() || entry.Name() != "extension.json" {
			return nil
		}
		data, err := testcheckout.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			return err
		}
		var manifest struct {
			Units []struct{ ID string }
		}
		if err := json.Unmarshal(data, &manifest); err != nil {
			return err
		}
		for _, unit := range manifest.Units {
			declared[unit.ID] = true
		}
		return nil
	})
	if err != nil {
		f.t.Fatal(err)
	}
	var missing []string
	for _, id := range profile.Selected {
		if declared[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		f.t.Fatal("fixture did not remove any selected declarations")
	}
	return missing
}

func assertSafeAssemblyFailure(t *testing.T, raw []byte, missingUnits []string) {
	t.Helper()
	var record struct {
		Time                       time.Time
		Level, Msg, Profile, Phase string
		MissingUnits               json.RawMessage `json:"missing_units"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&record); err != nil || record.Time.IsZero() || record.Level != "ERROR" ||
		record.Msg != "server stopped" || record.Profile != "serverfull" || record.Phase != "assemble" {
		t.Fatal("server must report a single safe assembly failure")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		t.Fatal("unexpected output after the terminal event")
	}
	if len(missingUnits) == 0 {
		if record.MissingUnits != nil {
			t.Fatal("provider resolution incorrectly reported a physically missing declaration")
		}
		return
	}
	var observed []string
	if err := json.Unmarshal(record.MissingUnits, &observed); err != nil || !slices.Equal(observed, missingUnits) {
		t.Fatal("terminal diagnostic does not match the removed selected declarations")
	}
}

func stageArchiveTask(t *testing.T, root, dir string) {
	t.Helper()
	fixture := filepath.Join(root, "tests/compat/testdata/archive")
	for _, rel := range []string{"extensions/system/memory", "extensions/platform/memorycheck", "extensions/platform/driver", "extensions/integrations/report", "trace", "runner", "cmd/minimal"} {
		err := testcheckout.Walk(filepath.Join(fixture, rel), func(file string, entry fs.DirEntry) error {
			name := filepath.Join(rel, filepath.FromSlash(file))
			target := filepath.Join(dir, name)
			if entry.IsDir() {
				return os.MkdirAll(target, 0755)
			}
			b, err := os.ReadFile(filepath.Join(fixture, name))
			if err != nil {
				return err
			}
			return os.WriteFile(target, bytes.ReplaceAll(b, []byte("example.test/independent"), []byte(product)), 0644)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	rel := "extensions/catalog/minimal/profile.json"
	b, err := os.ReadFile(filepath.Join(fixture, rel))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, rel), b, 0644); err != nil {
		t.Fatal(err)
	}
}

func (f *archiveFixture) platformDependencies(command string, forbidden ...string) {
	f.t.Helper()
	b := f.command("go list -deps -test "+command, "go", []string{"list", "-mod=readonly", "-deps", "-test", "-f", "{{.ImportPath}}", "./cmd/" + command}, 0)
	for _, name := range strings.Fields(string(b)) {
		f.data.Dependencies[command] = append(f.data.Dependencies[command], archivePackage{ImportPath: name})
		for _, bad := range forbidden {
			if under(name, product+"/"+bad) {
				f.t.Fatalf("%s imports removed owner %s", command, name)
			}
		}
	}
}

func writeMatrixEvidence(t *testing.T, name string, data any) {
	t.Helper()
	dir := os.Getenv("DOKI_P6_ARCH_EVIDENCE")
	if dir == "" {
		return
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(filepath.Join(projectRoot(t), ".cache", "architecture-evidence", "P6"), abs)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		t.Fatal("expected a run directory under backend/.cache/architecture-evidence/P6")
	}
	if err = os.MkdirAll(abs, 0755); err != nil {
		t.Fatal(err)
	}
	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(abs, name+".json")
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		t.Fatal(err)
	}
	_, err = out.Write(append(b, '\n'))
	if err != nil {
		out.Close()
		t.Fatal(err)
	}
	if err = out.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestPlatformRemoveNativeHTTP(t *testing.T) {
	f := platformCheckout(t, "matrix2-native-http")
	stageArchiveTask(t, f.root, f.dir)
	for _, profile := range []string{"minimal", "serverfull"} {
		b, err := os.ReadFile(filepath.Join(f.dir, "extensions/catalog", profile, "profile.json"))
		if err != nil {
			t.Fatal(err)
		}
		var p spi.Profile
		if err = json.Unmarshal(b, &p); err != nil {
			t.Fatal(err)
		}
		f.data.Selected[profile] = p.Selected
		f.catalog("generate", profile, 0)
		f.catalog("check", profile, 0)
	}
	httpSources := archiveHashes(t, filepath.Join(f.dir, "extensions/system/http"), func(string) bool { return true })
	if len(httpSources) < 2 || httpSources["extension.go"] == "" || !slices.Contains(f.data.Selected["serverfull"], "system.http.accept") {
		t.Fatal("expected native HTTP owner")
	}
	f.data.SourceBefore = f.sources()
	f.data.CatalogBefore = f.catalogs()
	f.remove("extensions/system/http")
	for file := range f.data.CatalogBefore {
		f.remove("extensions/catalog/" + file)
	}
	f.startCold()
	f.catalog("generate", "minimal", 0)
	f.catalog("check", "minimal", 0)
	f.binary("minimal")
	f.observeListeners = true
	task := f.run("minimal", true, 0)
	f.platformDependencies("minimal", "extensions/system/http", "extensions/platform/webpolicy", "extensions/system/storage", "extensions/domains")
	var caps []string
	for _, rel := range []string{"system/memory", "platform/memorycheck", "platform/driver", "integrations/report"} {
		var m spi.Manifest
		if err := manifestfile.Read(filepath.Join(f.dir, "extensions", rel, "extension.json"), &m); err != nil {
			t.Fatal(err)
		}
		for _, u := range m.Units {
			if slices.Contains(f.data.Selected["minimal"], u.ID) {
				for _, c := range u.Provides {
					caps = append(caps, c.Name+"@1")
				}
			}
		}
	}
	slices.Sort(caps)
	f.catalog("generate", "serverfull", 0)
	f.checkFullPreflight("site startup without configuration", f.removedSelectedUnits("extensions/system/http"),
		`missing selected unit "system.http.accept"`, `missing selected unit "system.http.metrics"`,
		"unit domains.probes.http orphan contribution transport.http.routes@1")
	f.platformDependencies("server", "extensions/system/http")
	f.data.SourceAfter = f.sources()
	f.data.CatalogAfter = f.catalogs()
	if len(f.data.SourceBefore)-len(f.data.SourceAfter) != len(httpSources) {
		t.Fatal("wrong number of physically removed files")
	}
	for rel, sum := range f.data.SourceAfter {
		if f.data.SourceBefore[rel] != sum {
			t.Fatal("changed consumer", rel)
		}
	}
	writeMatrixEvidence(t, f.data.Case, struct {
		Archive          archiveAudit
		Removed          map[string]string
		TaskCapabilities []string
		TaskInput        string
		TaskListeners    int
	}{f.data, httpSources, caps, "portable task", task.ObservedEffects["process-listeners"]})
}

func TestFullPreflightWithoutWriterBridge(t *testing.T) {
	f := platformCheckout(t, "full-without-primary-readiness")
	path := filepath.Join(f.dir, "extensions/catalog/serverfull/profile.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var profile spi.Profile
	if err := json.Unmarshal(data, &profile); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(profile.Selected, "domains.probes.require-writer") || !slices.Contains(profile.Selected, "system.storage.role-facades") {
		t.Fatal("expected full profile to select the primary requirement and provider")
	}
	profile.Selected = slices.DeleteFunc(profile.Selected, func(id string) bool { return id == "system.storage.role-facades" })
	data, err = json.MarshalIndent(profile, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeRemovalFile(t, path, append(data, '\n'))
	regenerateRemovalProfile(f, "serverfull")
	f.checkFullPreflight("full preflight without MongoDB readiness", nil, "domains.probes.require-writer requires storage.write-readiness@1")
}

func processListeners(t *testing.T, pid int) int {
	t.Helper()
	p := strconv.Itoa(pid)
	switch runtime.GOOS {
	case "windows":
		cmd := exec.CommandContext(t.Context(), "netstat", "-ano", "-p", "tcp")
		cmd.Env = testcheckout.RuntimeEnv()
		b, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Fields(line)
			if len(f) == 5 && strings.EqualFold(f[0], "TCP") && f[4] == p && (f[2] == "0.0.0.0:0" || f[2] == "[::]:0") {
				n++
			}
		}
		return n
	case "linux":
		base := filepath.Join("/proc", p)
		fd, err := os.ReadDir(filepath.Join(base, "fd"))
		if err != nil {
			t.Fatal(err)
		}
		owned := map[string]bool{}
		for _, e := range fd {
			to, err := os.Readlink(filepath.Join(base, "fd", e.Name()))
			if err == nil {
				owned[to] = true
			}
		}
		n := 0
		for _, proto := range []string{"tcp", "tcp6"} {
			b, err := os.ReadFile(filepath.Join(base, "net", proto))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			s := bufio.NewScanner(bytes.NewReader(b))
			for s.Scan() {
				f := strings.Fields(s.Text())
				if len(f) > 9 && f[3] == "0A" && owned["socket:["+f[9]+"]"] {
					n++
				}
			}
			if err := s.Err(); err != nil {
				t.Fatal(err)
			}
		}
		return n
	default:
		cmd := exec.CommandContext(t.Context(), "lsof", "-nP", "-a", "-p", p, "-iTCP", "-sTCP:LISTEN")
		cmd.Env = testcheckout.RuntimeEnv()
		b, err := cmd.CombinedOutput()
		if e, ok := err.(*exec.ExitError); ok && e.ExitCode() == 1 && len(b) == 0 {
			return 0
		}
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(strings.TrimSpace(string(b)), "\n")
	}
}
