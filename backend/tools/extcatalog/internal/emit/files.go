package emit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

func Lock(ctx context.Context, cache string) (func(), error) {
	if err := os.MkdirAll(cache, 0700); err != nil {
		return nil, err
	}
	for {
		f, busy, err := tryLock(filepath.Join(cache, "write.lock"))
		if err != nil {
			return nil, err
		}
		if !busy {
			return func() { _ = f.Close() }, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func managed(data []byte, profile string) bool {
	pattern := "(?m)^(?:" + regexp.QuoteMeta(Marker) + "|" + regexp.QuoteMeta(namedMarker) + ")\n// extcatalog profile " + regexp.QuoteMeta(profile) + "; input sha256:[a-f0-9]{64}\n\npackage " + regexp.QuoteMeta(profile) + "\n"
	return regexp.MustCompile(pattern).Match(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")))
}

const checksumPrefix = "// extcatalog source sha256:"

func seal(data []byte) []byte {
	data = append(data, '\n')
	return append(data, fmt.Sprintf("%s%x\n", checksumPrefix, sha256.Sum256(data))...)
}

func sealed(data []byte) bool {
	body, checksum, ok := bytes.Cut(data, []byte("\n"+checksumPrefix))
	return ok && string(checksum) == fmt.Sprintf("%x\n", sha256.Sum256(append(bytes.Clone(body), '\n')))
}

var managedFilename = regexp.MustCompile(`^catalog(_[0-9a-f]{16})?_gen\.go$`)

func publish(cache, dest string, data []byte) error {
	f, err := os.CreateTemp(cache, "publish-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(0644)
	}
	if err == nil {
		err = f.Sync()
	}
	closed := f.Close()
	if err != nil {
		return err
	}
	if closed != nil {
		return closed
	}
	return os.Rename(f.Name(), dest)
}

// Reconcile compares every expected byte and every extra managed source. A
// non-owned file in a reserved location is reported before changing anything.
func Reconcile(dir, cache, profile string, want map[string][]byte, check bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	old := map[string][]byte{}
	var stale []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") {
			continue
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("catalog %s: unexpected symlink %s", profile, name)
		}
		data, e := os.ReadFile(filepath.Join(dir, name))
		if e != nil {
			return e
		}
		reserved := name == "catalog_gen.go" || strings.HasPrefix(name, "catalog_") && strings.HasSuffix(name, "_gen.go")
		if !managed(data, profile) {
			if reserved || bytes.Contains(data, []byte(Marker)) || bytes.Contains(data, []byte(namedMarker)) {
				return fmt.Errorf("catalog %s: refusing unverified generated file %s", profile, name)
			}
			continue
		}
		if !managedFilename.MatchString(name) || (want[name] == nil && !sealed(data)) {
			return fmt.Errorf("catalog %s: extra file %s has no verifiable generated origin", profile, name)
		}
		old[name] = data
		if !bytes.Equal(data, want[name]) {
			stale = append(stale, name)
		}
	}
	for name := range want {
		if _, exists := old[name]; !exists {
			stale = append(stale, name)
		}
	}
	if len(stale) == 0 {
		return nil
	}
	slices.Sort(stale)
	if check {
		return fmt.Errorf("catalog %s: stale, missing or extra generated files: %s", profile, strings.Join(stale, ", "))
	}
	// All targets have been checked. Each replacement is a complete file.
	// Restore prior source bytes if publication of another variant fails.
	var done []string
	for _, name := range stale {
		dest := filepath.Join(dir, name)
		if data, ok := want[name]; ok {
			err = publish(cache, dest, data)
		} else {
			err = os.Remove(dest)
		}
		if err != nil {
			for _, prev := range slices.Backward(done) {
				target := filepath.Join(dir, prev)
				if original, exists := old[prev]; exists {
					err = errors.Join(err, publish(cache, target, original))
				} else {
					err = errors.Join(err, os.Remove(target))
				}
			}
			return err
		}
		done = append(done, name)
	}
	return nil
}

// Template installs only supplied source files. A partially installed template
// can be retried; existing user-owned adapter changes must be merged explicitly.
func Template(dir, cache string, files map[string][]byte) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	var pending []string
	for _, name := range slices.Sorted(maps.Keys(files)) {
		dest := filepath.Join(dir, name)
		info, err := os.Lstat(dest)
		if errors.Is(err, os.ErrNotExist) {
			pending = append(pending, name)
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("template: destination %s is not a regular file", name)
		}
		old, err := os.ReadFile(dest)
		if err != nil {
			return err
		}
		if !bytes.Equal(old, files[name]) {
			return fmt.Errorf("template: existing %s differs", name)
		}
	}
	for _, name := range pending {
		if err := publish(cache, filepath.Join(dir, name), files[name]); err != nil {
			return err
		}
	}
	return nil
}
