package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

type symbolData struct {
	Path, GoVersion, Goos, Goarch string
	PkgSymbols                    []struct{ Pkg, Name string }
}

// This is the extract format of the pinned govulncheck, checked separately
// from the scan exit code: stripped binaries degrade to module-only reports.
func inspectSymbols(data []byte, t target, a artifact) (int, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	var header struct{ Name, Version string }
	var bin symbolData
	if d.Decode(&header) != nil || header.Name != "govulncheck-extract" || header.Version != "0.1.0" || d.Decode(&bin) != nil {
		return 0, errors.New("unsupported govulncheck extraction")
	}
	if d.Decode(&struct{}{}) != io.EOF || bin.Path != modulePath+"/cmd/"+a.Command || bin.GoVersion != a.GoVersion || bin.Goos != t.OS || bin.Goarch != t.Arch {
		return 0, errors.New("vulnerability scan target does not match release")
	}
	for _, s := range bin.PkgSymbols {
		if s.Pkg == "main" && s.Name == "main" {
			return len(bin.PkgSymbols), nil
		}
	}
	return 0, errors.New("vulnerability scanner could not extract command symbols")
}
