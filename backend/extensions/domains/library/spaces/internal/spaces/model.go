package spaces

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sergi/go-diff/diffmatchpatch"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	"golang.org/x/text/unicode/norm"
)

var spaceSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,63}$`)

func isWindowsReserved(stem string) bool {
	switch stem {
	case "con", "prn", "aux", "nul",
		"com1", "com2", "com3", "com4", "com5", "com6", "com7", "com8", "com9",
		"lpt1", "lpt2", "lpt3", "lpt4", "lpt5", "lpt6", "lpt7", "lpt8", "lpt9":
		return true
	default:
		return false
	}
}

func NormalizeSlug(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func ValidSlug(slug string) bool {
	return spaceSlugRe.MatchString(slug)
}

func ValidSpaceName(name string) bool {
	n := utf8.RuneCountInString(strings.TrimSpace(name))
	return n >= 1 && n <= 80
}

// ValidateUploadIgnorePatterns bounds .kanriignore / .gitignore text length and line counts.
func ValidateUploadIgnorePatterns(raw string) (string, bool) {
	if len(raw) > 65536 || !utf8.ValidString(raw) {
		return "", false
	}
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	if len(lines) > 1000 {
		return "", false
	}
	for _, ln := range lines {
		if len(ln) > 512 {
			return "", false
		}
	}
	return normalized, true
}

// SanitizeUploadIgnorePresets validates built-in upload ignore preset IDs.
func SanitizeUploadIgnorePresets(raw []string) ([]string, bool) {
	allowed := map[string]struct{}{
		"secrets":    {},
		"os_junk":    {},
		"vcs_build":  {},
		"ide_meta":   {},
		"media_temp": {},
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		p := strings.TrimSpace(item)
		if _, ok := allowed[p]; !ok {
			return nil, false
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out, true
}

// ValidateNodeName enforces cross-platform (Windows + macOS + Linux) filename safety
// and returns the NFC display name and lowercase collision-prevention key.
func ValidateNodeName(raw string) (display string, normalized string, ok bool) {
	if raw == "" || !utf8.ValidString(raw) {
		return "", "", false
	}
	// Windows forbids trailing dots or spaces; check raw before TrimSpace strips trailing spaces.
	if strings.HasSuffix(raw, ".") || strings.HasSuffix(raw, " ") {
		return "", "", false
	}
	display = norm.NFC.String(strings.TrimSpace(raw))
	if display == "" || len(display) > 255 {
		return "", "", false
	}
	if display == "." || display == ".." {
		return "", "", false
	}
	if strings.HasSuffix(display, ".") || strings.HasSuffix(display, " ") {
		return "", "", false
	}
	for _, r := range display {
		if r < 0x20 || r == 0x7f {
			return "", "", false
		}
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			return "", "", false
		}
	}
	lower := strings.ToLower(display)
	stem := lower
	if dot := strings.IndexByte(stem, '.'); dot >= 0 {
		stem = stem[:dot]
	}
	if isWindowsReserved(strings.TrimSpace(stem)) {
		return "", "", false
	}
	return display, lower, true
}

// SplitRelPath validates and splits a repository-relative path like "docs/2026/plan.md".
func SplitRelPath(raw string) ([]string, bool) {
	p := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	p = strings.TrimPrefix(p, "/")
	p = strings.TrimSuffix(p, "/")
	if p == "" {
		return nil, false
	}
	rawSegs := strings.Split(p, "/")
	if len(rawSegs) > 64 {
		return nil, false
	}
	out := make([]string, 0, len(rawSegs))
	for _, seg := range rawSegs {
		disp, _, ok := ValidateNodeName(seg)
		if !ok {
			return nil, false
		}
		out = append(out, disp)
	}
	return out, true
}

// ClassifyPreviewKind maps filename extension and MIME type to a friendly UI viewer mode.
func ClassifyPreviewKind(filename, mimeType string) string {
	ext := strings.ToLower(path.Ext(filename))
	mime := strings.ToLower(strings.TrimSpace(mimeType))
	if idx := strings.IndexByte(mime, ';'); idx >= 0 {
		mime = strings.TrimSpace(mime[:idx])
	}
	switch ext {
	case ".kdoc":
		return "doc"
	case ".md", ".markdown", ".mdx":
		return "markdown"
	case ".kform":
		return "form"
	case ".kbase":
		return "bitable"
	case ".ksheet":
		return "sheet"
	case ".kboard":
		return "whiteboard"
	case ".kmind":
		return "mindnote"
	case ".txt", ".log", ".csv", ".tsv", ".ini", ".env", ".conf", ".cfg", ".properties", ".gitignore", ".kanriignore":
		return "text"
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".py", ".rs", ".java", ".kt", ".swift", ".rb", ".php",
		".c", ".cpp", ".cc", ".h", ".hpp", ".cs", ".vue", ".svelte", ".graphql", ".gql", ".proto", ".tf",
		".json", ".jsonl", ".ndjson", ".yaml", ".yml", ".toml", ".xml", ".html", ".htm", ".css", ".scss", ".less",
		".sql", ".sh", ".bash", ".zsh", ".ps1", ".bat", ".cmd", ".diff", ".patch", ".dockerfile":
		return "code"
	case ".pdf":
		return "pdf"
	case ".png", ".jpg", ".jpeg", ".jfif", ".gif", ".webp", ".svg", ".avif", ".bmp", ".ico", ".tif", ".tiff":
		return "image"
	case ".heic", ".heif", ".psd", ".ai", ".raw", ".cr2", ".nef", ".dng", ".arw":
		return "binary"
	case ".mp3", ".wav", ".ogg", ".oga", ".opus", ".flac", ".m4a", ".aac", ".weba":
		return "audio"
	case ".mp4", ".m4v", ".webm", ".ogv", ".mov", ".mkv":
		return "video"
	case ".doc", ".docx", ".docm", ".dotx", ".xls", ".xlsx", ".xlsm", ".xltx", ".ppt", ".pptx", ".pptm", ".ppsx", ".potx", ".odt", ".ods", ".odp", ".rtf", ".wps", ".et", ".dps":
		return "office"
	case ".eml", ".msg":
		return "email"
	case ".epub":
		return "ebook"
	}
	switch {
	case mime == "text/markdown":
		return "markdown"
	case strings.HasPrefix(mime, "text/"), mime == "application/json", mime == "application/xml":
		return "text"
	case mime == "application/pdf":
		return "pdf"
	case strings.HasPrefix(mime, "image/"):
		switch mime {
		case "image/heic", "image/heif", "image/vnd.adobe.photoshop", "image/x-adobe-dng", "image/x-canon-cr2", "image/x-nikon-nef":
			return "binary"
		}
		return "image"
	case strings.HasPrefix(mime, "audio/"):
		return "audio"
	case strings.HasPrefix(mime, "video/"):
		return "video"
	case strings.Contains(mime, "wordprocessingml"), strings.Contains(mime, "spreadsheetml"), strings.Contains(mime, "presentationml"),
		mime == "application/msword", mime == "application/vnd.ms-excel", mime == "application/vnd.ms-powerpoint",
		mime == "application/vnd.oasis.opendocument.text", mime == "application/vnd.oasis.opendocument.spreadsheet", mime == "application/vnd.oasis.opendocument.presentation",
		mime == "application/rtf", mime == "text/rtf", mime == "application/kswps", mime == "application/kset", mime == "application/ksdps":
		return "office"
	case mime == "message/rfc822", mime == "application/vnd.ms-outlook":
		return "email"
	case mime == "application/epub+zip":
		return "ebook"
	default:
		return "binary"
	}
}

func IsTextPreviewKind(kind string) bool {
	return kind == "markdown" || kind == "text" || kind == "code"
}

func DefaultMIMEForName(filename string) string {
	ext := strings.ToLower(path.Ext(filename))
	switch ext {
	case ".kdoc":
		return "application/vnd.kanri.doc+json; charset=utf-8"
	case ".md", ".markdown", ".mdx":
		return "text/markdown; charset=utf-8"
	case ".kform":
		return "application/vnd.kanri.form+json; charset=utf-8"
	case ".kbase":
		return "application/vnd.kanri.bitable+json; charset=utf-8"
	case ".ksheet":
		return "application/vnd.kanri.sheet+json; charset=utf-8"
	case ".kboard":
		return "application/vnd.kanri.whiteboard+json; charset=utf-8"
	case ".kmind":
		return "application/vnd.kanri.mindnote+json; charset=utf-8"
	case ".txt", ".log", ".ini", ".env", ".conf", ".cfg", ".properties", ".gitignore", ".kanriignore":
		return "text/plain; charset=utf-8"
	case ".json", ".jsonl", ".ndjson":
		return "application/json; charset=utf-8"
	case ".yaml", ".yml":
		return "application/yaml; charset=utf-8"
	case ".toml":
		return "application/toml; charset=utf-8"
	case ".csv":
		return "text/csv; charset=utf-8"
	case ".tsv":
		return "text/tab-separated-values; charset=utf-8"
	case ".xml":
		return "application/xml; charset=utf-8"
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".css", ".scss", ".less":
		return "text/css; charset=utf-8"
	case ".js", ".jsx", ".mjs", ".cjs":
		return "text/javascript; charset=utf-8"
	case ".ts", ".tsx", ".go", ".py", ".rs", ".java", ".kt", ".swift", ".rb", ".php",
		".c", ".cpp", ".cc", ".h", ".hpp", ".cs", ".vue", ".svelte", ".graphql", ".gql",
		".proto", ".tf", ".sql", ".sh", ".bash", ".zsh", ".ps1", ".bat", ".cmd", ".diff", ".patch", ".dockerfile":
		return "text/plain; charset=utf-8"
	case ".pdf":
		return "application/pdf"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg", ".jfif":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	case ".bmp":
		return "image/bmp"
	case ".ico":
		return "image/x-icon"
	case ".avif":
		return "image/avif"
	case ".tif", ".tiff":
		return "image/tiff"
	case ".heic":
		return "image/heic"
	case ".heif":
		return "image/heif"
	case ".psd":
		return "image/vnd.adobe.photoshop"
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".ogg", ".oga":
		return "audio/ogg"
	case ".opus":
		return "audio/opus"
	case ".flac":
		return "audio/flac"
	case ".m4a":
		return "audio/mp4"
	case ".aac":
		return "audio/aac"
	case ".weba":
		return "audio/webm"
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".ogv":
		return "video/ogg"
	case ".mov":
		return "video/quicktime"
	case ".mkv":
		return "video/x-matroska"
	case ".zip":
		return "application/zip"
	case ".tar":
		return "application/x-tar"
	case ".gz", ".tgz":
		return "application/gzip"
	case ".7z":
		return "application/x-7z-compressed"
	case ".rar":
		return "application/vnd.rar"
	case ".doc":
		return "application/msword"
	case ".docx", ".docm", ".dotx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case ".xls":
		return "application/vnd.ms-excel"
	case ".xlsx", ".xlsm", ".xltx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case ".ppt":
		return "application/vnd.ms-powerpoint"
	case ".pptx", ".pptm", ".ppsx", ".potx":
		return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	case ".odt":
		return "application/vnd.oasis.opendocument.text"
	case ".ods":
		return "application/vnd.oasis.opendocument.spreadsheet"
	case ".odp":
		return "application/vnd.oasis.opendocument.presentation"
	case ".rtf":
		return "application/rtf"
	case ".wps":
		return "application/kswps"
	case ".et":
		return "application/kset"
	case ".dps":
		return "application/ksdps"
	case ".eml":
		return "message/rfc822"
	case ".msg":
		return "application/vnd.ms-outlook"
	case ".epub":
		return "application/epub+zip"
	default:
		return "application/octet-stream"
	}
}

// ComputeLineDiff computes a clean line-oriented diff between two UTF-8 text revisions.
func ComputeLineDiff(oldText, newText string) []api.DiffLine {
	dmp := diffmatchpatch.New()
	a, b, lineArray := dmp.DiffLinesToChars(oldText, newText)
	diffs := dmp.DiffMain(a, b, false)
	diffs = dmp.DiffCharsToLines(diffs, lineArray)
	var out []api.DiffLine
	oldLn, newLn := 1, 1
	for _, d := range diffs {
		lines := strings.Split(d.Text, "\n")
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		for _, line := range lines {
			switch d.Type {
			case diffmatchpatch.DiffEqual:
				out = append(out, api.DiffLine{Op: "equal", Text: line, OldLine: oldLn, NewLine: newLn})
				oldLn++
				newLn++
			case diffmatchpatch.DiffDelete:
				out = append(out, api.DiffLine{Op: "delete", Text: line, OldLine: oldLn})
				oldLn++
			case diffmatchpatch.DiffInsert:
				out = append(out, api.DiffLine{Op: "insert", Text: line, NewLine: newLn})
				newLn++
			}
		}
	}
	return out
}

func NormalizeTags(tags []string) []string {
	out := make([]string, 0, len(tags))
	for _, raw := range tags {
		t := strings.TrimSpace(raw)
		if t == "" || utf8.RuneCountInString(t) > 32 {
			continue
		}
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
		if len(out) >= 20 {
			break
		}
	}
	return out
}

func NewID(now time.Time) (string, error) {
	var b [16]byte
	ms := uint64(now.UTC().UnixMilli())
	b[0] = byte(ms >> 40)
	b[1] = byte(ms >> 32)
	b[2] = byte(ms >> 24)
	b[3] = byte(ms >> 16)
	b[4] = byte(ms >> 8)
	b[5] = byte(ms)
	if _, err := rand.Read(b[6:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x70
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		binary.BigEndian.Uint32(b[0:4]),
		binary.BigEndian.Uint16(b[4:6]),
		binary.BigEndian.Uint16(b[6:8]),
		binary.BigEndian.Uint16(b[8:10]),
		b[10:16],
	), nil
}
