package arch_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/tools/extcatalog/manifestfile"
)

// domainCopyMarker dynamically derives a positive binary control marker owned by
// each domain leaf without maintaining a centralized hardcoded registry:
//   - assets has no HTTP routes or user-facing locale; use its journal error.
//   - probes serves machine health JSON; use its unavailable status literal.
//   - HTTP domain leaves with internal/locales/en.json use their first sorted
//     English message so physical deletion proves 0 bytes of embedded i18n survive.
//   - Any future non-HTTP domain leaf without en.json falls back to its first
//     declared unit ID so optional/background leaves require zero test edits.
func domainCopyMarker(t *testing.T, ownerDir string, manifest spi.Manifest) string {
	t.Helper()
	switch filepath.Base(ownerDir) {
	case "assets":
		return "media signing requires its own committed reservation"
	case "probes":
		return "{\"status\":\"unavailable\"}"
	}
	raw, err := os.ReadFile(filepath.Join(ownerDir, "internal", "locales", "en.json"))
	if err == nil {
		var entries map[string]string
		if err := json.Unmarshal(raw, &entries); err != nil {
			t.Fatalf("%s: parse en.json: %v", ownerDir, err)
		}
		for _, k := range slices.Sorted(maps.Keys(entries)) {
			if msg := strings.TrimSpace(entries[k]); msg != "" {
				return msg
			}
		}
		t.Fatalf("%s: en.json has no non-empty message entries", ownerDir)
	}
	if !os.IsNotExist(err) {
		t.Fatalf("%s: read en.json for physical removal marker: %v", ownerDir, err)
	}
	for _, u := range manifest.Units {
		if strings.TrimSpace(u.ID) != "" {
			return u.ID
		}
	}
	t.Fatalf("%s: no en.json or unit ID available as physical removal marker", ownerDir)
	return ""
}

