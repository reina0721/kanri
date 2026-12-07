package arch_test

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/tests/support/mongotest"
	"github.com/reina0721/kanri/backend/tests/support/testcheckout"
	"github.com/reina0721/kanri/backend/tools/extcatalog/manifestfile"
)

type permissionCounter struct{ file, signature, name string }

func countPermissionResources(t *testing.T, root string) {
	t.Helper()
	for _, probe := range []permissionCounter{
		{"extensions/system/http/internal/listener/server.go", "func New(", "listener"},
		{"extensions/system/storage/internal/registry/registry.go", "func NewWithCatalog(", "pool"},
		{"extensions/integrations/maildelivery/internal/delivery/send.go", "func New(", "smtp"},
		{"extensions/integrations/maildelivery/internal/client/connect.go", "func New(", "smtp-connect"},
	} {
		file := filepath.Join(root, probe.file)
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		a := strings.Index(s, probe.signature)
		if a < 0 || strings.Count(s, probe.signature) != 1 {
			t.Fatal("missing constructor", probe.file, probe.signature)
		}
		i := strings.Index(s[a:], " {")
		if i < 0 {
			t.Fatal("missing body", probe.file)
		}
		at := a + i + 2
		code := "\nif err:=countPermissionConstruction();err!=nil {panic(err)}\n"
		s = s[:at] + code + s[at:]
		s = strings.Replace(s, "import (", "import (\n probeos \"os\"\n probepath \"path/filepath\" ", 1)
		s += fmt.Sprintf("\nfunc countPermissionConstruction()error{f,err:=probeos.OpenFile(probepath.Join(probeos.Getenv(\"DOKI_RBAC_COUNTER_DIR\"),%q),probeos.O_CREATE|probeos.O_APPEND|probeos.O_WRONLY,0600);if err!=nil{return err};_,err=f.Write([]byte{1});closeErr:=f.Close();if err!=nil{return err};return closeErr}\n", probe.name)
		if err = os.WriteFile(file, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func permissionCounts(t *testing.T, root string) map[string]int {
	t.Helper()
	m := map[string]int{}
	for _, name := range []string{"config", "pool", "listener", "smtp", "smtp-connect"} {
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		m[name] = len(b)
	}
	return m
}
func editPermissionJSON[T any](t *testing.T, path string, edit func(*T)) {
	t.Helper()
	var v T
	if err := manifestfile.Read(path, &v); err != nil {
		t.Fatal(err)
	}
	edit(&v)
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, append(b, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestFullProfileRequiresPathPermissionBeforeIO(t *testing.T) {
	for _, mode := range []string{"matching", "removed", "incompatible", "missing contribution", "incompatible contribution"} {
		t.Run(mode, func(t *testing.T) {
			f := platformCheckout(t, "matrix4-rbac-"+mode)
			copyFrom := filepath.Join(f.root, "tests/arch/testdata/permissionprobe")
			if err := testcheckout.Copy(filepath.Join(f.dir, "cmd", "permissionprobe"), copyFrom); err != nil {
				t.Fatal(err)
			}
			countPermissionResources(t, f.dir)
			const leaf = "extensions/domains/identity/rbac"
			stamp := func(rel string) string {
				b, e := os.ReadFile(filepath.Join(f.dir, rel))
				if e != nil {
					t.Fatal(e)
				}
				return fmt.Sprintf("%x", sha256.Sum256(b))
			}
			before := stamp(leaf + "/extension.json")
			// Keep all protected route consumers and all other RBAC units in both scenarios.
			if mode == "removed" {
				for _, name := range []string{"permission.go", "path.go", "internal/store/path_permission.go"} {
					f.remove(leaf + "/" + name)
				}
				editPermissionJSON(t, filepath.Join(f.dir, leaf, "extension.json"), func(m *spi.Manifest) {
					m.Units = slices.DeleteFunc(m.Units, func(u spi.Declaration) bool {
						return u.ID == "domains.rbac.path" || u.ID == "domains.rbac.effective-paths"
					})
				})
				editPermissionJSON(t, filepath.Join(f.dir, "extensions/catalog/serverfull/profile.json"), func(p *spi.Profile) {
					p.Selected = slices.DeleteFunc(p.Selected, func(id string) bool { return id == "domains.rbac.path" || id == "domains.rbac.effective-paths" })
				})
			}
			if mode == "incompatible" {
				editPermissionJSON(t, filepath.Join(f.dir, leaf, "extension.json"), func(m *spi.Manifest) {
					for i := range m.Units {
						if m.Units[i].ID == "domains.rbac.path" {
							m.Units[i].Provides[0].Version.Major = 2
							return
						}
					}
					t.Fatal("missing provider")
				})
			}
			if mode == "missing contribution" {
				editPermissionJSON(t, filepath.Join(f.dir, "extensions/catalog/serverfull/profile.json"), func(p *spi.Profile) {
					p.Selected = slices.DeleteFunc(p.Selected, func(id string) bool { return id == "domains.rbac.path-proof" })
				})
			}
			if mode == "incompatible contribution" {
				editPermissionJSON(t, filepath.Join(f.dir, leaf, "extension.json"), func(m *spi.Manifest) {
					for i := range m.Units {
						if m.Units[i].ID == "domains.rbac.path-proof" {
							m.Units[i].Contributes[0].Major = 2
							return
						}
					}
					t.Fatal("missing contributed path proof")
				})
			}
			for file := range f.catalogs() {
				f.remove("extensions/catalog/" + file)
			}
			if mode != "matching" {
				f.startCold()
			}
			f.catalog("generate", "serverfull", 0)
			f.catalog("generate", "minimal", 0)
			f.catalog("check", "minimal", 0)
			want := 0
			if mode != "matching" {
				want = 1
			}
			strict := f.catalog("check", "serverfull", want)
			candidate := f.binary("permissionprobe")
			countDir := t.TempDir()
			env := []string{"DOKI_RBAC_COUNTER_DIR=" + countDir}
			if mode == "matching" {
				listener, err := net.Listen("tcp", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				port := listener.Addr().(*net.TCPAddr).Port
				if err = listener.Close(); err != nil {
					t.Fatal(err)
				}
				_, db := mongotest.MongoDatabase(t, 60*time.Second)
				env = append(env, "DOKI_RBAC_HTTP_PORT="+strconv.Itoa(port), "DOKI_RBAC_DB_NAME="+db.Name(),
					"KANRI_TEST_MONGODB_URI="+os.Getenv("KANRI_TEST_MONGODB_URI"))
			}
			runtime := f.command("start serverfull", candidate, []string{"serverfull"}, want, env...)
			observed := permissionCounts(t, countDir)
			if mode == "matching" {
				for _, k := range []string{"config", "pool", "listener", "smtp"} {
					if observed[k] != 1 {
						t.Fatalf("positive control %s=%d: %s", k, observed[k], runtime)
					}
				}
			} else {
				for k, n := range observed {
					if n != 0 {
						t.Fatalf("preflight invoked %s %d times", k, n)
					}
				}
				for _, response := range []string{strict, string(runtime)} {
					evidence := []string{"serverfull", "domains.rbac.path-proof", "rbac.path@1", "candidates"}
					if strings.Contains(mode, "contribution") {
						evidence = []string{"serverfull", "platform.sessionguard", "sessionguard.permission-check@1", "exactly one contributor"}
					}
					for _, token := range evidence {
						if !strings.Contains(response, token) {
							t.Fatalf("missing %q: %s", token, response)
						}
					}
				}
				if mode == "incompatible" && !strings.Contains(strict, "domains.rbac.path") {
					t.Fatal("incompatible provider absent from diagnosis", strict)
				}
				exe := f.binary("server")
				out := f.command("production server preflight", exe, nil, 1)
				assertSafeAssemblyFailure(t, out, nil)
			}
			minimalDir := t.TempDir()
			f.command("start minimal", candidate, []string{"minimal"}, 0, "DOKI_RBAC_COUNTER_DIR="+minimalDir)
			for k, n := range permissionCounts(t, minimalDir) {
				if k != "config" && n != 0 {
					t.Fatalf("minimal constructed %s", k)
				}
			}
			record := struct {
				Scenario, ManifestBefore, ManifestAfter, GeneratedCatalog string
				Counts                                                    map[string]int
				Commands                                                  []archiveCommand
			}{mode, before, stamp(leaf + "/extension.json"), f.compiledCatalogDigest("serverfull"), observed, f.data.Commands}
			writeMatrixEvidence(t, "matrix4-rbac-"+mode, record)
		})
	}
}
