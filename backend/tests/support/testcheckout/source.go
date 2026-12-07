package testcheckout

import (
	"go/build"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Walk visits regular Go sources, module and SPI declarations, and the actual
// assets named by Go embed directives. Dotfiles and links are never inputs.
// Names passed to visit are slash-separated paths relative to root.
func Walk(root string, visit func(string, fs.DirEntry) error) error {
	info, err := os.Lstat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return &os.PathError{Op: "stage source directory", Path: root, Err: fs.ErrInvalid}
	}
	embeds := map[string][]string{}
	context := build.Default
	// A native generator can prepare Linux targets on Windows and vice versa.
	// Collect assets selected by any build tag, OS, architecture or cgo mode.
	context.UseAllFiles = true
	context.CgoEnabled = true
	context.OpenFile = func(name string) (io.ReadCloser, error) { return openSource(name) }
	embedded := func(name string) bool {
		for dir := path.Dir(name); ; dir = path.Dir(dir) {
			patterns, known := embeds[dir]
			if !known {
				// Directories without Go files have no embed directives.
				pkg, _ := context.ImportDir(filepath.Join(root, filepath.FromSlash(dir)), 0)
				if pkg != nil {
					patterns = append(patterns, pkg.EmbedPatterns...)
					patterns = append(patterns, pkg.TestEmbedPatterns...)
					patterns = append(patterns, pkg.XTestEmbedPatterns...)
				}
				embeds[dir] = patterns
			}
			for _, pattern := range patterns {
				// A matched directory includes its descendants under go:embed.
				pattern = path.Join(dir, strings.TrimPrefix(pattern, "all:"))
				for item := name; item != dir; item = path.Dir(item) {
					if ok, _ := path.Match(pattern, item); ok {
						return true
					}
				}
			}
			if dir == "." {
				return false
			}
		}
	}
	return fs.WalkDir(os.DirFS(root), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name != "." && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return visit(name, d)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		switch d.Name() {
		case "go.mod", "go.sum", "extension.json", "profile.json":
		default:
			if !strings.HasSuffix(name, ".go") && !embedded(name) {
				return nil
			}
		}
		return visit(name, d)
	})
}

// ReadFile checks explicitly named inputs under the same no-link policy.
func ReadFile(name string) ([]byte, error) {
	f, err := openSource(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

func openSource(name string) (*os.File, error) {
	info, err := os.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, &os.PathError{Op: "stage regular source", Path: name, Err: fs.ErrInvalid}
	}
	return os.Open(name)
}

// Copy stages the selected source inputs without replacing existing files.
func Copy(dst, src string) error {
	return Walk(src, func(name string, d fs.DirEntry) error {
		if d.IsDir() {
			return nil
		}
		name = filepath.FromSlash(name)
		data, err := ReadFile(filepath.Join(src, name))
		if err != nil {
			return err
		}
		target := filepath.Join(dst, name)
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}
		file, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		if _, err := file.Write(data); err != nil {
			file.Close()
			return err
		}
		return file.Close()
	})
}
