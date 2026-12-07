package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

const licenseModule = "github.com/go-enry/go-license-detector/v4"
const licenseVersion = "v4.3.1"

var allowedProductionLicenses = map[string]bool{
	"MIT":           true,
	"MIT-0":         true,
	"Apache-2.0":    true,
	"BSD-2-Clause":  true,
	"BSD-3-Clause":  true,
	"ISC":           true,
	"0BSD":          true,
	"Unlicense":     true,
	"CC0-1.0":       true,
	"BlueOak-1.0.0": true,
}

func validateLicenses(rows []licenseEvidence) error {
	var violations []string
	for _, row := range rows {
		if row.Review || len(row.Identified) == 0 {
			violations = append(violations, fmt.Sprintf("%s@%s: unrecognized or missing license (review required)", row.Module, row.Version))
			continue
		}
		for _, lic := range row.Identified {
			if !allowedProductionLicenses[lic] {
				violations = append(violations, fmt.Sprintf("%s@%s: disallowed license %q (not in permissive SPDX allowlist)", row.Module, row.Version, lic))
			}
		}
	}
	if len(violations) > 0 {
		slices.Sort(violations)
		return fmt.Errorf("production license policy check failed (%d violations):\n  %s", len(violations), strings.Join(violations, "\n  "))
	}
	return nil
}

type licenseFile struct{ Name, SHA256 string }
type licenseMatch struct {
	File, License string
	Confidence    float64
}

type licenseEvidence struct {
	Module, Version string
	Documents       []licenseFile
	Identified      []string
	Review          bool
	Matches         []licenseMatch
}

func legalFile(name string) bool {
	name = strings.ToUpper(name)
	for _, prefix := range []string{"LICENSE", "LICENCE", "COPYING", "NOTICE", "PATENTS", "UNLICENSE"} {
		if name == prefix || strings.HasPrefix(name, prefix+".") || strings.HasPrefix(name, prefix+"-") {
			return true
		}
	}
	return false
}

func licenses(dir string, manifests []manifest) error {
	detector, err := installTool(licenseModule, licenseModule+"/cmd/license-detector", licenseVersion)
	if err != nil {
		return err
	}
	locations := map[string]string{}
	// Only allow license/notice files at the module root. Never scan the
	// checkout, private deployment configuration, or a source repository URL.
	inputs := map[string]module{}
	inputs["std@"+runtime.Version()] = module{"std", runtime.Version(), ""}
	locations["std@"+runtime.Version()] = runtime.GOROOT()
	for _, manifest := range manifests {
		for _, a := range manifest.Binaries {
			for _, m := range a.Modules {
				if m.Path != modulePath && !strings.HasPrefix(m.Path, modulePath+"/") {
					inputs[m.Path+"@"+m.Version] = m
				}
			}
		}
	}
	var keys []string
	for k := range inputs {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	scanDir, err := os.MkdirTemp(filepath.Join(".cache", "tmp"), "license-texts-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scanDir)
	var downloadArgs = []string{"mod", "download", "-json"}
	for _, k := range keys {
		if inputs[k].Path != "std" {
			downloadArgs = append(downloadArgs, k)
		}
	}
	if len(downloadArgs) > 3 {
		cmd := goTool([]string{"GOWORK=off", "GOPROXY=off", "GOSUMDB=off", "GOVCS=*:off"}, downloadArgs...)
		cmd.Dir = scanDir
		out, err := cmd.Output()
		if err != nil {
			return err
		}
		dec := json.NewDecoder(bytes.NewReader(out))
		for {
			var m struct{ Path, Version, Dir string }
			if err := dec.Decode(&m); err == io.EOF {
				break
			} else if err != nil {
				return err
			}
			locations[m.Path+"@"+m.Version] = m.Dir
		}
	}
	var rows []licenseEvidence
	var paths []string
	byPath := map[string]int{}
	for n, key := range keys {
		m := inputs[key]
		row := licenseEvidence{Module: m.Path, Version: m.Version}
		selected := locations[key]
		if selected == "" {
			return fmt.Errorf("source archive unavailable for license evidence: %s", key)
		}
		entries, err := os.ReadDir(selected)
		if err != nil {
			return err
		}
		dst := filepath.Join(scanDir, fmt.Sprintf("module-%03d", n))
		if err := os.Mkdir(dst, 0700); err != nil {
			return err
		}
		for _, entry := range entries {
			if !entry.Type().IsRegular() || !legalFile(entry.Name()) {
				continue
			}
			src := filepath.Join(selected, entry.Name())
			data, err := os.ReadFile(src)
			if err != nil {
				return err
			}
			if err = os.WriteFile(filepath.Join(dst, entry.Name()), data, 0600); err != nil {
				return err
			}
			hash, err := digest(src)
			if err != nil {
				return err
			}
			row.Documents = append(row.Documents, licenseFile{entry.Name(), hash})
		}
		row.Review = true
		rows = append(rows, row)
		if len(row.Documents) != 0 {
			paths = append(paths, dst)
			byPath[dst] = n
		}
	}
	if len(paths) == 0 {
		return errors.New("no module license documents")
	}
	args := append([]string{"--format", "json"}, paths...)
	raw, err := tool(detector, []string{"GOPROXY=off", "GIT_TERMINAL_PROMPT=0"}, args...).Output()
	if err != nil {
		return err
	}
	var detected []struct {
		Project string
		Error   string
		Matches []licenseMatch
	}
	if err = json.Unmarshal(raw, &detected); err != nil {
		return err
	}
	if len(detected) != len(paths) {
		return errors.New("incomplete license inspection")
	}
	for _, d := range detected {
		i, ok := byPath[d.Project]
		if !ok {
			return errors.New("unknown license input")
		}
		best := map[string]float64{}
		for _, m := range d.Matches {
			if m.Confidence >= 0.85 && m.License != "" {
				if m.Confidence > best[m.File] {
					best[m.File] = m.Confidence
				}
				rows[i].Matches = append(rows[i].Matches, m)
			}
		}
		for _, m := range rows[i].Matches {
			if m.Confidence == best[m.File] {
				rows[i].Identified = append(rows[i].Identified, m.License)
			}
		}
		slices.Sort(rows[i].Identified)
		rows[i].Identified = slices.Compact(rows[i].Identified)
		rows[i].Review = d.Error != "" || len(rows[i].Identified) == 0
	}
	if err := writeJSON(filepath.Join(dir, "licenses.json"), rows); err != nil {
		return err
	}
	return validateLicenses(rows)
}
