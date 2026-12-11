// Package importer parses external knowledge base archives (Markdown ZIP,
// Confluence Space Export ZIP, and Notion Export ZIP) into a validated,
// cross-platform safe intermediate tree ready for transactional import into Kanri.
package importer

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/spaces"
	"golang.org/x/text/unicode/norm"
)

var (
	ErrUnsafeArchivePath = errors.New("archive contains unsafe path traversal or absolute path")
	ErrArchiveTooLarge   = errors.New("archive exceeds maximum uncompressed byte limit")
	ErrTooManyFiles      = errors.New("archive exceeds maximum file count limit")
	ErrMaxDepthExceeded  = errors.New("archive exceeds maximum directory nesting depth")
	ErrInvalidArchive    = errors.New("invalid or corrupted zip archive")
	ErrUnsupportedFormat = errors.New("unsupported import archive format")
)

type Options struct {
	Format          string
	MaxArchiveBytes int64
	MaxFiles        int
	MaxDepth        int
}

func normalizeOptions(opts Options) Options {
	if opts.MaxArchiveBytes <= 0 {
		opts.MaxArchiveBytes = 200 << 20
	}
	if opts.MaxFiles <= 0 {
		opts.MaxFiles = 5000
	}
	if opts.MaxDepth <= 0 {
		opts.MaxDepth = 20
	}
	return opts
}

type PlanFolder struct {
	Key       string
	ParentKey string
	Name      string
	Depth     int
}

type PlanAsset struct {
	Key        string
	ParentKey  string
	Name       string
	MIMEType   string
	Data       []byte
	LookupKeys []string
}

type PlanDoc struct {
	Key        string
	ParentKey  string
	Title      string
	Name       string
	Markdown   string
	SourceDir  string
	LookupKeys []string
	Tags       []string
}

type Plan struct {
	Folders  []PlanFolder
	Assets   []PlanAsset
	Docs     []PlanDoc
	Warnings []string
}

type zipEntry struct {
	rawPath string
	relPath string
	isDir   bool
	data    []byte
}

// ParseArchive validates and parses a ZIP archive in one of the supported KB export formats.
func ParseArchive(data []byte, opts Options) (*Plan, error) {
	opts = normalizeOptions(opts)
	if int64(len(data)) > opts.MaxArchiveBytes {
		return nil, ErrArchiveTooLarge
	}
	switch opts.Format {
	case api.ImportFormatMarkdownZip:
		entries, warnings, err := readSafeZipEntries(data, opts)
		if err != nil {
			return nil, err
		}
		plan, err := parseMarkdownZip(entries, opts)
		if err != nil {
			return nil, err
		}
		plan.Warnings = append(warnings, plan.Warnings...)
		return plan, nil
	case api.ImportFormatConfluence:
		entries, warnings, err := readSafeZipEntries(data, opts)
		if err != nil {
			return nil, err
		}
		plan, err := parseConfluenceZip(entries, opts)
		if err != nil {
			return nil, err
		}
		plan.Warnings = append(warnings, plan.Warnings...)
		return plan, nil
	case api.ImportFormatNotion:
		return parseNotionZip(data, opts)
	default:
		return nil, ErrUnsupportedFormat
	}
}

// ValidateZipPath rejects Zip-Slip traversal, absolute paths, drive letters, NUL bytes, and invalid UTF-8.
func ValidateZipPath(raw string) (string, bool) {
	if raw == "" || !utf8.ValidString(raw) || strings.ContainsRune(raw, '\x00') {
		return "", false
	}
	if strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "\\") {
		return "", false
	}
	if len(raw) >= 2 && raw[1] == ':' && ((raw[0] >= 'a' && raw[0] <= 'z') || (raw[0] >= 'A' && raw[0] <= 'Z')) {
		return "", false
	}
	slash := strings.ReplaceAll(raw, "\\", "/")
	trimmed := strings.TrimSuffix(slash, "/")
	if trimmed == "" {
		return "", false
	}
	parts := strings.Split(trimmed, "/")
	cleanParts := make([]string, 0, len(parts))
	for _, seg := range parts {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			return "", false
		}
		cleanParts = append(cleanParts, seg)
	}
	if len(cleanParts) == 0 {
		return "", false
	}
	return strings.Join(cleanParts, "/"), true
}

func isIgnoredJunkPath(relPath string) bool {
	parts := strings.Split(relPath, "/")
	for _, seg := range parts {
		low := strings.ToLower(seg)
		if low == "__macosx" || low == ".ds_store" || low == "thumbs.db" || low == "desktop.ini" {
			return true
		}
		if strings.HasPrefix(seg, "._") {
			return true
		}
	}
	return false
}

