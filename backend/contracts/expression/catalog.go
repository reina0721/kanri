package expression

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// DefaultLocale is the structural baseline and hard fallback locale for every
// leaf-owned message catalog (Decision D2).
const DefaultLocale = "en"

type messageEntry struct {
	text   string
	plural map[string]string
}

type compiledCatalog struct {
	locales map[string]map[string]messageEntry
	keys    []string
}

// Catalog holds a leaf-owned, immutable, pure-UTF-8 localized message bundle.
// Use LazyCatalog with //go:embed so Register() performs zero JSON parsing or I/O.
type Catalog struct {
	namespace string
	files     fs.FS
	once      sync.Once
	compiled  *compiledCatalog
	err       error
}

// LazyCatalog binds a leaf's embedded locales directory to its allowed namespace
// prefix(es) (comma-separated, e.g. "secrets" or "http,admission"). Actual JSON
// parsing and validation happen lazily on first Render or Validate call.
func LazyCatalog(namespace string, files fs.FS) *Catalog {
	return &Catalog{namespace: namespace, files: files}
}

func (c *Catalog) load() (*compiledCatalog, error) {
	c.once.Do(func() {
		c.compiled, c.err = compileCatalog(c.namespace, c.files)
	})
	return c.compiled, c.err
}

// Validate compiles and checks the catalog, returning all sorted semantic keys.
func (c *Catalog) Validate() ([]string, error) {
	compiled, err := c.load()
	if err != nil {
		return nil, err
	}
	return slices.Clone(compiled.keys), nil
}

// ValidateCatalog validates a leaf's locale filesystem directly (used by tests/arch).
func ValidateCatalog(namespace string, files fs.FS) ([]string, error) {
	compiled, err := compileCatalog(namespace, files)
	if err != nil {
		return nil, err
	}
	return slices.Clone(compiled.keys), nil
}

// Render selects the best matching locale from accepted (falling back to "en")
// and formats code with params as pure UTF-8 (never HTML-escaped).
func (c *Catalog) Render(accepted []string, code string, params map[string]any) (string, string) {
	if c == nil {
		return DefaultLocale, code
	}
	compiled, err := c.load()
	if err != nil || compiled == nil {
		return DefaultLocale, code
	}
	locale := matchLocale(compiled.locales, accepted)
	bundle := compiled.locales[locale]
	entry, ok := bundle[code]
	if !ok {
		locale = DefaultLocale
		entry, ok = compiled.locales[DefaultLocale][code]
		if !ok {
			return DefaultLocale, code
		}
	}
	tmpl := selectTemplate(entry, params)
	return locale, formatUTF8(tmpl, params)
}

func matchLocale(available map[string]map[string]messageEntry, accepted []string) string {
	for _, raw := range accepted {
		for _, candidate := range localeCandidates(raw) {
			if _, ok := available[candidate]; ok {
				return candidate
			}
		}
	}
	return DefaultLocale
}

func localeCandidates(tag string) []string {
	norm := normalizeLocaleTag(tag)
	if norm == "" {
		return nil
	}
	out := []string{norm}
	// Walk BCP-47 subtag parents (e.g. "en-US" -> "en", "zh-Hans-CN" -> "zh-Hans").
	cur := norm
	for {
		idx := strings.LastIndexByte(cur, '-')
		if idx <= 0 {
			break
		}
		cur = cur[:idx]
		if !slices.Contains(out, cur) {
			out = append(out, cur)
		}
	}
	// Map bare "zh" to "zh-Hans" if caller sent generic Chinese without script.
	if norm == "zh" && !slices.Contains(out, "zh-Hans") {
		out = append(out, "zh-Hans")
	}
	return out
}

// NormalizeLocale canonicalizes a BCP-47 locale tag (e.g. "zh_cn" -> "zh-Hans").
func NormalizeLocale(raw string) string { return normalizeLocaleTag(raw) }

func normalizeLocaleTag(raw string) string {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "_", "-"))
	if raw == "" {
		return ""
	}
	parts := strings.Split(raw, "-")
	for i, part := range parts {
		switch {
		case i == 0:
			parts[i] = strings.ToLower(part)
		case len(part) == 4 && isASCIIAlpha(part):
			parts[i] = strings.ToUpper(part[:1]) + strings.ToLower(part[1:])
		case len(part) == 2 && isASCIIAlpha(part):
			parts[i] = strings.ToUpper(part)
		default:
			parts[i] = strings.ToLower(part)
		}
	}
	joined := strings.Join(parts, "-")
	switch joined {
	case "zh-CN", "zh-SG", "zh-Hans-CN", "zh-Hans-SG":
		return "zh-Hans"
	case "zh-TW", "zh-HK", "zh-MO", "zh-Hant-TW", "zh-Hant-HK", "zh-Hant-MO":
		return "zh-Hant"
	default:
		return joined
	}
}

