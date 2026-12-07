package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type input struct{ Command, Profile, SourceSHA256, ProfileSHA256, BindingSHA256 string }
type pkg struct {
	Dir, ImportPath, Name                                                                               string
	Imports, GoFiles, CgoFiles, CFiles, CXXFiles, MFiles, HFiles, FFiles, SFiles, SysoFiles, EmbedFiles []string
}

func inventory(env []string) ([]input, error) {
	cmd := goTool(env, "list", "-mod=readonly", "-deps", "-json=Dir,ImportPath,Name,Imports,GoFiles,CgoFiles,CFiles,CXXFiles,MFiles,HFiles,FFiles,SFiles,SysoFiles,EmbedFiles", "./cmd/...")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(strings.NewReader(string(out)))
	packages := map[string]pkg{}
	var commands []string
	for {
		var p pkg
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			return nil, err
		}
		if !strings.HasPrefix(p.ImportPath, modulePath+"/") {
			continue
		}
		packages[p.ImportPath] = p
		if p.Name == "main" && strings.HasPrefix(p.ImportPath, modulePath+"/cmd/") {
			commands = append(commands, p.ImportPath)
		}
	}
	if len(commands) == 0 {
		return nil, errors.New("no product commands")
	}
	slices.Sort(commands)
	root, err := filepath.Abs(".")
	if err != nil {
		return nil, err
	}
	hashes := map[string]string{}
	var result []input
	for _, command := range commands {
		var in input
		in.Command = strings.TrimPrefix(command, modulePath+"/cmd/")
		if strings.Contains(in.Command, "/") {
			return nil, errors.New("nested command requires a unique release filename")
		}
		for _, dep := range packages[command].Imports {
			if profile, ok := strings.CutPrefix(dep, modulePath+"/extensions/catalog/"); ok {
				if in.Profile != "" || strings.Contains(profile, "/") {
					return nil, fmt.Errorf("ambiguous profile for %s", command)
				}
				in.Profile = profile
			}
		}
		if in.Profile == "" {
			return nil, fmt.Errorf("no catalog import for %s", command)
		}
		selected := []string{"go.mod", "go.sum", "kernel/go.mod", "contracts/go.mod"}
		profilePath := filepath.Join("extensions", "catalog", in.Profile, "profile.json")
		selected = append(selected, filepath.ToSlash(profilePath))
		seen := map[string]bool{}
		var visit func(string) error
		visit = func(name string) error {
			p, ok := packages[name]
			if !ok || seen[name] {
				return nil
			}
			seen[name] = true
			for _, group := range [][]string{p.GoFiles, p.CgoFiles, p.CFiles, p.CXXFiles, p.MFiles, p.HFiles, p.FFiles, p.SFiles, p.SysoFiles, p.EmbedFiles} {
				for _, file := range group {
					path, err := filepath.Rel(root, filepath.Join(p.Dir, file))
					if err != nil || !filepath.IsLocal(path) {
						return errors.New("product source outside checkout")
					}
					selected = append(selected, filepath.ToSlash(path))
				}
			}
			for _, dep := range p.Imports {
				if err := visit(dep); err != nil {
					return err
				}
			}
			return nil
		}
		if err := visit(command); err != nil {
			return nil, err
		}
		slices.Sort(selected)
		h := sha256.New()
		for _, path := range slices.Compact(selected) {
			hash, ok := hashes[path]
			if !ok {
				hash, err = digest(path)
				if err != nil {
					return nil, err
				}
				hashes[path] = hash
			}
			fmt.Fprintf(h, "%s%c%s\n", path, 0, hash)
		}
		in.SourceSHA256 = hex.EncodeToString(h.Sum(nil))
		in.ProfileSHA256 = hashes[filepath.ToSlash(profilePath)]
		bindingFile, err := selectedBinding(packages[modulePath+"/extensions/catalog/"+in.Profile].GoFiles)
		if err != nil {
			return nil, fmt.Errorf("profile %s: %w", in.Profile, err)
		}
		binding := filepath.Join(filepath.Dir(profilePath), bindingFile)
		in.BindingSHA256 = hashes[filepath.ToSlash(binding)]
		if in.BindingSHA256 == "" {
			return nil, fmt.Errorf("missing compiled binding for %s", in.Profile)
		}
		result = append(result, in)
	}
	return result, nil
}

// GoFiles already reflects this artifact's build target and constraints.
func selectedBinding(files []string) (string, error) {
	var selected string
	for _, file := range files {
		if file != "catalog_gen.go" && !(strings.HasPrefix(file, "catalog_") && strings.HasSuffix(file, "_gen.go")) {
			continue
		}
		if selected != "" {
			return "", fmt.Errorf("ambiguous compiled bindings %s and %s", selected, file)
		}
		selected = file
	}
	if selected == "" {
		return "", errors.New("no compiled catalog binding")
	}
	return selected, nil
}

func readManifest(t target) (manifest, error) {
	return readManifestFrom("dist", t)
}

func readManifestFrom(dir string, t target) (manifest, error) {
	var m manifest
	data, err := os.ReadFile(filepath.Join(dir, "release-"+t.name()+".json"))
	if err != nil {
		return m, err
	}
	if err = json.Unmarshal(data, &m); err != nil {
		return m, err
	}
	if m.Format != 1 || m.Target != t || len(m.Binaries) == 0 {
		return m, errors.New("invalid release manifest")
	}
	return m, nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
