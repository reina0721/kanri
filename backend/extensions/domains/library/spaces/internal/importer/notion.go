package importer

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/spaces"
)

var notionUUIDSuffixRe = regexp.MustCompile(`(?i)^(.+?)\s+([0-9a-f]{32})$`)

// stripNotionUUID removes Notion's trailing 32-hex UUID suffix from a folder name or file stem
// while returning the lowercase UUID for cross-page link lookup.
func stripNotionUUID(segment string) (clean string, uuid string) {
	if m := notionUUIDSuffixRe.FindStringSubmatch(strings.TrimSpace(segment)); len(m) == 3 {
		return strings.TrimSpace(m[1]), strings.ToLower(m[2])
	}
	return strings.TrimSpace(segment), ""
}

func extractNotionUUID(segment string) string {
	ext := path.Ext(segment)
	stem := strings.TrimSuffix(segment, ext)
	_, uuid := stripNotionUUID(stem)
	return uuid
}

func parseNotionZip(data []byte, opts Options) (*Plan, error) {
	curData := data
	var allWarnings []string
	// Notion exports often wrap the actual content inside a single nested `Export-<uuid>.zip`.
	for unwrap := 0; unwrap < 2; unwrap++ {
		entries, warnings, err := readSafeZipEntries(curData, opts)
		if err != nil {
			return nil, err
		}
		allWarnings = append(allWarnings, warnings...)
		nestedZip := findSingleNestedNotionZip(entries)
		if nestedZip != nil {
			curData = nestedZip.data
			continue
		}
		plan, err := buildNotionPlan(entries)
		if err != nil {
			return nil, err
		}
		plan.Warnings = append(allWarnings, plan.Warnings...)
		return plan, nil
	}
	entries, warnings, err := readSafeZipEntries(curData, opts)
	if err != nil {
		return nil, err
	}
	plan, err := buildNotionPlan(entries)
	if err != nil {
		return nil, err
	}
	plan.Warnings = append(append(allWarnings, warnings...), plan.Warnings...)
	return plan, nil
}

func findSingleNestedNotionZip(entries []zipEntry) *zipEntry {
	var zips []*zipEntry
	nonZipFiles := 0
	for i := range entries {
		if entries[i].isDir {
			continue
		}
		if strings.HasSuffix(strings.ToLower(entries[i].relPath), ".zip") {
			zips = append(zips, &entries[i])
		} else {
			nonZipFiles++
		}
	}
	if len(zips) == 1 && nonZipFiles == 0 {
		return zips[0]
	}
	// Notion sometimes includes a root index.html alongside a single Export-*.zip.
	if len(zips) == 1 && nonZipFiles == 1 && strings.HasPrefix(strings.ToLower(path.Base(zips[0].relPath)), "export-") {
		return zips[0]
	}
	return nil
}

