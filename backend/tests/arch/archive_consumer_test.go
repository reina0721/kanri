package arch_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/tests/support/testcheckout"
)

type archiveEvent struct {
	Kind, Owner, Detail string
	Valid               bool
}
type archiveCommand struct {
	Step       string
	Exit       int
	Diagnostic string `json:",omitempty"`
}
type archiveRun struct {
	Profile          string
	ExecutableSHA256 string
	ObservedEffects  map[string]int
	Exit             int
	Events           []archiveEvent
	HTTPStatus       int `json:",omitempty"`
}
type archivePackage struct {
	ImportPath string
	Standard   bool
	ForTest    string   `json:",omitempty"`
	Imports    []string `json:",omitempty"`
}
type archiveModule struct{ Path, Version string }
type archiveAudit struct {
	Case                                                         string
	Input, Kernel, Contracts, Adapter, SourceBefore, SourceAfter map[string]string
	CatalogBefore, CatalogAfter                                  map[string]string
	Selected                                                     map[string][]string
	Commands                                                     []archiveCommand
	Processes                                                    []archiveRun
	Modules                                                      []archiveModule
	LinkedModules                                                map[string][]archiveModule
	Dependencies                                                 map[string][]archivePackage
	ColdCacheInitiallyEmpty                                      bool
	GoModuleFile                                                 string
}
type archiveFixture struct {
	observeListeners                    bool
	t                                   *testing.T
	root, sdk, dir, binDir, tool, cache string
	data                                archiveAudit
}

func archiveHashes(t *testing.T, root string, selectFile func(string) bool) map[string]string {
	t.Helper()
	sums := map[string]string{}
	err := filepath.WalkDir(root, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, file)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			return nil
		}
		if !selectFile(rel) {
			return nil
		}
		b, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		s := sha256.Sum256(b)
		sums[rel] = hex.EncodeToString(s[:])
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return sums
}

func (f *archiveFixture) command(step, name string, args []string, want int, env ...string) []byte {
	f.t.Helper()
	cmd := isolatedCommand(f.t, f.dir, name, args...)
	if name == f.tool {
		// extcatalog runs native go mod/list commands in this fixture.
		cmd.Env = append(testcheckout.BuildEnv(), "GOWORK=off", "GOPROXY=off", "GOSUMDB=off")
	}
	cmd.Env = append(cmd.Env, env...)
	if name == "go" && f.cache != "" {
		cmd.Env = append(cmd.Env, "GOCACHE="+f.cache)
	}
	return f.observeCommand(step, cmd, want)
}

func (f *archiveFixture) observeCommand(step string, cmd *exec.Cmd, want int) []byte {
	f.t.Helper()
	out, err := cmd.CombinedOutput()
	n := 0
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		n = exit.ExitCode()
	} else if err != nil {
		f.t.Fatal(step, err)
	}
	e := archiveCommand{Step: step, Exit: n}
	if n != 0 {
		e.Diagnostic = strings.TrimSpace(string(out))
	}
	f.data.Commands = append(f.data.Commands, e)
	if n != want {
		f.t.Fatalf("%s: exit %d, want %d\n%s", step, n, want, out)
	}
	return out
}
func (f *archiveFixture) catalog(mode, profile string, want int) string {
	f.t.Helper()
	return string(f.command(mode+" "+profile, f.tool, []string{mode, "-root", f.dir, "-profile", profile}, want))
}

// The compiler and generator do not need access to the writable replica set.
func (f *archiveFixture) databaseTest(step, pkg string) []byte {
	f.t.Helper()
	exe := filepath.Join(f.binDir, exeName(pkg+".test"))
	f.command("compile "+pkg, "go", []string{"test", "-c", "-mod=readonly", "-p=3", "-o", exe, "./tests/" + pkg}, 0)
	cmd := isolatedCommand(f.t, filepath.Join(f.dir, "tests", pkg), exe, "-test.v")
	cmd.Env = append(cmd.Env, "KANRI_TEST_MONGODB_URI="+os.Getenv("KANRI_TEST_MONGODB_URI"))
	return f.observeCommand(step, cmd, 0)
}

