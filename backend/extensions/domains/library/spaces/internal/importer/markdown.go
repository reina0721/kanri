package importer

import (
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/spaces"
)

func parseMarkdownZip(entries []zipEntry, opts Options) (*Plan, error) {
	plan := &Plan{}
	seenFolders := make(map[string]struct{})

	ensureDirs := func(relDir string) string {
		if relDir == "" || relDir == "." {
			return ""
		}
		segs := strings.Split(relDir, "/")
		curKey := ""
		parentKey := ""
		for idx, seg := range segs {
			if seg == "" || seg == "." {
				continue
			}
			if curKey == "" {
				curKey = seg
			} else {
				curKey = curKey + "/" + seg
			}
			uniqueFolderKey(seenFolders, &plan.Folders, parentKey, curKey, seg, idx+1)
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
		decodedPath, _ := url.PathUnescape(e.relPath)

		if isMarkdownExt(base) {
			name := ensureMDExt(SanitizeNodeName(base))
			title := strings.TrimSuffix(name, path.Ext(name))
			lookups := []string{
				NormalizeLookupKey(e.relPath),
				NormalizeLookupKey(strings.TrimSuffix(e.relPath, path.Ext(e.relPath))),
			}
			if decodedPath != "" && decodedPath != e.relPath {
				lookups = append(lookups, NormalizeLookupKey(decodedPath))
			}
			plan.Docs = append(plan.Docs, PlanDoc{
				Key:        e.relPath,
				ParentKey:  parentKey,
				Title:      title,
				Name:       name,
				Markdown:   string(e.data),
				SourceDir:  dir,
				LookupKeys: lookups,
			})
		} else {
			name := SanitizeNodeName(base)
			lookups := []string{NormalizeLookupKey(e.relPath)}
			if decodedPath != "" && decodedPath != e.relPath {
				lookups = append(lookups, NormalizeLookupKey(decodedPath))
			}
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