func buildNotionPlan(entries []zipEntry) (*Plan, error) {
	plan := &Plan{}
	seenFolders := make(map[string]struct{})

	ensureDirs := func(relDir string) string {
		if relDir == "" || relDir == "." {
			return ""
		}
		segs := strings.Split(relDir, "/")
		curKey, parentKey := "", ""
		for idx, seg := range segs {
			if seg == "" || seg == "." {
				continue
			}
			cleanSeg, _ := stripNotionUUID(seg)
			if curKey == "" {
				curKey = seg
			} else {
				curKey = curKey + "/" + seg
			}
			uniqueFolderKey(seenFolders, &plan.Folders, parentKey, curKey, cleanSeg, idx+1)
			parentKey = curKey
		}
		return parentKey
	}

	slices.SortFunc(entries, func(a, b zipEntry) int {
		return strings.Compare(a.relPath, b.relPath)
	})

	for _, e := range entries {
		if e.isDir {
			ensureDirs(e.relPath)
			continue
		}
		dir := path.Dir(e.relPath)
		if dir == "." {
			dir = ""
		}
		parentKey := ensureDirs(dir)
		base := path.Base(e.relPath)
		ext := strings.ToLower(path.Ext(base))
		stem := strings.TrimSuffix(base, path.Ext(base))
		cleanStem, uuid := stripNotionUUID(stem)
		decodedPath, _ := url.PathUnescape(e.relPath)

		lookups := []string{NormalizeLookupKey(e.relPath)}
		if decodedPath != "" && decodedPath != e.relPath {
			lookups = append(lookups, NormalizeLookupKey(decodedPath))
		}
		if uuid != "" {
			lookups = append(lookups, "notion-uuid:"+uuid)
		}

		switch {
		case isMarkdownExt(base):
			docName := ensureMDExt(SanitizeNodeName(cleanStem))
			lookups = append(lookups, NormalizeLookupKey(strings.TrimSuffix(e.relPath, path.Ext(e.relPath))))
			plan.Docs = append(plan.Docs, PlanDoc{
				Key:        e.relPath,
				ParentKey:  parentKey,
				Title:      cleanStem,
				Name:       docName,
				Markdown:   string(e.data),
				SourceDir:  dir,
				LookupKeys: lookups,
			})
		case isHTMLExt(base):
			title, md, err := convertHTMLDocument(e.data, cleanStem, "")
			if err != nil {
				plan.Warnings = append(plan.Warnings, fmt.Sprintf("HTML conversion warning on %s: %v", e.relPath, err))
				md = string(e.data)
			}
			cleanTitle, titleUUID := stripNotionUUID(title)
			if cleanTitle == "" {
				cleanTitle = cleanStem
			}
			if titleUUID != "" && uuid == "" {
				lookups = append(lookups, "notion-uuid:"+titleUUID)
			}
			docName := ensureMDExt(SanitizeNodeName(cleanTitle))
			plan.Docs = append(plan.Docs, PlanDoc{
				Key:        e.relPath,
				ParentKey:  parentKey,
				Title:      cleanTitle,
				Name:       docName,
				Markdown:   md,
				SourceDir:  dir,
				LookupKeys: lookups,
			})
		case ext == ".csv":
			md, err := convertCSVToMarkdownTable(cleanStem, e.data)
			if err != nil {
				plan.Warnings = append(plan.Warnings, fmt.Sprintf("CSV parse warning on %s: %v", e.relPath, err))
				// Fallback to importing raw CSV asset if malformed.
				name := SanitizeNodeName(cleanStem + ext)
				plan.Assets = append(plan.Assets, PlanAsset{
					Key:        e.relPath,
					ParentKey:  parentKey,
					Name:       name,
					MIMEType:   spaces.DefaultMIMEForName(name),
					Data:       e.data,
					LookupKeys: lookups,
				})
				continue
			}
			docName := ensureMDExt(SanitizeNodeName(cleanStem))
			plan.Docs = append(plan.Docs, PlanDoc{
				Key:        e.relPath,
				ParentKey:  parentKey,
				Title:      cleanStem,
				Name:       docName,
				Markdown:   md,
				SourceDir:  dir,
				LookupKeys: lookups,
			})
		default:
			name := SanitizeNodeName(cleanStem + path.Ext(base))
			plan.Assets = append(plan.Assets, PlanAsset{
				Key:        e.relPath,
				ParentKey:  parentKey,
				Name:       name,
				MIMEType:   spaces.DefaultMIMEForName(name),
				Data:       e.data,
				LookupKeys: lookups,
			})
		}
	}
	return plan, nil
}

func convertCSVToMarkdownTable(title string, raw []byte) (string, error) {
	// Strip UTF-8 BOM if present in Notion CSV exports.
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	r := csv.NewReader(bytes.NewReader(raw))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if strings.TrimSpace(title) != "" {
		b.WriteString("# ")
		b.WriteString(strings.TrimSpace(title))
		b.WriteString("\n\n")
	}
	if len(rows) == 0 {
		return b.String(), nil
	}
	cols := 0
	for _, row := range rows {
		if len(row) > cols {
			cols = len(row)
		}
	}
	if cols == 0 {
		return b.String(), nil
	}
	esc := func(cell string) string {
		s := strings.ReplaceAll(strings.TrimSpace(cell), "\r\n", "<br>")
		s = strings.ReplaceAll(s, "\n", "<br>")
		s = strings.ReplaceAll(s, "|", `\|`)
		return s
	}
	writeRow := func(row []string) {
		b.WriteString("|")
		for i := 0; i < cols; i++ {
			b.WriteByte(' ')
			if i < len(row) {
				b.WriteString(esc(row[i]))
			}
			b.WriteString(" |")
		}
		b.WriteByte('\n')
	}
	writeRow(rows[0])
	b.WriteString("|")
	for i := 0; i < cols; i++ {
		b.WriteString(" --- |")
	}
	b.WriteByte('\n')
	for _, row := range rows[1:] {
		writeRow(row)
	}
	return b.String(), nil
}
