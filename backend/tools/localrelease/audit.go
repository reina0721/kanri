package main

import (
	"archive/zip"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	scannerModule  = "golang.org/x/vuln"
	scannerPackage = scannerModule + "/cmd/govulncheck"
	scannerVersion = "v1.10.0"
	bomModule      = "github.com/CycloneDX/cyclonedx-gomod"
	bomPackage     = bomModule + "/cmd/cyclonedx-gomod"
	bomVersion     = "v1.12.0"
	dbURL          = "https://vuln.go.dev/vulndb.zip"
)

func installTool(modulePath, pkg, version string) (string, error) {
	dir, err := filepath.Abs(filepath.Join(".cache", "tools", "release"))
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	name := filepath.Base(pkg)
	if os.PathSeparator == '\\' {
		name += ".exe"
	}
	path := filepath.Join(dir, name)
	check := func() bool {
		info, err := buildinfo.ReadFile(path)
		return err == nil && info.Main.Path == modulePath && info.Main.Version == version && info.Path == pkg
	}
	if !check() {
		if err := run(goTool([]string{"GOBIN=" + dir, "GOWORK=off", "GOPROXY=https://proxy.golang.org", "GOAUTH=off", "GOVCS=*:off", "GOPRIVATE=", "GONOSUMDB=", "GONOPROXY=none", "GOSUMDB=sum.golang.org"}, "install", pkg+"@"+version)); err != nil {
			return "", err
		}
		if !check() {
			return "", errors.New("installed inspection tool does not match locked module and version")
		}
	}
	return path, nil
}

// Download the complete public Go database. No module, symbol or artifact is
// sent to a lookup endpoint. The SHA-256 identifies the snapshot actually used.
func fetchDatabase(dir string) (string, string, error) {
	client := http.Client{Timeout: 2 * time.Minute, Transport: &http.Transport{Proxy: nil}}
	r, err := client.Get(dbURL)
	if err != nil {
		return "", "", err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("Go vulnerability snapshot HTTP %d", r.StatusCode)
	}
	archive := filepath.Join(dir, "vulndb.zip")
	f, err := os.Create(archive)
	if err != nil {
		return "", "", err
	}
	const maxArchive = 128 << 20
	n, copyErr := io.Copy(f, io.LimitReader(r.Body, maxArchive+1))
	closeErr := f.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		return "", "", err
	}
	if n > maxArchive {
		return "", "", errors.New("Go vulnerability snapshot exceeded download bound")
	}
	hash, err := digest(archive)
	if err != nil {
		return "", "", err
	}
	db := filepath.Join(dir, "db")
	z, err := zip.OpenReader(archive)
	if err != nil {
		return "", "", err
	}
	defer z.Close()
	for _, entry := range z.File {
		name := filepath.FromSlash(entry.Name)
		if !filepath.IsLocal(name) || entry.FileInfo().IsDir() || !entry.Mode().IsRegular() || filepath.Ext(name) != ".json" {
			return "", "", errors.New("invalid vulnerability database entry")
		}
		path := filepath.Join(db, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return "", "", err
		}
		if err := extractEntry(entry, path); err != nil {
			return "", "", err
		}
	}
	abs, err := filepath.Abs(db)
	if err != nil {
		return "", "", err
	}
	path := filepath.ToSlash(abs)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String(), hash, nil
}
func extractEntry(entry *zip.File, path string) error {
	src, err := entry.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	const maxEntry = 48 << 20
	n, copyErr := io.Copy(dst, io.LimitReader(src, maxEntry+1))
	if n > maxEntry {
		copyErr = errors.New("oversized database entry")
	}
	return errors.Join(copyErr, dst.Close())
}

type auditResult struct {
	Format                                                      int
	Status                                                      string
	Scanner, SBOMTool, LicenseTool, DatabaseURL, DatabaseSHA256 string
	VerifiedModules                                             []string
	Scans                                                       []scanResult
}
type scanResult struct {
	Target, Check, File, Status string
	Symbols                     int `json:",omitempty"`
}