func TestDomainExpressionPhysicalRemoval(t *testing.T) {
	f := platformCheckout(t, "domain-expression-physical-removal")
	positive, err := os.ReadFile(f.binary("server"))
	if err != nil {
		t.Fatal(err)
	}
	fullDeps := strings.Fields(string(f.command("full dependencies", "go", []string{"list", "-deps", "./cmd/server"}, 0)))
	selected := selectedLeaves(t, f.dir, "serverfull")
	dirs := domainRemovalManifests(t, f.dir, selected)
	if len(dirs) == 0 {
		t.Fatal("no selected serverfull domain leaves discovered for physical removal check")
	}
	mainSource, err := os.ReadFile(filepath.Join(f.root, "tests/arch/testdata/favoritesremoval/plan/main.go"))
	if err != nil {
		t.Fatal(err)
	}
	writeRemovalFile(t, filepath.Join(f.dir, "cmd/copycut/main.go"), bytes.ReplaceAll(mainSource, []byte("/catalog/testshape"), []byte("/catalog/copycut")))
	for _, manifestPath := range dirs {
		var manifest spi.Manifest
		if err := manifestfile.Read(manifestPath, &manifest); err != nil {
			t.Fatalf("%s: %v", manifestPath, err)
		}
		dir := filepath.Dir(manifestPath)
		name := filepath.Base(dir)
		relative, err := filepath.Rel(f.dir, dir)
		if err != nil {
			t.Fatal(err)
		}
		owner := filepath.ToSlash(relative)
		marker := domainCopyMarker(t, dir, manifest)
		if marker == "" || !bytes.Contains(positive, []byte(marker)) || !linkedDomain(fullDeps, owner) {
			t.Fatalf("invalid full control owner %s marker %q", owner, marker)
		}
		if !t.Run(name, func(t *testing.T) {
			cut := *f
			cut.t = t
			// Hold the exact bytes outside the module for the next independent case.
			saved := filepath.Join(t.TempDir(), "removed-owner")
			if err := os.Rename(dir, saved); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatal("owner still present", err)
			}
			t.Cleanup(func() {
				if err := os.Rename(saved, dir); err != nil {
					t.Fatal(err)
				}
			})
			selected := []string{"system.config.source", "system.telemetry.logger", "system.http.accept"}
			req := copyRequest{"/healthz", http.StatusOK, `{"status":"ok"}`}
			if name == "probes" {
				req = copyRequest{"/healthz", http.StatusNotFound, "404 page not found\n"}
			} else {
				selected = append(selected, "domains.probes.http")
			}
			writeRemovalProfile(&cut, "copycut", selected)
			regenerateRemovalProfile(&cut, "copycut")
			cut.catalog("check", "copycut", 0)
			cut.startCold()
			exe := cut.binary("copycut")
			data, err := os.ReadFile(exe)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(data, []byte(marker)) {
				t.Fatalf("removed %s retained its owned resource %q", owner, marker)
			}
			deps := strings.Fields(string(cut.command("cut dependencies", "go", []string{"list", "-deps", "./cmd/copycut"}, 0)))
			if linkedDomain(deps, owner) {
				t.Fatal("deleted leaf linked into survivor", owner)
			}
			checkCopyRoutes(t, exe, req)
			evidence := struct {
				Owner, Marker, FullSHA256, CutSHA256, Route, Body string
				Cold                                              bool
				Selected, FullDependencies, CutDependencies       []string
			}{
				owner, marker, fmt.Sprintf("%x", sha256.Sum256(positive)), fmt.Sprintf("%x", sha256.Sum256(data)), req.path, req.body, cut.data.ColdCacheInitiallyEmpty, selected, fullDeps, deps,
			}
			writeMatrixEvidence(t, "domain-copy-"+name, evidence)
			t.Logf("owner=%s full marker present, cut marker absent, cut dependencies=%d, GET %s %d %q", owner, len(deps), req.path, req.status, req.body)
		}) {
			return
		}
	}
}
func domainRemovalManifests(t *testing.T, module string, selected map[string]bool) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(module, "extensions/domains/*/*/extension.json"))
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(paths)
	var owners []string
	for _, path := range paths {
		relDir, err := filepath.Rel(module, filepath.Dir(path))
		if err != nil {
			t.Fatal(err)
		}
		if !selected[filepath.ToSlash(relDir)] {
			continue
		}
		owners = append(owners, path)
	}
	return owners
}

func linkedDomain(deps []string, owner string) bool {
	for _, dep := range deps {
		if under(dep, product+"/"+owner) {
			return true
		}
	}
	return false
}

// Run the real selected owners, HTTP listener and generated catalog. The fixture
// supplies only a deterministic stdin shutdown so this works on Windows and Unix.
func checkSurvivingCopyRoute(t *testing.T, exe, route, want string) {
	t.Helper()
	checkCopyRoutes(t, exe, copyRequest{route, http.StatusOK, want})
}

type copyRequest struct {
	path   string
	status int
	body   string
}

func checkCopyRoutes(t *testing.T, exe string, requests ...copyRequest) {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "serve")
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"SystemRoot=" + os.Getenv("SystemRoot"), "SERVER_HOST=127.0.0.1", "SERVER_PORT=" + port, "SERVER_ENV=dev", "SERVER_TLS_MODE=proxy", "LOG_LEVEL=error"}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = io.WriteString(stdin, "stop\n")
		_ = stdin.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("survivor exit: %v %s", err, stderr.String())
		}
	}()
	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		if scanner.Text() != "matrix site ready" {
			continue
		}
		client := http.Client{Timeout: 5 * time.Second}
		defer client.CloseIdleConnections()
		for _, req := range requests {
			resp, err := client.Get("http://" + address + req.path)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != req.status || string(body) != req.body {
				t.Fatalf("GET %s: got %d %q, want %d %q", req.path, resp.StatusCode, body, req.status, req.body)
			}
		}
		return
	}
	t.Fatalf("surviving site did not report ready: %v", scanner.Err())
}
