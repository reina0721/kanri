package scan

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/spi"
)

type Leaf struct {
	Path, Import, Build string
	Manifest            spi.Manifest
	Sources             []Source
}
type Inputs struct {
	Module, Extensions string
	Profile            spi.Profile
	Leaves             []Leaf
	Conditions         []string
}

func Module(root string) (string, error) {
	cmd := exec.Command("go", "mod", "edit", "-json", filepath.Join(root, "go.mod"))
	cmd.Dir = root
	data, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("read go.mod: %w", err)
	}
	var m struct{ Module struct{ Path string } }
	if err = json.Unmarshal(data, &m); err != nil {
		return "", err
	}
	if m.Module.Path == "" {
		return "", errors.New("go.mod has no module path")
	}
	return m.Module.Path, nil
}

func DirectPath(root, rel string) (string, error) {
	if !filepath.IsLocal(rel) {
		return "", fmt.Errorf("path escapes module: %s", rel)
	}
	root = filepath.Clean(root)
	target := filepath.Join(root, rel)
	for p := target; p != root; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("path uses symlink: %s", rel)
		}
	}
	return target, nil
}

var stableID = regexp.MustCompile(`^[a-z][a-z0-9]*(?:[.-][a-z][a-z0-9-]*)+$`)

func Discover(root, extensions, profile string, platforms Platforms, reverse bool) (Inputs, error) {
	var result Inputs
	if !token.IsIdentifier(profile) || strings.HasPrefix(profile, "_") {
		return result, fmt.Errorf("invalid profile name %q", profile)
	}
	if extensions == "." || !filepath.IsLocal(extensions) {
		return result, fmt.Errorf("invalid extensions root %q", extensions)
	}
	module, err := Module(root)
	if err != nil {
		return result, err
	}
	result.Module = module
	result.Extensions = filepath.ToSlash(filepath.Clean(extensions))
	profilePath, err := DirectPath(root, filepath.Join(extensions, "catalog", profile, "profile.json"))
	if err != nil {
		return result, err
	}
	if err = ReadJSON(profilePath, &result.Profile); err != nil {
		return result, err
	}
	if result.Profile.ID != profile || result.Profile.Format != spi.Format {
		return result, fmt.Errorf("profile %s: invalid format or mismatched owner %q", profile, result.Profile.ID)
	}
	symbols := Symbols{module, root, map[string]string{}}
	unique := map[string]string{}
	directory := func(rel string) ([]fs.DirEntry, error) {
		p, err := DirectPath(root, rel)
		if err != nil {
			return nil, err
		}
		entries, e := os.ReadDir(p)
		if errors.Is(e, os.ErrNotExist) {
			return nil, nil
		}
		if e != nil {
			return nil, e
		}
		if reverse {
			for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
				entries[i], entries[j] = entries[j], entries[i]
			}
		}
		return entries, nil
	}
	add := func(rel, category string) error {
		p, e := DirectPath(root, filepath.Join(rel, "extension.json"))
		if e != nil {
			return e
		}
		var spec ExtensionFile
		if e = ReadJSON(p, &spec); e != nil {
			return e
		}
		if !spi.SupportedManifestFormat(spec.Format) || !stableID.MatchString(spec.ID) || !strings.HasPrefix(spec.ID, category+".") {
			return fmt.Errorf("%s: invalid manifest format or owner %q", rel, spec.ID)
		}
		if old, ok := unique[spec.ID]; ok {
			return fmt.Errorf("duplicate extension %s in %s and %s", spec.ID, old, rel)
		}
		if old, ok := unique["unit:"+spec.ID]; ok {
			return fmt.Errorf("owner %s collides with unit in %s and %s", spec.ID, old, rel)
		}
		unique[spec.ID] = rel
		if len(spec.Units) == 0 {
			return fmt.Errorf("%s: no declared units", rel)
		}
		if spec.Build != "" {
			expr, e := parseConstraint(spec.Build)
			if e != nil {
				return fmt.Errorf("%s: invalid build condition: %w", rel, e)
			}
			spec.Build = constraintText(expr)
		}
		// Named bindings are joined by protocol key. The author's array order
		// has no role in emitted assignments or receiver creation.
		if spec.Format == spi.NamedFormat {
			for i := range spec.Units {
				sortNamedRoles(&spec.Units[i])
			}
		}
		wanted := map[string]bool{}
		for _, u := range spec.Units {
			if err := u.ValidateBindings(spec.Format); err != nil {
				return fmt.Errorf("%s: unit %s: %w", p, u.ID, err)
			}
			if !stableID.MatchString(u.ID) || u.ID != spec.ID && !strings.HasPrefix(u.ID, spec.ID+".") {
				return fmt.Errorf("%s: unit %q outside declared owner %s", rel, u.ID, spec.ID)
			}
			if old, ok := unique["unit:"+u.ID]; ok {
				return fmt.Errorf("duplicate unit %s in %s and %s", u.ID, old, rel)
			}
			if old, ok := unique[u.ID]; ok && old != rel {
				return fmt.Errorf("unit %s collides with owner in %s and %s", u.ID, old, rel)
			}
			unique["unit:"+u.ID] = rel
			for _, slot := range u.Accepts {
				if slot.Factory != "" {
					wanted[slot.Factory] = true
				}
			}
			for _, name := range []string{u.Register, u.Load, u.ConfigSource} {
				if name != "" {
					if !token.IsIdentifier(name) || !token.IsExported(name) {
						return fmt.Errorf("%s: invalid exported symbol %q", u.ID, name)
					}
					wanted[name] = true
				}
			}
			if u.Register == "" {
				return fmt.Errorf("%s: missing register symbol", u.ID)
			}
		}
		leaf := Leaf{Path: filepath.ToSlash(rel), Import: module + "/" + filepath.ToSlash(rel), Build: spec.Build, Manifest: spec.Manifest}
		entries, e := directory(rel)
		if e != nil {
			return e
		}
		foundEntry := false
		for _, f := range entries {
			if f.Name() == "extension.go" {
				foundEntry = true
			}
			if f.IsDir() || !goSource(f.Name()) {
				continue
			}
			file, e := DirectPath(root, filepath.Join(rel, f.Name()))
			if e != nil {
				return e
			}
			source, e := symbols.source(file, leaf.Path+"/"+f.Name(), leaf.Import, wanted, platforms, spec.Format == spi.NamedFormat)
			if e != nil {
				return e
			}
			leaf.Sources = append(leaf.Sources, source)
		}
		if !foundEntry {
			return fmt.Errorf("%s: missing extension.go", rel)
		}
		apiRoot, e := DirectPath(root, filepath.Join(rel, "api"))
		if e != nil {
			return e
		}
		if _, e = os.Stat(apiRoot); e == nil {
			e = filepath.WalkDir(apiRoot, func(file string, f fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if f.Type()&os.ModeSymlink != 0 {
					return fmt.Errorf("%s: symlink in public API", leaf.Path)
				}
				if f.IsDir() {
					if f.Name() == "internal" || f.Name() == "testdata" {
						return filepath.SkipDir
					}
					return nil
				}
				if !goSource(f.Name()) {
					return nil
				}
				relative, _ := filepath.Rel(root, file)
				relative = filepath.ToSlash(relative)
				source, e := symbols.source(file, relative, module+"/"+filepath.ToSlash(filepath.Dir(relative)), nil, platforms, spec.Format == spi.NamedFormat)
				if e != nil {
					return e
				}
				leaf.Sources = append(leaf.Sources, source)
				return nil
			})
			if e != nil {
				return e
			}
		} else if !errors.Is(e, os.ErrNotExist) {
			return e
		}
		sort.Slice(leaf.Sources, func(i, j int) bool { return leaf.Sources[i].File < leaf.Sources[j].File })
		result.Leaves = append(result.Leaves, leaf)
		return nil
	}
	for _, category := range []string{"system", "platform", "domains", "integrations"} {
		base := filepath.Join(extensions, category)
		top, e := directory(base)
		if e != nil {
			return result, e
		}
		for _, f := range top {
			if strings.HasPrefix(f.Name(), ".") {
				continue
			}
			if f.Type()&os.ModeSymlink != 0 {
				return result, fmt.Errorf("%s: symlink in discovery root", filepath.Join(base, f.Name()))
			}
			if !f.IsDir() {
				if f.Name() == "extension.json" || goSource(f.Name()) {
					return result, fmt.Errorf("misplaced extension source: %s", filepath.Join(base, f.Name()))
				}
				continue
			}
			rel := filepath.Join(base, f.Name())
			if category != "domains" {
				if e = add(rel, category); e != nil {
					return result, e
				}
				continue
			}
			group, e := directory(rel)
			if e != nil {
				return result, e
			}
			for _, leaf := range group {
				if strings.HasPrefix(leaf.Name(), ".") {
					continue
				}
				if leaf.Type()&os.ModeSymlink != 0 {
					return result, fmt.Errorf("%s/%s: symlink in domain group", rel, leaf.Name())
				}
				if !leaf.IsDir() {
					if leaf.Name() == "extension.json" || goSource(leaf.Name()) {
						return result, fmt.Errorf("%s: domain group must contain extension leaves", rel)
					}
					continue
				}
				if e = add(filepath.Join(rel, leaf.Name()), category); e != nil {
					return result, e
				}
			}
		}
	}
	sort.Slice(result.Leaves, func(i, j int) bool { return result.Leaves[i].Manifest.ID < result.Leaves[j].Manifest.ID })
	cond := map[string]bool{}
	for _, leaf := range result.Leaves {
		if leaf.Build != "" {
			cond[leaf.Build] = true
		}
		for _, s := range leaf.Sources {
			if s.When != "" && (len(s.Signatures) > 0 || len(s.Names) > 0) {
				cond[s.When] = true
			}
		}
	}
	for c := range cond {
		result.Conditions = append(result.Conditions, c)
	}
	sort.Strings(result.Conditions)
	return result, nil
}

func sortNamedRoles(d *spi.Declaration) {
	slices.SortFunc(d.Provides, func(a, b spi.Capability) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), cmp.Compare(a.Version.Major, b.Version.Major))
	})
	slices.SortFunc(d.Requires, func(a, b spi.Need) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), cmp.Compare(a.Range.Major, b.Range.Major))
	})
	slotOrder := func(a, b spi.Contribution) int {
		return cmp.Or(strings.Compare(a.Slot, b.Slot), cmp.Compare(a.Major, b.Major))
	}
	slices.SortFunc(d.Contributes, slotOrder)
	slices.SortFunc(d.Accepts, slotOrder)
}

func goSource(name string) bool {
	return strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") && !strings.HasPrefix(name, ".") && !strings.HasPrefix(name, "_")
}
