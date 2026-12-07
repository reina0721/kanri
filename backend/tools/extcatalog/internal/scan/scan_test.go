package scan

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/spi"
)

func TestSignatureNamesAndRecordIssuesHaveStableSourceLocations(t *testing.T) {
	root := t.TempDir()
	const rel = "extensions/system/example/extension.go"
	const leaf = "example.org/site/extensions/system/example"
	file := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	const source = "package example\ntype Input struct { First, Second string }\ntype Alias = Input\ntype Hidden struct { private int }\ntype Embedded struct { Input }\nfunc Bind(in *Alias) (out Input, err error) { return }\nfunc (*Hidden) Add(s string) error {return nil}\ntype Receiver interface { Id(s string) string }\n"
	if err := os.WriteFile(file, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	s := Symbols{"example.org/site", root, map[string]string{}}
	got, err := s.source(file, rel, leaf, map[string]bool{"Bind": true}, Platforms{}, true)
	if err != nil {
		t.Fatal(err)
	}
	fn := got.Functions["Bind"]
	if fn.Location != rel+":6" || !slices.Equal(fn.ParamNames, []string{"in"}) || !slices.Equal(fn.ResultNames, []string{"out", "err"}) {
		t.Fatalf("binding function metadata: %+v", fn)
	}
	prefix := Alias(leaf) + "."
	if got.Aliases[prefix+"Alias"].Code != prefix+"Input" || !strings.Contains(got.RecordIssues[prefix+"Hidden"], rel+":4: unexported field private") || !strings.Contains(got.RecordIssues[prefix+"Embedded"], rel+":5: embedded field Input") {
		t.Fatalf("aliases %v, record diagnostics %v", got.Aliases, got.RecordIssues)
	}
	add, id := got.Methods[prefix+"Hidden.Add"], got.Methods[prefix+"Receiver.Id"]
	if !add.Pointer || add.Location != rel+":7" || id.Pointer || id.Location != rel+":8" || len(id.Results) != 1 || id.Results[0].Code != "string" || !got.CompleteMethods[prefix+"Hidden"] || got.CompleteMethods[prefix+"Embedded"] {
		t.Fatalf("receiver metadata: methods %+v, complete %v", got.Methods, got.CompleteMethods)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, extra := range []string{"ParamNames", "ResultNames", "RecordIssues", "Aliases", "Location", "Methods", "CompleteMethods"} {
		if strings.Contains(string(encoded), `"`+extra+`":`) {
			t.Errorf("v1 fingerprint contains generated metadata %s", extra)
		}
	}
}

func TestStrictProfileJSON(t *testing.T) {
	file := filepath.Join(t.TempDir(), "profile.json")
	for _, tc := range []struct{ json, want string }{
		{`{"format":1,"id":"x","selected":[]}`, ""},
		{`{"format":2,"id":"x","selected":[]}`, "unsupported profile format"},
		{`{"format":1,"id":"x","id":"y","selected":[]}`, "duplicate field"},
		{`{"format":1,"id":"x","Selected":[]}`, "unknown field"},
		{`{"format":1,"id":"x","selected":null}`, "null"},
		{`{"format":1,"id":"x"}`, "missing field"},
		{`{"format":1,"id":"x","selected":[]} {}`, "trailing"},
		{`{"format":1,"id":"x","selected":[],"providers":{"x":"a","x":"b"}}`, "duplicate field"},
	} {
		if err := os.WriteFile(file, []byte(tc.json), 0600); err != nil {
			t.Fatal(err)
		}
		var p spi.Profile
		err := ReadJSON(file, &p)
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: got %v, want %s", tc.json, err, tc.want)
		}
	}
}

func TestManifestVersionsKeepIndependentWireSchemas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "extension.json")
	const original = `{"format":2,"id":"domains.member","version":"1.0.0","spi":{"major":1,"minMinor":0,"maxMinor":0},"units":[{"id":"domains.member","register":"Register","requires":[{"name":"read.first","range":"1.3","to":"in.First"},{"name":"read.second","range":"2.4","to":"in.Second"}]}]}`
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(original)
	var spec ExtensionFile
	if err := ReadJSON(path, &spec); err != nil {
		t.Fatal(err)
	}
	if needs := spec.Units[0].Requires; needs[0].Range != (spi.Span{Major: 1, MinMinor: 3, MaxMinor: 3}) || needs[1].Range != (spi.Span{Major: 2, MinMinor: 4, MaxMinor: 4}) || needs[1].To != "in.Second" {
		t.Fatal("compact v2 ranges or endpoints changed", needs)
	}
	const bounded = `{"major":1,"minMinor":0,"maxMinor":2}`
	for _, tc := range []struct{ name, input, diagnostic string }{
		{"v1 rejects new empty field", strings.NewReplacer(`"format":2`, `"format":1`, `"1.3"`, bounded, `"in.First"`, `""`).Replace(original), "unknown field"},
		{"v1 rejects compact range", strings.Replace(original, `"format":2`, `"format":1`, 1), "expected object"},
		{"v2 rejects unknown field", strings.Replace(original, `"to":`, `"To":`, 1), "unknown field"},
		{"v2 rejects duplicate field", strings.Replace(original, `"to":"in.First"`, `"to":"in.First","to":"in.Other"`, 1), "duplicate field"},
		{"v2 rejects compact SPI", strings.Replace(original, `{"major":1,"minMinor":0,"maxMinor":0}`, `"1.0"`, 1), "expected object"},
		{"v2 rejects future format", strings.Replace(original, `"format":2`, `"format":3`, 1), "unsupported manifest format"},
		{"v2 rejects leading zero", strings.Replace(original, `"1.3"`, `"1.03"`, 1), "invalid compact capability range"},
		{"v2 rejects patch in range", strings.Replace(original, `"2.4"`, `"2.4.0"`, 1), "invalid compact capability range"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			write(tc.input)
			before := ExtensionFile{Manifest: spi.Manifest{ID: "preserved"}}
			if err := ReadJSON(path, &before); err == nil || !strings.Contains(err.Error(), tc.diagnostic) || before.ID != "preserved" {
				t.Fatalf("got %v and manifest %q, want %q and preserved input", err, before.ID, tc.diagnostic)
			}
		})
	}
}

func TestBuildRegionsAreDisjoint(t *testing.T) {
	platforms, err := ToolPlatforms()
	if err != nil {
		t.Fatal(err)
	}
	pred, err := platforms.SourceCondition("x_linux_arm64.go", "//go:build feature\n\npackage x")
	if err != nil {
		t.Fatal(err)
	}
	regions, err := platforms.Regions([]string{pred, "windows || feature"})
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []Target{{OS: "linux", Arch: "arm64", Tags: []string{"feature"}}, {OS: "windows", Arch: "amd64"}, {OS: "android", Arch: "arm64"}, {OS: "linux", Arch: "amd64", Tags: []string{"feature"}}} {
		matches := 0
		for _, r := range regions {
			if target.Allows(r.Expr) {
				matches++
				if r.Active[pred] != target.Allows(pred) {
					t.Fatalf("wrong active signature on %+v", target)
				}
			}
		}
		if matches != 1 {
			t.Fatalf("%+v matched %d variants", target, matches)
		}
	}
}

func TestDirectPathRejectsEscape(t *testing.T) {
	root := t.TempDir()
	for _, relative := range []string{"../outside", filepath.Join(root, "absolute")} {
		if _, err := DirectPath(root, relative); err == nil {
			t.Fatalf("accepted %q", relative)
		}
	}
}