func readSafeZipEntries(data []byte, opts Options) ([]zipEntry, []string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrInvalidArchive, err)
	}
	var entries []zipEntry
	var warnings []string
	var totalBytes int64
	var fileCount int

	for _, f := range zr.File {
		rel, ok := ValidateZipPath(f.Name)
		if !ok {
			return nil, nil, fmt.Errorf("%w: %q", ErrUnsafeArchivePath, f.Name)
		}
		if isIgnoredJunkPath(rel) {
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			warnings = append(warnings, fmt.Sprintf("skipped symlink entry: %s", rel))
			continue
		}
		isDir := f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/")
		depth := strings.Count(rel, "/")
		if isDir {
			depth++
		}
		if depth > opts.MaxDepth {
			return nil, nil, fmt.Errorf("%w: %s (depth %d > %d)", ErrMaxDepthExceeded, rel, depth, opts.MaxDepth)
		}
		if isDir {
			entries = append(entries, zipEntry{rawPath: f.Name, relPath: rel, isDir: true})
			continue
		}
		fileCount++
		if fileCount > opts.MaxFiles {
			return nil, nil, fmt.Errorf("%w: exceeds %d files", ErrTooManyFiles, opts.MaxFiles)
		}
		remaining := opts.MaxArchiveBytes - totalBytes
		if remaining < 0 {
			return nil, nil, ErrArchiveTooLarge
		}
		rc, oErr := f.Open()
		if oErr != nil {
			return nil, nil, fmt.Errorf("%w: open %s: %v", ErrInvalidArchive, rel, oErr)
		}
		buf, rErr := io.ReadAll(io.LimitReader(rc, remaining+1))
		_ = rc.Close() // Release zip entry stream immediately after bounded read.
		if rErr != nil {
			return nil, nil, fmt.Errorf("%w: read %s: %v", ErrInvalidArchive, rel, rErr)
		}
		totalBytes += int64(len(buf))
		if totalBytes > opts.MaxArchiveBytes {
			return nil, nil, ErrArchiveTooLarge
		}
		entries = append(entries, zipEntry{
			rawPath: f.Name,
			relPath: rel,
			isDir:   false,
			data:    buf,
		})
	}
	return entries, warnings, nil
}

// SanitizeNodeName converts arbitrary external filenames or page titles into
// NFD->NFC normalized, Windows/macOS/Linux-safe node names accepted by spaces.ValidateNodeName.
func SanitizeNodeName(raw string) string {
	s := norm.NFC.String(strings.TrimSpace(raw))
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			continue
		}
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			b.WriteByte('-')
		default:
			b.WriteRune(r)
		}
	}
	cleaned := strings.TrimSpace(b.String())
	cleaned = strings.TrimRight(cleaned, ". ")
	cleaned = strings.TrimLeft(cleaned, " ")
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		cleaned = "Untitled"
	}
	// Truncate cleanly to <= 200 UTF-8 bytes preserving file extension if present.
	if len(cleaned) > 200 {
		ext := path.Ext(cleaned)
		if len(ext) > 24 {
			ext = ""
		}
		stem := strings.TrimSuffix(cleaned, ext)
		budget := 200 - len(ext)
		for len(stem) > budget && len(stem) > 0 {
			_, sz := utf8.DecodeLastRuneInString(stem)
			stem = stem[:len(stem)-sz]
		}
		stem = strings.TrimRight(stem, ". ")
		if stem == "" {
			stem = "Untitled"
		}
		cleaned = stem + ext
	}
	if disp, _, ok := spaces.ValidateNodeName(cleaned); ok {
		return disp
	}
	// Prefix Windows reserved device stems (CON, NUL, PRN, AUX, COM1..9, LPT1..9).
	prefixed := "_" + cleaned
	if disp, _, ok := spaces.ValidateNodeName(prefixed); ok {
		return disp
	}
	return "Untitled"
}

func ensureMDExt(name string) string {
	low := strings.ToLower(name)
	if strings.HasSuffix(low, ".md") || strings.HasSuffix(low, ".markdown") {
		return name
	}
	return SanitizeNodeName(name + ".md")
}

func isMarkdownExt(filename string) bool {
	low := strings.ToLower(path.Ext(filename))
	return low == ".md" || low == ".markdown"
}

func isHTMLExt(filename string) bool {
	low := strings.ToLower(path.Ext(filename))
	return low == ".html" || low == ".htm"
}

func uniqueFolderKey(seen map[string]struct{}, folders *[]PlanFolder, parentKey, rawKey, name string, depth int) string {
	if _, ok := seen[rawKey]; ok {
		return rawKey
	}
	seen[rawKey] = struct{}{}
	*folders = append(*folders, PlanFolder{
		Key:       rawKey,
		ParentKey: parentKey,
		Name:      SanitizeNodeName(name),
		Depth:     depth,
	})
	return rawKey
}