func selectTemplate(entry messageEntry, params map[string]any) string {
	if len(entry.plural) == 0 {
		return entry.text
	}
	count, ok := extractInt(params["count"])
	if ok {
		if count == 0 {
			if zero, exists := entry.plural["zero"]; exists {
				return zero
			}
		}
		if count == 1 {
			if one, exists := entry.plural["one"]; exists {
				return one
			}
		}
	}
	if other, exists := entry.plural["other"]; exists {
		return other
	}
	for _, form := range []string{"one", "zero", "few", "many"} {
		if v, exists := entry.plural[form]; exists {
			return v
		}
	}
	return entry.text
}

func extractInt(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int8:
		return int64(n), true
	case int16:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case uint:
		return int64(n), true
	case uint32:
		return int64(n), true
	case uint64:
		return int64(n), true
	case float64:
		if n == float64(int64(n)) {
			return int64(n), true
		}
	}
	return 0, false
}

func formatUTF8(tmpl string, params map[string]any) string {
	if len(params) == 0 || !strings.ContainsRune(tmpl, '{') {
		return tmpl
	}
	var b strings.Builder
	b.Grow(len(tmpl))
	for i := 0; i < len(tmpl); {
		open := strings.IndexByte(tmpl[i:], '{')
		if open < 0 {
			b.WriteString(tmpl[i:])
			break
		}
		b.WriteString(tmpl[i : i+open])
		start := i + open + 1
		closeRel := strings.IndexByte(tmpl[start:], '}')
		if closeRel < 0 {
			b.WriteString(tmpl[i+open:])
			break
		}
		key := tmpl[start : start+closeRel]
		if val, ok := params[key]; ok {
			b.WriteString(formatParam(val))
		} else {
			b.WriteByte('{')
			b.WriteString(key)
			b.WriteByte('}')
		}
		i = start + closeRel + 1
	}
	return b.String()
}

func formatParam(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case int32:
		return strconv.FormatInt(int64(x), 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case bool:
		return strconv.FormatBool(x)
	default:
		return fmt.Sprint(x)
	}
}

func compileCatalog(namespace string, files fs.FS) (*compiledCatalog, error) {
	if files == nil {
		return nil, errors.New("locale catalog filesystem is nil")
	}
	prefixes := parsePrefixes(namespace)
	if len(prefixes) == 0 {
		return nil, errors.New("locale catalog namespace is required")
	}
	// Support either root *.json or nested locales/*.json inside embed.FS.
	baseDir := "."
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, err
	}
	hasJSON := false
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			hasJSON = true
			break
		}
	}
	if !hasJSON {
		if sub, subErr := fs.ReadDir(files, "locales"); subErr == nil {
			baseDir = "locales"
			entries = sub
		} else if sub, subErr := fs.ReadDir(files, "internal/locales"); subErr == nil {
			baseDir = "internal/locales"
			entries = sub
		}
	}
	locales := make(map[string]map[string]messageEntry)
	for _, entry := range entries {
		if entry.IsDir() {
			return nil, fmt.Errorf("unexpected subdirectory %q in locale catalog", entry.Name())
		}
		name := entry.Name()
		if strings.HasSuffix(name, ".go") {
			continue
		}
		if !strings.HasSuffix(name, ".json") {
			return nil, fmt.Errorf("unexpected non-json file %q in locale catalog", name)
		}
		tag := strings.TrimSuffix(name, ".json")
		if !IsCanonicalBCP47(tag) {
			return nil, fmt.Errorf("locale file %q is not a canonical BCP-47 tag", name)
		}
		filePath := name
		if baseDir != "." {
			filePath = path.Join(baseDir, name)
		}
		raw, err := fs.ReadFile(files, filePath)
		if err != nil {
			return nil, err
		}
		parsed, err := parseLocaleFile(raw)
		if err != nil {
			return nil, fmt.Errorf("locale %s: %w", tag, err)
		}
		locales[tag] = parsed
	}
	base, ok := locales[DefaultLocale]
	if !ok {
		return nil, fmt.Errorf("locale catalog %q missing mandatory %s.json baseline", namespace, DefaultLocale)
	}
	if len(base) == 0 {
		return nil, fmt.Errorf("locale catalog %q has empty %s.json baseline", namespace, DefaultLocale)
	}
	basePlaceholders := make(map[string][]string, len(base))
	keys := slices.Sorted(maps.Keys(base))
	for _, key := range keys {
		if !matchesAnyPrefix(key, prefixes) {
			return nil, fmt.Errorf("key %q does not belong to namespace %q", key, namespace)
		}
		ph, err := extractEntryPlaceholders(base[key])
		if err != nil {
			return nil, fmt.Errorf("locale %s key %q: %w", DefaultLocale, key, err)
		}
		basePlaceholders[key] = ph
	}
	for tag, bundle := range locales {
		if tag == DefaultLocale {
			continue
		}
		for _, key := range keys {
			entry, exists := bundle[key]
			if !exists {
				return nil, fmt.Errorf("locale %s missing key %q", tag, key)
			}
			ph, err := extractEntryPlaceholders(entry)
			if err != nil {
				return nil, fmt.Errorf("locale %s key %q: %w", tag, key, err)
			}
			if !slices.Equal(ph, basePlaceholders[key]) {
				return nil, fmt.Errorf("locale %s key %q placeholders %v differ from %s baseline %v", tag, key, ph, DefaultLocale, basePlaceholders[key])
			}
		}
		for key := range bundle {
			if _, exists := base[key]; !exists {
				return nil, fmt.Errorf("locale %s has orphan key %q absent from %s.json", tag, key, DefaultLocale)
			}
		}
	}
	return &compiledCatalog{locales: locales, keys: keys}, nil
}

