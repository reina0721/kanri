package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/spi"
	"github.com/reina0721/kanri/backend/tools/extcatalog/manifestfile"
)

// SurfaceLock is the canonical, deterministic snapshot of external HTTP/OpenAPI,
// runtime configuration, storage descriptor/driver SPI slots, and persisted
// datastore record contracts across all leaves.
type SurfaceLock struct {
	Schema             int                       `json:"schema"`
	HTTPRoutes         []RouteSurface            `json:"httpRoutes"`
	OpenAPIFiles       []OpenAPIDigest           `json:"openAPIFiles"`
	ConfigUnits        []ConfigUnitSurface       `json:"configUnits"`
	StorageDescriptors []SlotSurface             `json:"storageDescriptors"`
	StorageDrivers     []SlotSurface             `json:"storageDrivers"`
	PersistenceModels  []PersistenceModelSurface `json:"persistenceModels"`
}

type RouteSurface struct {
	Route string `json:"route"`
	Leaf  string `json:"leaf"`
	Unit  string `json:"unit"`
}

type OpenAPIDigest struct {
	Leaf   string `json:"leaf"`
	SHA256 string `json:"sha256"`
}

type ConfigUnitSurface struct {
	Leaf string   `json:"leaf"`
	Unit string   `json:"unit"`
	Keys []string `json:"keys"`
}

type SlotSurface struct {
	Leaf string   `json:"leaf"`
	Unit string   `json:"unit"`
	IDs  []string `json:"ids"`
}

type PersistenceModelSurface struct {
	Leaf   string   `json:"leaf"`
	Pkg    string   `json:"pkg"`
	Struct string   `json:"struct"`
	Fields []string `json:"fields"`
}

// ScanSurface inspects manifests, OpenAPI fragments, and non-test Go ASTs under backendRoot.
func ScanSurface(backendRoot string) (SurfaceLock, error) {
	lock := SurfaceLock{Schema: 2}

	var manifestFiles []string
	for _, pattern := range []string{"extensions/*/*/extension.json", "extensions/domains/*/*/extension.json"} {
		matches, err := filepath.Glob(filepath.Join(backendRoot, filepath.FromSlash(pattern)))
		if err != nil {
			return SurfaceLock{}, err
		}
		manifestFiles = append(manifestFiles, matches...)
	}
	slices.Sort(manifestFiles)

	openAPISeen := map[string]bool{}
	for _, mf := range manifestFiles {
		var ext manifestfile.ExtensionFile
		if err := manifestfile.Read(mf, &ext); err != nil {
			return SurfaceLock{}, fmt.Errorf("read %s: %w", mf, err)
		}
		if ext.Build != "" {
			continue
		}
		leafDir, err := filepath.Rel(backendRoot, filepath.Dir(mf))
		if err != nil {
			return SurfaceLock{}, err
		}
		leafRel := filepath.ToSlash(leafDir)

		for _, u := range ext.Manifest.Units {
			if len(u.Config) > 0 {
				keys := slices.Clone(u.Config)
				slices.Sort(keys)
				lock.ConfigUnits = append(lock.ConfigUnits, ConfigUnitSurface{
					Leaf: leafRel,
					Unit: u.ID,
					Keys: slices.Compact(keys),
				})
			}
			for _, c := range u.Contributes {
				switch c.Slot {
				case "transport.http.routes":
					for _, id := range c.IDs {
						lock.HTTPRoutes = append(lock.HTTPRoutes, RouteSurface{
							Route: strings.TrimSpace(id),
							Leaf:  leafRel,
							Unit:  u.ID,
						})
					}
					openAPISeen[leafRel] = true
				case "storage.descriptors":
					ids := slices.Clone(c.IDs)
					slices.Sort(ids)
					lock.StorageDescriptors = append(lock.StorageDescriptors, SlotSurface{
						Leaf: leafRel,
						Unit: u.ID,
						IDs:  slices.Compact(ids),
					})
				case "storage.drivers":
					ids := slices.Clone(c.IDs)
					slices.Sort(ids)
					lock.StorageDrivers = append(lock.StorageDrivers, SlotSurface{
						Leaf: leafRel,
						Unit: u.ID,
						IDs:  slices.Compact(ids),
					})
				}
			}
		}

		if openAPISeen[leafRel] {
			oaPath := filepath.Join(filepath.Dir(mf), "openapi.yaml")
			if raw, readErr := os.ReadFile(oaPath); readErr == nil {
				norm := bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
				sum := sha256.Sum256(norm)
				lock.OpenAPIFiles = append(lock.OpenAPIFiles, OpenAPIDigest{
					Leaf:   leafRel,
					SHA256: hex.EncodeToString(sum[:]),
				})
			}
		}

		models, err := scanLeafPersistenceModels(backendRoot, filepath.Dir(mf), leafRel)
		if err != nil {
			return SurfaceLock{}, err
		}
		lock.PersistenceModels = append(lock.PersistenceModels, models...)
	}

	_ = spi.Manifest{}
	sortSurface(&lock)
	return lock, nil
}