func audit(ts []target) (result error) {
	summary := auditResult{Format: 1, Status: "failed", Scanner: scannerPackage + "@" + scannerVersion, SBOMTool: bomPackage + "@" + bomVersion, LicenseTool: licenseModule + "/cmd/license-detector@" + licenseVersion, DatabaseURL: dbURL}
	dir := filepath.Join("dist", "audit")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	defer func() { result = errors.Join(result, writeJSON(filepath.Join(dir, "summary.json"), summary)) }()
	scanner, err := installTool(scannerModule, scannerPackage, scannerVersion)
	if err != nil {
		return err
	}
	bom, err := installTool(bomModule, bomPackage, bomVersion)
	if err != nil {
		return err
	}
	for _, mod := range []string{".", "kernel", "contracts"} {
		if err := run(goTool(nil, "-C", mod, "mod", "verify")); err != nil {
			return err
		}
		summary.VerifiedModules = append(summary.VerifiedModules, mod)
	}
	tmp, err := os.MkdirTemp(filepath.Join(".cache", "tmp"), "release-db-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	db, hash, err := fetchDatabase(tmp)
	if err != nil {
		return err
	}
	summary.DatabaseSHA256 = hash
	if err := os.Rename(filepath.Join(tmp, "vulndb.zip"), filepath.Join(dir, "vulndb-"+hash+".zip")); err != nil {
		return err
	}
	var inspected []manifest
	record := func(t target, check, file string, err error) {
		state := "passed"
		if err != nil {
			state = "failed"
			result = errors.Join(result, fmt.Errorf("%s / %s: %w", t.name(), check, err))
		}
		summary.Scans = append(summary.Scans, scanResult{Target: t.name(), Check: check, File: file, Status: state})
	}
	for _, t := range ts {
		env := append(t.env(), "GOPROXY=off", "GOSUMDB=off", "GOVCS=*:off", "GOTELEMETRY=off")
		m, err := readManifest(t)
		if err != nil {
			return err
		}
		current, err := inventory(env)
		if err != nil {
			return err
		}
		if len(current) != len(m.Binaries) {
			return errors.New("command set changed after build")
		}
		inspected = append(inspected, m)
		sourceReport := "source-" + t.name() + ".txt"
		f, err := os.Create(filepath.Join(dir, sourceReport))
		if err != nil {
			return err
		}
		cmd := tool(scanner, env, "-show", "verbose", "-db", db, "-mode", "source", "./...", "./kernel/...", "./contracts/...")
		cmd.Stdout, cmd.Stderr = f, f
		record(t, "source reachability", sourceReport, errors.Join(cmd.Run(), f.Close()))
		for i, a := range m.Binaries {
			in := current[i]
			if a.Command != in.Command || a.Profile != in.Profile || a.SourceSHA256 != in.SourceSHA256 || a.ProfileSHA256 != in.ProfileSHA256 || a.BindingSHA256 != in.BindingSHA256 || filepath.Base(a.File) != a.File {
				return errors.New("sources or command differ from recorded binary manifest")
			}
			path := filepath.Join("dist", a.File)
			h, err := digest(path)
			if err != nil {
				return err
			}
			if h != a.SHA256 {
				return errors.New("artifact SHA-256 mismatch")
			}
			filename := a.File + ".cdx.json"
			bomArgs := []string{"bin", "-json", "-noserial", "-notimestamp", "-std", "-version", "0.0.0+src." + a.SourceSHA256, "-output", filepath.Join(dir, filename), path}
			err = run(tool(bom, env, bomArgs...))
			if err == nil {
				err = verifyBOM(filepath.Join(dir, filename), a)
			}
			record(t, "binary component inventory", filename, err)
			file := a.File + ".vuln.txt"
			f, err := os.Create(filepath.Join(dir, file))
			if err != nil {
				return err
			}
			cmd := tool(scanner, env, "-show", "verbose", "-db", db, "-mode", "binary", path)
			cmd.Stdout, cmd.Stderr = f, f
			scanErr := errors.Join(cmd.Run(), f.Close())
			raw, inspectErr := tool(scanner, env, "-mode", "extract", path).Output()
			count := 0
			if inspectErr == nil {
				count, inspectErr = inspectSymbols(raw, t, a)
			}
			record(t, "binary symbol scan", file, errors.Join(scanErr, inspectErr))
			summary.Scans[len(summary.Scans)-1].Symbols = count
		}
	}
	record(target{"all", "modules"}, "license documents and detector evidence", "licenses.json", licenses(dir, inspected))
	if result == nil {
		summary.Status = "passed"
	}
	return result
}

// Cross-check the third-party modules read from the local executable against its SBOM.
func verifyBOM(path string, a artifact) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var doc struct {
		BOMFormat  string
		Components []struct{ Name, Version string }
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return err
	}
	if doc.BOMFormat != "CycloneDX" {
		return errors.New("unexpected SBOM format")
	}
	versions := map[string]string{}
	for _, comp := range doc.Components {
		versions[comp.Name] = comp.Version
	}
	for _, m := range a.Modules {
		if m.Path == modulePath || strings.HasPrefix(m.Path, modulePath+"/") {
			continue
		}
		if versions[m.Path] != m.Version {
			return fmt.Errorf("binary module missing from SBOM: %s@%s", m.Path, m.Version)
		}
	}
	return nil
}