func archiveInputHashes(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]bool{}
	if err := testcheckout.Walk(root, func(name string, d fs.DirEntry) error {
		if !d.IsDir() {
			files[name] = true
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return archiveHashes(t, root, func(name string) bool { return files[name] })
}

func TestArchiveEvidenceExcludesPrivateInputs(t *testing.T) {
	root, copyDir := t.TempDir(), t.TempDir()
	private := rand.Text()
	for name, data := range map[string]string{"extension.go": "package fixture", ".env": private, "secrets/" + private + ".json": private} {
		writeRemovalFile(t, filepath.Join(root, name), []byte(data))
	}
	if err := testcheckout.Copy(copyDir, root); err != nil {
		t.Fatal(err)
	}
	input := archiveInputHashes(t, root)
	staged := archiveHashes(t, copyDir, func(string) bool { return true })
	if len(input) != 1 || input["extension.go"] == "" || !reflect.DeepEqual(input, staged) {
		t.Fatal("archive fingerprint includes a private input or omits the staged source")
	}
	encoded, err := json.Marshal(archiveAudit{Input: input, SourceBefore: staged})
	if err != nil || bytes.Contains(encoded, []byte(private)) {
		t.Fatal("archive evidence included a private marker or could not be encoded", err)
	}
}

func (f *archiveFixture) binary(profile string) string {
	f.t.Helper()
	exe := filepath.Join(f.binDir, exeName(profile))
	f.command("build "+profile, "go", []string{"build", "-p=3", "-mod=readonly", "-o", exe, "./cmd/" + profile}, 0)
	data := f.command("go version -m "+profile, "go", []string{"version", "-m", "-json", exe}, 0)
	var linked struct {
		Path string
		Main archiveModule
		Deps []archiveModule
	}
	if err := json.Unmarshal(data, &linked); err != nil {
		f.t.Fatal(err)
	}
	if linked.Path != linked.Main.Path+"/cmd/"+profile {
		f.t.Fatalf("unexpected executable %s for %s", linked.Path, profile)
	}
	if f.data.LinkedModules == nil {
		f.data.LinkedModules = map[string][]archiveModule{}
	}
	f.data.LinkedModules[profile] = append([]archiveModule{linked.Main}, linked.Deps...)
	for _, dep := range linked.Deps {
		if retiredDependency(dep.Path) || (profile == "minimal" || profile == "archive") && dep.Path != product+"/kernel" && dep.Path != product+"/contracts" {
			f.t.Fatalf("%s executable unexpectedly links module %s", profile, dep.Path)
		}
	}
	return exe
}

func (f *archiveFixture) run(profile string, valid bool, wantExit int) archiveRun {
	f.t.Helper()
	file := filepath.Join(f.dir, "input.archive")
	payload := "archive fixture"
	expected := sha256.Sum256([]byte(payload))
	if !valid {
		payload = "damaged"
	}
	if err := os.WriteFile(file, []byte(hex.EncodeToString(expected[:])+"\n"+payload), 0600); err != nil {
		f.t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(f.t.Context(), 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(f.binDir, exeName(profile)))
	cmd.Dir = f.dir
	// Fresh environment isolates all site, MongoDB and provider configuration.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "SystemRoot=" + os.Getenv("SystemRoot"), "TMP=" + f.binDir, "TEMP=" + f.binDir, "TMPDIR=" + f.binDir}
	if profile != "minimal" {
		cmd.Env = append(cmd.Env, "ARCHIVE_FILE="+file)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		f.t.Fatal(err)
	}
	defer stdin.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		f.t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err = cmd.Start(); err != nil {
		f.t.Fatal(err)
	}
	r := archiveRun{Profile: profile}
	binary, err := os.ReadFile(cmd.Path)
	if err != nil {
		f.t.Fatal(err)
	}
	sum := sha256.Sum256(binary)
	r.ExecutableSHA256 = hex.EncodeToString(sum[:])
	r.ObservedEffects = map[string]int{"load": 0, "construct": 0, "open": 0, "listen-attempt": 0, "pool-attempt": 0, "smtp-attempt": 0}
	scanner := bufio.NewScanner(out)
	var ready, result, stop bool
	var listener string
	for scanner.Scan() {
		var e archiveEvent
		if err := json.Unmarshal(scanner.Bytes(), &e); err != nil {
			f.t.Fatal(err, string(scanner.Bytes()))
		}
		r.Events = append(r.Events, e)
		if _, counted := r.ObservedEffects[e.Kind]; counted {
			r.ObservedEffects[e.Kind]++
		}
		switch e.Kind {
		case "ready":
			ready = true
		case "result":
			result = true
		case "listen":
			listener = e.Detail
		}
		if ready && result && wantExit == 0 && !stop {
			if f.observeListeners {
				r.ObservedEffects["process-listeners"] = processListeners(f.t, cmd.Process.Pid)
				if r.ObservedEffects["process-listeners"] != 0 {
					f.t.Fatal("unexpected listening socket", r)
				}
			}
			if listener != "" {
				if !strings.HasPrefix(listener, "127.0.0.1:") {
					f.t.Fatal("unexpected fixture listener", listener)
				}
				client := http.Client{Timeout: 3 * time.Second}
				resp, err := client.Get("http://" + listener + "/")
				if err != nil {
					f.t.Fatal(err)
				}
				r.HTTPStatus = resp.StatusCode
				resp.Body.Close()
			}
			_, err = io.WriteString(stdin, "stop\n")
			if err != nil {
				f.t.Fatal(err)
			}
			stop = true
		}
	}
	if err = scanner.Err(); err != nil {
		f.t.Fatal(err)
	}
	err = cmd.Wait()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		r.Exit = exit.ExitCode()
	} else if err != nil {
		f.t.Fatal(err)
	}
	f.data.Processes = append(f.data.Processes, r)
	if r.Exit != wantExit {
		f.t.Fatalf("%s exit=%d want=%d events=%+v stderr=%s", profile, r.Exit, wantExit, r.Events, stderr.String())
	}
	if wantExit == 2 {
		for effect, count := range r.ObservedEffects {
			if count != 0 {
				f.t.Fatalf("preflight %s effects: %d", effect, count)
			}
		}
		if len(r.Events) != 1 || r.Events[0].Kind != "preflight" {
			f.t.Fatalf("application effects before diagnostic: %+v", r)
		}
		return r
	}
	counts := map[string]int{}
	for _, e := range r.Events {
		counts[e.Kind+"/"+e.Owner]++
		if e.Kind == "result" {
			if e.Valid != valid || e.Owner != "archive-task" {
				f.t.Fatal("incorrect result", e)
			}
			if profile == "minimal" {
				if e.Detail != "PORTABLE TASK" {
					f.t.Fatal("bad memory data", e)
				}
			} else {
				actual := sha256.Sum256([]byte(payload))
				if e.Detail != hex.EncodeToString(actual[:]) {
					f.t.Fatal("bad calculated checksum", e)
				}
			}
		}
	}
	if !result || counts["read/archive-task"] != 1 || counts["acquire/platform.driver"] != 1 || counts["release/platform.driver"] != 1 {
		f.t.Fatalf("task observation: %+v", r)
	}
	if profile == "minimal" {
		if counts["open/system.files"] != 0 || counts["load/system.files"] != 0 {
			f.t.Fatal("minimal required disk input", r)
		}
	} else if counts["open/system.files"] != 1 || counts["release/system.files"] != 1 {
		f.t.Fatal("file handle ledger", r)
	}
	if profile == "serverfull" {
		if r.ObservedEffects["pool-attempt"] != 1 || r.ObservedEffects["smtp-attempt"] != 1 {
			f.t.Fatal("uninstrumented outbound boundaries", r)
		}
		if r.HTTPStatus != 204 || counts["listen-attempt/system.http"] != 1 || counts["release/system.http"] != 1 {
			f.t.Fatal("transport not actually run", r)
		}
	} else if counts["listen-attempt/system.http"] != 0 {
		f.t.Fatal("unexpected HTTP listener", r)
	} else if r.ObservedEffects["pool-attempt"] != 0 || r.ObservedEffects["smtp-attempt"] != 0 {
		f.t.Fatal("task profile selected outbound doubles", r)
	}
	if valid && (!ready || counts["stopped/"+profile] != 1) {
		f.t.Fatal("missing ready or clean stop", r)
	}
	if !valid && !slices.ContainsFunc(r.Events, func(e archiveEvent) bool {
		return e.Kind == "failure" && strings.Contains(e.Detail, "archive checksum mismatch")
	}) {
		f.t.Fatal("lost task failure", r)
	}
	return r
}

func (f *archiveFixture) dependencies(profile string, removed ...string) {
	f.t.Helper()
	data := f.command("go list -deps -test -json "+profile, "go", []string{"list", "-mod=readonly", "-deps", "-test", "-json", "./cmd/" + profile}, 0)
	decoder := json.NewDecoder(bytes.NewReader(data))
	var deps []archivePackage
	for {
		var pkg archivePackage
		if err := decoder.Decode(&pkg); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			f.t.Fatal(err)
		}
		deps = append(deps, pkg)
		if !pkg.Standard && !under(pkg.ImportPath, "example.test/independent") && !under(pkg.ImportPath, product+"/kernel") && !under(pkg.ImportPath, product+"/contracts") {
			f.t.Fatalf("external product imports %s", pkg.ImportPath)
		}
		for _, target := range removed {
			if under(pkg.ImportPath, "example.test/independent/extensions/"+target) {
				f.t.Fatalf("%s still imports %s", profile, pkg.ImportPath)
			}
		}
	}
	f.data.Dependencies[profile] = deps
}

func (f *archiveFixture) remove(rel string) {
	f.t.Helper()
	target := filepath.Join(f.dir, filepath.FromSlash(rel))
	physical, err := filepath.EvalSymlinks(target)
	if err != nil {
		f.t.Fatal(err)
	}
	r, err := filepath.Rel(f.dir, physical)
	if err != nil || !filepath.IsLocal(r) || r == "." || filepath.ToSlash(r) != rel {
		f.t.Fatal("refused to remove", target)
	}
	if err = os.RemoveAll(physical); err != nil {
		f.t.Fatal(err)
	}
}
func (f *archiveFixture) sources() map[string]string {
	return archiveHashes(f.t, filepath.Join(f.dir, "extensions"), func(p string) bool {
		return !inCatalogPackage("extensions/"+p) && !strings.HasPrefix(p, "assemble/")
	})
}

func (f *archiveFixture) compiledCatalogDigest(profile string) string {
	f.t.Helper()
	files := f.command("list compiled "+profile+" binding", "go", []string{"list", "-mod=readonly", "-f", "{{join .GoFiles \" \"}}", "./extensions/catalog/" + profile}, 0)
	var generated []string
	for _, name := range strings.Fields(string(files)) {
		if emittedFixtureFile.MatchString(name) {
			generated = append(generated, name)
		}
	}
	if len(generated) != 1 {
		f.t.Fatalf("profile %s compiled bindings %v", profile, generated)
	}
	data, err := os.ReadFile(filepath.Join(f.dir, "extensions/catalog", profile, generated[0]))
	if err != nil {
		f.t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
func (f *archiveFixture) catalogs() map[string]string {
	return archiveHashes(f.t, filepath.Join(f.dir, "extensions/catalog"), func(p string) bool { return strings.HasSuffix(p, "_gen.go") })
}

func (f *archiveFixture) startCold() {
	f.t.Helper()
	f.cache = f.t.TempDir()
	entries, err := os.ReadDir(f.cache)
	if err != nil || len(entries) > 0 {
		f.t.Fatal("build cache is not empty", err)
	}
	f.data.ColdCacheInitiallyEmpty = true
}

func (f *archiveFixture) finish() {
	f.t.Helper()
	f.data.SourceAfter = f.sources()
	f.data.CatalogAfter = f.catalogs()
	for _, m := range []string{"kernel", "contracts"} {
		sum := archiveHashes(f.t, filepath.Join(f.sdk, m), func(string) bool { return true })
		want := f.data.Kernel
		if m == "contracts" {
			want = f.data.Contracts
		}
		if !reflect.DeepEqual(sum, want) {
			f.t.Fatalf("%s source changed during experiment", m)
		}
	}
	var modules []archiveModule
	mods := f.command("go list -m -json all", "go", []string{"list", "-m", "-json", "all"}, 0)
	dec := json.NewDecoder(bytes.NewReader(mods))
	for {
		var m archiveModule
		if err := dec.Decode(&m); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			f.t.Fatal(err)
		}
		modules = append(modules, m)
	}
	if len(modules) != 3 || modules[0].Path != "example.test/independent" || modules[1].Path != product+"/contracts" || modules[2].Path != product+"/kernel" {
		f.t.Fatal("unexpected module graph", modules)
	}
	f.data.Modules = modules
	for _, run := range f.data.Processes {
		f.t.Logf("%s process %s exit=%d, observations=%d", f.data.Case, run.Profile, run.Exit, len(run.Events))
	}
	writeMatrixEvidence(f.t, f.data.Case, f.data)
}

func TestExternalArchiveConsumption(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping external cold-build archive test in -short (L1) mode")
	}
	root := projectRoot(t)
	// Pin the tested modules, adapter and generator together. Every scenario
	// consumes its own copy; another checkout or edit cannot alter a live test.
	snapshot := t.TempDir()
	for _, rel := range []string{"kernel", "contracts", "extensions/assemble", "tools/extcatalog"} {
		source := filepath.Join(root, rel)
		target := filepath.Join(snapshot, rel)
		if err := testcheckout.Copy(target, source); err != nil {
			t.Fatal(err)
		}
		all := func(string) bool { return true }
		if !reflect.DeepEqual(archiveInputHashes(t, source), archiveHashes(t, target, all)) {
			t.Fatalf("source changed while pinning %s", rel)
		}
	}
	writeLocalConsumerModule(t, snapshot, snapshot, product, "kernel", "contracts")
	if modBytes, err := os.ReadFile(filepath.Join(snapshot, "go.mod")); err == nil {
		if err := os.WriteFile(filepath.Join(snapshot, "go.mod"), append(modBytes, []byte("\nrequire go.yaml.in/yaml/v3 v3.0.6\n")...), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if sumBytes, err := os.ReadFile(filepath.Join(root, "go.sum")); err == nil {
		if err := os.WriteFile(filepath.Join(snapshot, "go.sum"), sumBytes, 0644); err != nil {
			t.Fatal(err)
		}
	}
	tool := filepath.Join(t.TempDir(), exeName("extcatalog"))
	if b, err := isolatedCommand(t, snapshot, "go", "build", "-mod=readonly", "-o", tool, "./tools/extcatalog").CombinedOutput(); err != nil {
		t.Fatalf("build tool from pinned source: %v\n%s", err, b)
	}
	fixture := filepath.Join(root, "tests/compat/testdata/archive")
	for _, name := range []string{"matrix1-delete-domains", "matrix2-delete-http", "matrix4-remove-provider", "matrix4-version", "matrix6-archive", "external-named-readers"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := testcheckout.Copy(dir, fixture); err != nil {
				t.Fatal(err)
			}
			sdk := t.TempDir()
			for _, rel := range []string{"contracts", "kernel"} {
				if err := testcheckout.Copy(filepath.Join(sdk, rel), filepath.Join(snapshot, rel)); err != nil {
					t.Fatal(err)
				}
			}
			standaloneModules(t, dir, sdk, "contracts", "kernel")
			f := &archiveFixture{t: t, root: root, sdk: sdk, dir: dir, binDir: t.TempDir(), tool: tool, data: archiveAudit{Case: name, Selected: map[string][]string{}, Dependencies: map[string][]archivePackage{}}}
			all := func(string) bool { return true }
			f.data.Kernel = archiveHashes(t, filepath.Join(snapshot, "kernel"), all)
			f.data.Contracts = archiveHashes(t, filepath.Join(snapshot, "contracts"), all)
			f.data.Input = archiveInputHashes(t, fixture)
			b, err := os.ReadFile(filepath.Join(dir, "go.mod"))
			if err != nil {
				t.Fatal(err)
			}
			f.data.GoModuleFile = strings.ReplaceAll(string(b), filepath.ToSlash(sdk), "<isolated-sdk>")
			f.command("install local assemble template", tool, []string{"template", "-root", dir}, 0)
			f.data.Adapter = archiveHashes(t, filepath.Join(dir, "extensions/assemble"), all)
			for k, v := range f.data.Adapter {
				orig, err := os.ReadFile(filepath.Join(snapshot, "extensions/assemble", k))
				if err != nil {
					t.Fatal(err)
				}
				sum := sha256.Sum256(orig)
				if hex.EncodeToString(sum[:]) != v {
					t.Fatalf("adapter mismatch %s", k)
				}
			}
			for _, p := range []string{"archive", "minimal", "serverfull"} {
				f.catalog("generate", p, 0)
				f.catalog("check", p, 0)
				var profile struct{ Selected []string }
				b, err := os.ReadFile(filepath.Join(dir, "extensions/catalog", p, "profile.json"))
				if err != nil {
					t.Fatal(err)
				}
				if err = json.Unmarshal(b, &profile); err != nil {
					t.Fatal(err)
				}
				f.data.Selected[p] = profile.Selected
			}
			f.data.SourceBefore = f.sources()
			f.data.CatalogBefore = f.catalogs()
			if name == "external-named-readers" {
				verifyExternalArchiveReaders(f)
				f.finish()
				return
			}
			if name == "matrix6-archive" {
				f.startCold()
				f.binary("archive")
				f.run("archive", true, 0)
				f.run("archive", false, 1)
				f.dependencies("archive", "system/http", "platform/memorycheck", "system/memory")
				f.finish()
				return
			}
			f.binary("serverfull")
			f.run("serverfull", true, 0)
			var diag []string
			var removed []string
			switch name {
			case "matrix1-delete-domains":
				f.remove("extensions/domains")
				diag = []string{"domains.digest", "serverfull"}
				removed = []string{"domains"}
			case "matrix2-delete-http":
				f.remove("extensions/system/http")
				diag = []string{"system.http", "serverfull"}
				removed = []string{"system/http"}
			case "matrix4-remove-provider":
				f.remove("extensions/system/files")
				diag = []string{"domains.digest", "archive.input@1", "system.files", "serverfull"}
				removed = []string{"system/files"}
			case "matrix4-version":
				file := filepath.Join(dir, "extensions/system/files/extension.json")
				b, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				var doc map[string]any
				if err = json.Unmarshal(b, &doc); err != nil {
					t.Fatal(err)
				}
				unit := doc["units"].([]any)[0].(map[string]any)
				unit["provides"].([]any)[0].(map[string]any)["version"] = "2.0.0"
				changed, err := json.MarshalIndent(doc, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(file, changed, 0644); err != nil {
					t.Fatal(err)
				}
				diag = []string{"domains.digest", "archive.input@1", "archive.input@2", "serverfull"}
				removed = []string{"system/files"}
			}
			for file := range f.data.CatalogBefore {
				f.remove("extensions/catalog/" + file)
			}
			f.startCold()
			f.catalog("generate", "minimal", 0)
			f.catalog("check", "minimal", 0)
			f.binary("minimal")
			f.run("minimal", true, 0)
			f.dependencies("minimal", append(removed, "domains", "system/http")...)
			f.catalog("generate", "serverfull", 0)
			diagnostic := f.catalog("check", "serverfull", 1)
			f.binary("serverfull")
			negative := f.run("serverfull", true, 2)
			for _, word := range diag {
				if !strings.Contains(diagnostic, word) || !strings.Contains(negative.Events[0].Detail, word) {
					t.Fatal("missing matching preflight diagnostic", word, diagnostic, negative)
				}
			}
			f.dependencies("serverfull", removed...)
			f.finish()
		})
	}
}
