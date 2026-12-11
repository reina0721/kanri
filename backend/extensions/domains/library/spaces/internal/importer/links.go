package importer

import (
	"net/url"
	"path"
	"regexp"
	"strings"
)

var (
	mdLinkOrImageRe = regexp.MustCompile(`(!?\[[^\]\r\n]*\])\(([^)\r\n]+)\)`)
	notionURLUUIDRe = regexp.MustCompile(`(?i)([0-9a-f]{32})(?:[?#].*)?$`)
)

// NormalizeLookupKey standardizes a lookup path/alias for case-insensitive matching.
func NormalizeLookupKey(raw string) string {
	s := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	s = strings.TrimPrefix(s, "./")
	s = strings.TrimPrefix(s, "/")
	return strings.ToLower(s)
}

// RewriteMarkdownLinks rewrites relative links, embedded image/attachment paths,
// Confluence placeholders, and Notion UUID links in Markdown to `kanri-node://<nodeId>`
// while preserving fenced code blocks, anchors (#heading), and external URLs.
func RewriteMarkdownLinks(md, sourceDir string, targets map[string]string) (string, int) {
	if strings.TrimSpace(md) == "" || len(targets) == 0 {
		return md, 0
	}
	lines := strings.Split(md, "\n")
	inFence := false
	rewritten := 0
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		lines[i] = mdLinkOrImageRe.ReplaceAllStringFunc(line, func(match string) string {
			sub := mdLinkOrImageRe.FindStringSubmatch(match)
			if len(sub) != 3 {
				return match
			}
			prefix := sub[1]
			rawDest := strings.TrimSpace(sub[2])
			destURL, titleSuffix := splitLinkDestAndTitle(rawDest)
			if destURL == "" {
				return match
			}
			targetNodeID, anchor, ok := resolveLinkDestination(destURL, sourceDir, targets)
			if !ok {
				return match
			}
			rewritten++
			uri := "kanri-node://" + targetNodeID
			if anchor != "" {
				uri += "#" + anchor
			}
			if titleSuffix != "" {
				return prefix + "(" + uri + " " + titleSuffix + ")"
			}
			return prefix + "(" + uri + ")"
		})
	}
	return strings.Join(lines, "\n"), rewritten
}

func splitLinkDestAndTitle(raw string) (dest string, title string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	if strings.HasPrefix(raw, "<") {
		if end := strings.IndexByte(raw, '>'); end > 1 {
			return strings.TrimSpace(raw[1:end]), strings.TrimSpace(raw[end+1:])
		}
	}
	// Handle optional Markdown title like `path/to/file.md "Title"`.
	if idx := strings.Index(raw, ` "`); idx > 0 && strings.HasSuffix(raw, `"`) {
		return strings.TrimSpace(raw[:idx]), strings.TrimSpace(raw[idx+1:])
	}
	if idx := strings.Index(raw, ` '`); idx > 0 && strings.HasSuffix(raw, `'`) {
		return strings.TrimSpace(raw[:idx]), strings.TrimSpace(raw[idx+1:])
	}
	return raw, ""
}

func resolveLinkDestination(dest, sourceDir string, targets map[string]string) (nodeID string, anchor string, ok bool) {
	rawPath, frag, _ := strings.Cut(dest, "#")
	rawPath = strings.TrimSpace(rawPath)
	anchor = strings.TrimSpace(frag)
	if rawPath == "" {
		return "", "", false
	}
	lower := strings.ToLower(rawPath)
	if strings.HasPrefix(lower, "kanri-node://") || strings.HasPrefix(lower, "mailto:") || strings.HasPrefix(lower, "data:") {
		return "", "", false
	}
	// Direct Confluence synthetic placeholder lookup (confluence-att://..., confluence-page://...).
	if strings.HasPrefix(lower, "confluence-att://") || strings.HasPrefix(lower, "confluence-page://") {
		if id, found := lookupVariants(rawPath, targets); found {
			return id, anchor, true
		}
		return "", "", false
	}
	// External HTTP(S) URLs: only match Notion workspace links if their 32-hex UUID exists in the import!
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		if strings.Contains(lower, "notion.so/") || strings.Contains(lower, "notion.site/") {
			if m := notionURLUUIDRe.FindStringSubmatch(rawPath); len(m) == 2 {
				if id, found := targets["notion-uuid:"+strings.ToLower(m[1])]; found {
					return id, anchor, true
				}
			}
		}
		return "", "", false
	}
	// Strip query string if present on relative links.
	if qIdx := strings.IndexByte(rawPath, '?'); qIdx >= 0 {
		rawPath = rawPath[:qIdx]
	}
	// Try both raw and URL-unescaped relative paths resolved against sourceDir.
	candidates := []string{rawPath}
	if decoded, err := url.PathUnescape(rawPath); err == nil && decoded != rawPath {
		candidates = append(candidates, decoded)
	}
	for _, cand := range candidates {
		slash := strings.ReplaceAll(cand, "\\", "/")
		joined := slash
		if !strings.HasPrefix(slash, "/") && sourceDir != "" {
			joined = path.Clean(sourceDir + "/" + slash)
		} else {
			joined = strings.TrimPrefix(path.Clean("/"+slash), "/")
		}
		if id, found := lookupVariants(joined, targets); found {
			return id, anchor, true
		}
		// Fallback: exact raw normalized path (e.g. root-relative or basename).
		if id, found := lookupVariants(slash, targets); found {
			return id, anchor, true
		}
		// Check embedded 32-hex Notion UUID in filename or link target.
		if uuid := extractNotionUUID(path.Base(cand)); uuid != "" {
			if id, found := targets["notion-uuid:"+uuid]; found {
				return id, anchor, true
			}
		}
	}
	return "", "", false
}

func lookupVariants(raw string, targets map[string]string) (string, bool) {
	norm := NormalizeLookupKey(raw)
	if norm == "" {
		return "", false
	}
	if id, ok := targets[norm]; ok {
		return id, true
	}
	if decoded, err := url.PathUnescape(norm); err == nil && decoded != norm {
		if id, ok := targets[decoded]; ok {
			return id, true
		}
	}
	if strings.HasSuffix(norm, ".md") {
		if id, ok := targets[strings.TrimSuffix(norm, ".md")]; ok {
			return id, true
		}
	}
	if strings.HasSuffix(norm, ".markdown") {
		if id, ok := targets[strings.TrimSuffix(norm, ".markdown")]; ok {
			return id, true
		}
	}
	return "", false
}
