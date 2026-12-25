package ignore

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	gitignore "github.com/sabhiram/go-gitignore"
)

// BuiltinPatterns are always excluded locally to prevent staging corruption and OS noise.
var BuiltinPatterns = []string{
	".kanri-tmp-*",
	".kanri-state*",
	"*.kanri.url",
	"~$*",
	"*.tmp",
	"Thumbs.db",
	"desktop.ini",
	".DS_Store",
	"._*",
}

// Matcher evaluates whether a relative path (slash-separated) should be excluded from sync
// based on built-in safety rules, dynamic server policy patterns, and a workspace .kanriignore file.
type Matcher struct {
	serverPatterns []string
	builtinSet     []string
	kanriIgnore    *gitignore.GitIgnore
}

// NewMatcher builds a Matcher combining built-in safety patterns, server-pushed ignoredFilenamePatterns,
// and optional .kanriignore lines.
func NewMatcher(serverPatterns []string, kanriIgnoreLines []string) *Matcher {
	cleanedServer := make([]string, 0, len(serverPatterns))
	for _, p := range serverPatterns {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			cleanedServer = append(cleanedServer, trimmed)
		}
	}
	var gi *gitignore.GitIgnore
	if len(kanriIgnoreLines) > 0 {
		gi = gitignore.CompileIgnoreLines(kanriIgnoreLines...)
	}
	return &Matcher{
		serverPatterns: cleanedServer,
		builtinSet:     BuiltinPatterns,
		kanriIgnore:    gi,
	}
}

// LoadForRoot reads <rootDir>/.kanriignore (if present) and combines it with serverPatterns.
func LoadForRoot(rootDir string, serverPatterns []string) *Matcher {
	var lines []string
	f, err := os.Open(filepath.Join(rootDir, ".kanriignore"))
	if err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			lines = append(lines, sc.Text())
		}
	}
	return NewMatcher(serverPatterns, lines)
}

// Match returns true if relPath (slash-separated, relative to mounted space root) should be ignored.
func (m *Matcher) Match(relPath string, isDir bool) bool {
	if m == nil {
		return false
	}
	norm := strings.Trim(strings.ReplaceAll(relPath, "\\", "/"), "/")
	if norm == "" {
		return false
	}
	// Never ignore .kanriignore itself unless explicitly matched by server policy?
	// Keep .kanriignore local-only so users can define per-machine ignores without polluting cloud spaces.
	if strings.EqualFold(norm, ".kanriignore") {
		return true
	}

	segments := strings.Split(norm, "/")
	for _, seg := range segments {
		if seg == "" {
			continue
		}
		if matchesAnyGlob(seg, m.builtinSet) || matchesAnyGlob(seg, m.serverPatterns) {
			return true
		}
	}
	if matchesAnyPathGlob(norm, m.serverPatterns) {
		return true
	}
	if m.kanriIgnore != nil {
		if m.kanriIgnore.MatchesPath(norm) {
			return true
		}
		if isDir && m.kanriIgnore.MatchesPath(norm+"/") {
			return true
		}
	}
	return false
}

func matchesAnyGlob(segment string, patterns []string) bool {
	segLower := strings.ToLower(segment)
	for _, pat := range patterns {
		if strings.Contains(pat, "/") {
			continue
		}
		if ok, err := doublestar.Match(pat, segment); err == nil && ok {
			return true
		}
		// Windows filenames are case-insensitive; also check lowercase match.
		if ok, err := doublestar.Match(strings.ToLower(pat), segLower); err == nil && ok {
			return true
		}
	}
	return false
}

func matchesAnyPathGlob(relPath string, patterns []string) bool {
	lowerPath := strings.ToLower(relPath)
	for _, pat := range patterns {
		if !strings.Contains(pat, "/") {
			continue
		}
		normPat := strings.TrimPrefix(strings.ReplaceAll(pat, "\\", "/"), "/")
		if ok, err := doublestar.Match(normPat, relPath); err == nil && ok {
			return true
		}
		if ok, err := doublestar.Match(strings.ToLower(normPat), lowerPath); err == nil && ok {
			return true
		}
	}
	return false
}