func parsePrefixes(namespace string) []string {
	var out []string
	for part := range strings.SplitSeq(namespace, ",") {
		p := strings.TrimSpace(part)
		if p != "" {
			out = append(out, p+".")
		}
	}
	return out
}

func matchesAnyPrefix(key string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(key, prefix) && len(key) > len(prefix) {
			return true
		}
	}
	return false
}

func parseLocaleFile(raw []byte) (map[string]messageEntry, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil, err
	}
	out := make(map[string]messageEntry, len(top))
	for k, v := range top {
		if strings.TrimSpace(k) == "" {
			return nil, errors.New("empty message key")
		}
		trimmed := strings.TrimSpace(string(v))
		if strings.HasPrefix(trimmed, `"`) {
			var s string
			if err := json.Unmarshal(v, &s); err != nil {
				return nil, fmt.Errorf("key %q: %w", k, err)
			}
			if strings.TrimSpace(s) == "" {
				return nil, fmt.Errorf("key %q has empty message", k)
			}
			out[k] = messageEntry{text: s}
			continue
		}
		if strings.HasPrefix(trimmed, "{") {
			var forms map[string]string
			if err := json.Unmarshal(v, &forms); err != nil {
				return nil, fmt.Errorf("key %q plural object: %w", k, err)
			}
			if _, hasOther := forms["other"]; !hasOther || strings.TrimSpace(forms["other"]) == "" {
				return nil, fmt.Errorf("key %q plural object requires non-empty \"other\" form", k)
			}
			for form, text := range forms {
				switch form {
				case "zero", "one", "two", "few", "many", "other":
				default:
					return nil, fmt.Errorf("key %q unsupported plural form %q", k, form)
				}
				if strings.TrimSpace(text) == "" {
					return nil, fmt.Errorf("key %q plural form %q is empty", k, form)
				}
			}
			out[k] = messageEntry{plural: forms}
			continue
		}
		return nil, fmt.Errorf("key %q must be a string or plural object", k)
	}
	return out, nil
}

func extractEntryPlaceholders(entry messageEntry) ([]string, error) {
	if len(entry.plural) == 0 {
		return extractPlaceholders(entry.text)
	}
	seen := map[string]struct{}{}
	for _, text := range entry.plural {
		ph, err := extractPlaceholders(text)
		if err != nil {
			return nil, err
		}
		for _, name := range ph {
			seen[name] = struct{}{}
		}
	}
	return slices.Sorted(maps.Keys(seen)), nil
}

func extractPlaceholders(text string) ([]string, error) {
	seen := map[string]struct{}{}
	for i := 0; i < len(text); {
		ch := text[i]
		if ch == '}' {
			return nil, errors.New("unmatched '}'")
		}
		if ch != '{' {
			i++
			continue
		}
		end := strings.IndexByte(text[i+1:], '}')
		if end < 0 {
			return nil, errors.New("unclosed '{'")
		}
		name := text[i+1 : i+1+end]
		if !validPlaceholderName(name) {
			return nil, fmt.Errorf("invalid placeholder {%s}", name)
		}
		seen[name] = struct{}{}
		i = i + 1 + end + 1
	}
	return slices.Sorted(maps.Keys(seen)), nil
}

func validPlaceholderName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isLetter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isLetter {
			return false
		}
		if !isLetter && !isDigit && c != '_' {
			return false
		}
	}
	return true
}

// IsCanonicalBCP47 validates canonical BCP-47 locale filenames such as
// "en", "zh-Hans", "zh-Hant", "ja", "ko", "fr", "id", "vi", "yue", "pt-BR".
func IsCanonicalBCP47(tag string) bool {
	if tag == "" || strings.Contains(tag, "_") {
		return false
	}
	parts := strings.Split(tag, "-")
	if len(parts) == 0 || len(parts) > 3 {
		return false
	}
	lang := parts[0]
	if (len(lang) != 2 && len(lang) != 3) || !isLowerASCIIAlpha(lang) {
		return false
	}
	for i := 1; i < len(parts); i++ {
		p := parts[i]
		switch {
		case len(p) == 4 && isTitleASCIIAlpha(p):
			if i != 1 {
				return false
			}
		case len(p) == 2 && isUpperASCIIAlpha(p):
			if i != len(parts)-1 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func isASCIIAlpha(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
			return false
		}
	}
	return len(s) > 0
}

func isLowerASCIIAlpha(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 'a' || s[i] > 'z' {
			return false
		}
	}
	return len(s) > 0
}

func isUpperASCIIAlpha(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 'A' || s[i] > 'Z' {
			return false
		}
	}
	return len(s) > 0
}

func isTitleASCIIAlpha(s string) bool {
	if len(s) == 0 || s[0] < 'A' || s[0] > 'Z' {
		return false
	}
	return isLowerASCIIAlpha(s[1:])
}