// isDatastorePersistencePkg reports whether pkgSlash holds datastore-backed record structs
// that rely on datastore/codec.go's json tag fallback when explicit ds tags are omitted.
func isDatastorePersistencePkg(pkgSlash string) bool {
	if !strings.HasPrefix(pkgSlash, "extensions/domains/") &&
		!strings.HasPrefix(pkgSlash, "extensions/system/auditstore/") &&
		!strings.HasPrefix(pkgSlash, "extensions/system/jobs/") &&
		!strings.HasPrefix(pkgSlash, "extensions/system/maintenance/") {
		return false
	}
	return strings.HasSuffix(pkgSlash, "/internal/store") ||
		strings.Contains(pkgSlash, "/internal/store/") ||
		strings.HasSuffix(pkgSlash, "/internal/repairrunner")
}

func scanLeafPersistenceModels(backendRoot, absLeafDir, leafRel string) ([]PersistenceModelSurface, error) {
	type modelKey struct{ pkg, name string }
	byModel := map[modelKey]map[string]bool{}

	err := filepath.WalkDir(absLeafDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return fmt.Errorf("parse %s: %w", p, err)
		}
		relPkg, err := filepath.Rel(backendRoot, filepath.Dir(p))
		if err != nil {
			return err
		}
		pkgSlash := filepath.ToSlash(relPkg)
		allowJSONFallback := isDatastorePersistencePkg(pkgSlash)

		for _, decl := range file.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, spec := range gd.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				st, ok := ts.Type.(*ast.StructType)
				if !ok || st.Fields == nil {
					continue
				}
				hasExplicitDS := false
				for _, field := range st.Fields.List {
					if field.Tag == nil {
						continue
					}
					rawTag, unqErr := strconv.Unquote(field.Tag.Value)
					if unqErr != nil {
						continue
					}
					if _, ok := reflect.StructTag(rawTag).Lookup("ds"); ok {
						hasExplicitDS = true
						break
					}
				}
				if !hasExplicitDS && !allowJSONFallback {
					continue
				}

				var fields []string
				for _, field := range st.Fields.List {
					if field.Tag == nil {
						continue
					}
					rawTag, unqErr := strconv.Unquote(field.Tag.Value)
					if unqErr != nil {
						continue
					}
					stTag := reflect.StructTag(rawTag)
					tagVal, ok := stTag.Lookup("ds")
					if !ok && (hasExplicitDS || allowJSONFallback) {
						tagVal, ok = stTag.Lookup("json")
					}
					if !ok {
						continue
					}
					name, opts, _ := strings.Cut(tagVal, ",")
					name = strings.TrimSpace(name)
					if name == "-" {
						continue
					}
					if name == "" {
						if strings.Contains(opts, "inline") {
							name = "<inline>"
						} else if len(field.Names) > 0 {
							name = field.Names[0].Name
						}
					}
					if name != "" {
						fields = append(fields, name)
					}
				}
				if len(fields) > 0 {
					mk := modelKey{pkg: pkgSlash, name: ts.Name.Name}
					if byModel[mk] == nil {
						byModel[mk] = map[string]bool{}
					}
					for _, f := range fields {
						byModel[mk][f] = true
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	var out []PersistenceModelSurface
	for mk, fset := range byModel {
		out = append(out, PersistenceModelSurface{
			Leaf:   leafRel,
			Pkg:    mk.pkg,
			Struct: mk.name,
			Fields: slices.Sorted(maps.Keys(fset)),
		})
	}
	return out, nil
}

func sortSurface(lock *SurfaceLock) {
	slices.SortFunc(lock.HTTPRoutes, func(a, b RouteSurface) int {
		if c := strings.Compare(a.Route, b.Route); c != 0 {
			return c
		}
		if c := strings.Compare(a.Leaf, b.Leaf); c != 0 {
			return c
		}
		return strings.Compare(a.Unit, b.Unit)
	})
	slices.SortFunc(lock.OpenAPIFiles, func(a, b OpenAPIDigest) int {
		return strings.Compare(a.Leaf, b.Leaf)
	})
	slices.SortFunc(lock.ConfigUnits, func(a, b ConfigUnitSurface) int {
		if c := strings.Compare(a.Leaf, b.Leaf); c != 0 {
			return c
		}
		return strings.Compare(a.Unit, b.Unit)
	})
	sortSlots := func(s []SlotSurface) {
		slices.SortFunc(s, func(a, b SlotSurface) int {
			if c := strings.Compare(a.Leaf, b.Leaf); c != 0 {
				return c
			}
			return strings.Compare(a.Unit, b.Unit)
		})
	}
	sortSlots(lock.StorageDescriptors)
	sortSlots(lock.StorageDrivers)
	slices.SortFunc(lock.PersistenceModels, func(a, b PersistenceModelSurface) int {
		if c := strings.Compare(a.Leaf, b.Leaf); c != 0 {
			return c
		}
		if c := strings.Compare(a.Pkg, b.Pkg); c != 0 {
			return c
		}
		return strings.Compare(a.Struct, b.Struct)
	})
}
