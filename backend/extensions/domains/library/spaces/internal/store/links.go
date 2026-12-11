package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"slices"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	cfgpkg "github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/config"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

const colNodeLinks = "kb_node_links"

type nodeLinkDoc struct {
	LinkID        string `ds:"linkId"`
	SpaceID       string `ds:"spaceId"`
	SourceNodeID  string `ds:"sourceNodeId"`
	TargetSpaceID string `ds:"targetSpaceId,omitempty"`
	TargetNodeID  string `ds:"targetNodeId,omitempty"`
	LinkKind      string `ds:"linkKind"`
	RawTarget     string `ds:"rawTarget"`
	Anchor        string `ds:"anchor,omitempty"`
	DisplayText   string `ds:"displayText,omitempty"`
	Broken        bool   `ds:"broken"`
	UpdatedAt     int64  `ds:"updatedAt"`
}

type parsedLink struct {
	Kind          string
	TargetSpaceID string
	TargetNodeID  string
	RawTarget     string
	Anchor        string
	DisplayText   string
}

var wikilinkRe = regexp.MustCompile(`\[\[([^\[\]\r\n]+)\]\]`)

func isMarkdownFile(name, mimeType string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	return strings.HasSuffix(lower, ".md") || strings.HasSuffix(lower, ".markdown") || mt == "text/markdown"
}

// extractMarkdownLinks parses both standard Markdown links using goldmark's AST
// (capturing kanri-node://<spaceId>/<nodeId> and kanri-node://<nodeId>) and Obsidian-style
// wikilinks ([[Target]], [[Target|Alias]], [[Target#Heading|Alias]]).
func extractMarkdownLinks(defaultSpaceID, md string) []parsedLink {
	if strings.TrimSpace(md) == "" {
		return nil
	}
	src := []byte(md)
	doc := goldmark.New().Parser().Parse(text.NewReader(src))
	var out []parsedLink
	seen := make(map[string]struct{})

	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) { // AST walker callback never returns errors.
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *ast.Link:
			dest := strings.TrimSpace(string(node.Destination))
			if pl, ok := parseKanriNodeURI(defaultSpaceID, dest, extractInlineText(node, src)); ok {
				key := pl.Kind + "|" + pl.TargetSpaceID + "|" + pl.TargetNodeID + "|" + pl.Anchor
				if _, dup := seen[key]; !dup {
					seen[key] = struct{}{}
					out = append(out, pl)
				}
			}
		case *ast.AutoLink:
			dest := strings.TrimSpace(string(node.URL(src)))
			if pl, ok := parseKanriNodeURI(defaultSpaceID, dest, dest); ok {
				key := pl.Kind + "|" + pl.TargetSpaceID + "|" + pl.TargetNodeID + "|" + pl.Anchor
				if _, dup := seen[key]; !dup {
					seen[key] = struct{}{}
					out = append(out, pl)
				}
			}
		}
		return ast.WalkContinue, nil
	})

	// Strip fenced code blocks before scanning wikilinks so code snippets are not indexed as links.
	stripped := stripFencedCode(md)
	for _, m := range wikilinkRe.FindAllStringSubmatch(stripped, -1) {
		inner := strings.TrimSpace(m[1])
		if inner == "" {
			continue
		}
		targetPart, alias, hasAlias := strings.Cut(inner, "|")
		targetPart = strings.TrimSpace(targetPart)
		alias = strings.TrimSpace(alias)
		pageName, anchor, _ := strings.Cut(targetPart, "#")
		pageName = strings.TrimSpace(pageName)
		anchor = strings.TrimSpace(anchor)
		if pageName == "" {
			continue
		}
		display := pageName
		if hasAlias && alias != "" {
			display = alias
		}
		key := api.LinkKindWikilink + "|" + strings.ToLower(pageName) + "|" + anchor
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, parsedLink{
			Kind:        api.LinkKindWikilink,
			RawTarget:   pageName,
			Anchor:      anchor,
			DisplayText: display,
		})
	}
	return out
}

func parseKanriNodeURI(defaultSpaceID, raw, display string) (parsedLink, bool) {
	if !strings.HasPrefix(strings.ToLower(raw), "kanri-node://") {
		return parsedLink{}, false
	}
	rest := raw[len("kanri-node://"):]
	pathPart, anchor, _ := strings.Cut(rest, "#")
	pathPart = strings.Trim(strings.TrimSpace(pathPart), "/")
	if pathPart == "" {
		return parsedLink{}, false
	}
	spaceID := defaultSpaceID
	nodeID := pathPart
	if left, right, ok := strings.Cut(pathPart, "/"); ok && left != "" && right != "" {
		spaceID = left
		nodeID = right
	}
	return parsedLink{
		Kind:          api.LinkKindNodeURI,
		TargetSpaceID: spaceID,
		TargetNodeID:  nodeID,
		RawTarget:     raw,
		Anchor:        strings.TrimSpace(anchor),
		DisplayText:   strings.TrimSpace(display),
	}, true
}

func extractInlineText(n ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(child ast.Node, entering bool) (ast.WalkStatus, error) { // Pure AST traversal cannot fail.
		if entering {
			if t, ok := child.(*ast.Text); ok {
				b.Write(t.Segment.Value(src))
			}
		}
		return ast.WalkContinue, nil
	})
	return strings.TrimSpace(b.String())
}

func stripFencedCode(md string) string {
	lines := strings.Split(md, "\n")
	var b strings.Builder
	inFence := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			b.WriteByte('\n')
			continue
		}
		if !inFence {
			b.WriteString(line)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func linkStableID(spaceID, sourceNodeID, kind, targetSpaceID, targetNodeID, rawTarget, anchor string) string {
	sum := sha256.Sum256([]byte(spaceID + "|" + sourceNodeID + "|" + kind + "|" + targetSpaceID + "|" + targetNodeID + "|" + strings.ToLower(rawTarget) + "|" + anchor))
	return hex.EncodeToString(sum[:16])
}

func trimMDExt(name string) string {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".markdown") {
		return name[:len(name)-len(".markdown")]
	}
	if strings.HasSuffix(lower, ".md") {
		return name[:len(name)-len(".md")]
	}
	return name
}

// syncNodeLinks parses outgoing links from a Markdown document and updates kb_node_links.
func (s *Store) syncNodeLinks(ctx context.Context, spaceID, nodeID, name, mimeType, blobHash string, inlineText *string, now int64) {
	if s == nil {
		return
	}
	st, err := s.store()
	if err != nil {
		return
	}
	syncNodeLinksRaw(ctx, st, s.runtimeCfg, s.blobs, spaceID, nodeID, name, mimeType, blobHash, inlineText, now)
}

func syncNodeLinksRaw(ctx context.Context, st datastore.Store, runtimeCfg runtimecfg.Reader, blobs BlobStore, spaceID, nodeID, name, mimeType, blobHash string, inlineText *string, now int64) {
	if st == nil || !cfgpkg.Load(ctx, runtimeCfg).LinksEnabled {
		return
	}
	if !isMarkdownFile(name, mimeType) {
		return
	}
	var content string
	if inlineText != nil {
		content = *inlineText
	} else if blobHash != "" && blobs != nil {
		raw, _, err := blobs.ReadBounded(ctx, blobHash, defaultMaxInlineTextBytes)
		if err != nil {
			return
		}
		content = string(raw)
	}
	parsed := extractMarkdownLinks(spaceID, content)
	// Resolve wikilinks within the space and verify kanri-node targets in bounded batch queries.
	var spaceNodes []nodeDoc
	hasWiki := false
	nodeURITargets := make(map[string]struct{})
	for _, p := range parsed {
		if p.Kind == api.LinkKindWikilink {
			hasWiki = true
		} else if p.TargetNodeID != "" {
			nodeURITargets[p.TargetNodeID] = struct{}{}
		}
	}
	byNormName := make(map[string]nodeDoc)
	byStem := make(map[string]nodeDoc)
	if hasWiki {
		if rows, qErr := datastore.FindAll[nodeDoc](ctx, st.Collection(colNodes),
			datastore.And(datastore.Eq("spaceId", spaceID), datastore.Exists("deletedAt", false)),
			datastore.WithProjection("nodeId", "spaceId", "name", "normalizedName", "kind"),
			datastore.WithLimit(5000),
		); qErr == nil {
			spaceNodes = rows
			for _, row := range spaceNodes {
				byNormName[strings.ToLower(row.Name)] = row
				byStem[strings.ToLower(trimMDExt(row.Name))] = row
			}
		}
	}
	existingTargets := make(map[string]nodeDoc)
	if len(nodeURITargets) > 0 {
		ids := make([]string, 0, len(nodeURITargets))
		for id := range nodeURITargets {
			ids = append(ids, id)
		}
		if rows, qErr := datastore.FindAll[nodeDoc](ctx, st.Collection(colNodes),
			datastore.And(datastore.In("nodeId", ids...), datastore.Exists("deletedAt", false)),
			datastore.WithProjection("nodeId", "spaceId", "name"),
		); qErr == nil {
			for _, row := range rows {
				existingTargets[row.NodeID] = row
			}
		}
	}

	docs := make([]nodeLinkDoc, 0, len(parsed))
	for _, p := range parsed {
		tSpace := p.TargetSpaceID
		tNode := p.TargetNodeID
		broken := false
		if p.Kind == api.LinkKindWikilink {
			low := strings.ToLower(p.RawTarget)
			if match, ok := byNormName[low]; ok {
				tSpace = match.SpaceID
				tNode = match.NodeID
			} else if match, ok := byStem[strings.ToLower(trimMDExt(p.RawTarget))]; ok {
				tSpace = match.SpaceID
				tNode = match.NodeID
			} else {
				tSpace = spaceID
				broken = true
			}
		} else {
			if match, ok := existingTargets[tNode]; ok {
				tSpace = match.SpaceID
			} else {
				broken = true
			}
		}
		docs = append(docs, nodeLinkDoc{
			LinkID:        linkStableID(spaceID, nodeID, p.Kind, tSpace, tNode, p.RawTarget, p.Anchor),
			SpaceID:       spaceID,
			SourceNodeID:  nodeID,
			TargetSpaceID: tSpace,
			TargetNodeID:  tNode,
			LinkKind:      p.Kind,
			RawTarget:     p.RawTarget,
			Anchor:        p.Anchor,
			DisplayText:   p.DisplayText,
			Broken:        broken,
			UpdatedAt:     now,
		})
	}
	linksCol := st.Collection(colNodeLinks)
	_, _ = linksCol.DeleteMany(ctx, datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("sourceNodeId", nodeID))) // Best-effort graph refresh; source node commit already succeeded.
	// rtt-guard:bounded per-document markdown link edge refresh bounded by parsed links in one file
	for _, d := range docs {
		_ = linksCol.Insert(ctx, d) // Best-effort graph edge insertion; unique linkId deduplicates races.
	}
}

func (s *Store) cleanupNodeLinks(ctx context.Context, spaceID string, nodeIDs []string) {
	if s == nil || len(nodeIDs) == 0 {
		return
	}
	st, err := s.store()
	if err != nil {
		return
	}
	linksCol := st.Collection(colNodeLinks)
	_, _ = linksCol.DeleteMany(ctx, datastore.And(datastore.Eq("spaceId", spaceID), datastore.In("sourceNodeId", nodeIDs...))) // Best-effort outgoing edge cleanup on delete/purge.
	_, _ = linksCol.UpdateMany(ctx,
		datastore.And(datastore.Eq("targetSpaceId", spaceID), datastore.In("targetNodeId", nodeIDs...)),
		datastore.NewUpdate().Set("broken", true),
	) // Best-effort mark incoming links broken when target is removed.
}

// rewriteIncomingWikilinks updates [[OldTitle]] references in referencing Markdown documents
// when a linked document is renamed and linksAutoRewriteOnRename is enabled.
func (s *Store) rewriteIncomingWikilinks(ctx context.Context, spaceID, targetNodeID, oldName, newName string, actor api.Actor, now int64) {
	if s == nil || oldName == newName {
		return
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if !cfg.LinksEnabled || !cfg.LinksAutoRewriteOnRename {
		return
	}
	st, err := s.store()
	if err != nil {
		return
	}
	incoming, err := datastore.FindAll[nodeLinkDoc](ctx, st.Collection(colNodeLinks),
		datastore.And(
			datastore.Eq("targetSpaceId", spaceID),
			datastore.Eq("targetNodeId", targetNodeID),
			datastore.Eq("linkKind", api.LinkKindWikilink),
		),
		datastore.WithLimit(100),
	)
	if err != nil || len(incoming) == 0 {
		return
	}
	oldStem := trimMDExt(oldName)
	newStem := trimMDExt(newName)
	visited := make(map[string]struct{}, len(incoming))
	for _, edge := range incoming {
		key := edge.SpaceID + ":" + edge.SourceNodeID
		if _, done := visited[key]; done || edge.SourceNodeID == targetNodeID {
			continue
		}
		visited[key] = struct{}{}
		srcDoc, lErr := s.loadActiveNode(ctx, edge.SpaceID, edge.SourceNodeID)
		if lErr != nil || srcDoc.Kind != api.NodeKindFile || !isMarkdownFile(srcDoc.Name, srcDoc.MIMEType) {
			continue
		}
		raw, _, rErr := s.blobs.ReadBounded(ctx, srcDoc.BlobHash, defaultMaxInlineTextBytes)
		if rErr != nil {
			continue
		}
		updatedText, changed := replaceWikilinkTarget(string(raw), oldName, oldStem, newName, newStem)
		if !changed {
			continue
		}
		blobInfo, pErr := s.blobs.PutBytes(ctx, []byte(updatedText), srcDoc.MIMEType, actor.AccountID, now)
		if pErr != nil {
			continue
		}
		_, cErr := s.CommitFileVersion(ctx, api.CommitFileInput{
			SpaceID:        srcDoc.SpaceID,
			NodeID:         srcDoc.NodeID,
			BaseVersionNo:  srcDoc.CurrentVersionNo,
			BlobHash:       blobInfo.SHA256,
			MIMEType:       srcDoc.MIMEType,
			ChangeNote:     "Auto-update link: " + oldName + " -> " + newName,
			Source:         api.SourceWebOrganize,
			ActorAccountID: actor.AccountID,
			Now:            now,
		})
		if cErr == nil {
			s.syncNodeLinks(ctx, srcDoc.SpaceID, srcDoc.NodeID, srcDoc.Name, srcDoc.MIMEType, blobInfo.SHA256, &updatedText, now)
		}
	}
}

func replaceWikilinkTarget(md, oldName, oldStem, newName, newStem string) (string, bool) {
	changed := false
	replaced := wikilinkRe.ReplaceAllStringFunc(md, func(match string) string {
		inner := match[2 : len(match)-2]
		targetPart, alias, hasAlias := strings.Cut(inner, "|")
		pageName, anchor, hasAnchor := strings.Cut(strings.TrimSpace(targetPart), "#")
		trimmedPage := strings.TrimSpace(pageName)
		var nextTarget string
		switch {
		case strings.EqualFold(trimmedPage, oldName):
			nextTarget = newName
		case strings.EqualFold(trimmedPage, oldStem):
			nextTarget = newStem
		default:
			return match
		}
		changed = true
		var b strings.Builder
		b.WriteString("[[")
		b.WriteString(nextTarget)
		if hasAnchor {
			b.WriteByte('#')
			b.WriteString(anchor)
		}
		if hasAlias {
			b.WriteByte('|')
			b.WriteString(alias)
		}
		b.WriteString("]]")
		return b.String()
	})
	return replaced, changed
}

// ListBacklinks returns all active documents linking to (spaceID, nodeID), strictly filtered
// by caller's live ACL (capBrowse) so private source documents can never be probed.
func (s *Store) ListBacklinks(ctx context.Context, spaceID, nodeID string, actor api.Actor) ([]api.NodeLink, error) {
	if !actor.ScopeAllowed("spaces:read") {
		return nil, api.ErrForbidden
	}
	targetDoc, err := s.loadActiveNode(ctx, spaceID, nodeID)
	if err != nil {
		return nil, err
	}
	if _, err := s.requireVisibleAndCap(ctx, spaceID, targetDoc.NodeID, targetDoc.AncestorIDs, actor, capBrowse); err != nil {
		return nil, err
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	edges, err := datastore.FindAll[nodeLinkDoc](ctx, st.Collection(colNodeLinks),
		datastore.And(datastore.Eq("targetSpaceId", spaceID), datastore.Eq("targetNodeId", nodeID)),
		datastore.WithLimit(200),
	)
	if err != nil {
		return nil, err
	}
	if len(edges) == 0 {
		return []api.NodeLink{}, nil
	}
	srcIDs := make([]string, 0, len(edges))
	for _, e := range edges {
		if !slices.Contains(srcIDs, e.SourceNodeID) {
			srcIDs = append(srcIDs, e.SourceNodeID)
		}
	}
	srcDocs, err := datastore.FindAll[nodeDoc](ctx, st.Collection(colNodes),
		datastore.And(datastore.In("nodeId", srcIDs...), datastore.Exists("deletedAt", false)),
		datastore.WithPrimaryRead(),
	)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]nodeDoc, len(srcDocs))
	bySpace := make(map[string][]nodeDoc)
	for _, d := range srcDocs {
		byID[d.NodeID] = d
		bySpace[d.SpaceID] = append(bySpace[d.SpaceID], d)
	}
	decisions := make(map[string]ACLDecision, len(srcDocs))
	paths := make(map[string]string, len(srcDocs))
	lookup := NewNodeLookup(s.handle)
	for sid, list := range bySpace {
		targets := make([]ACLNodeTarget, 0, len(list))
		details := make([]api.NodeDetail, 0, len(list))
		for _, d := range list {
			targets = append(targets, ACLNodeTarget{NodeID: d.NodeID, AncestorIDs: d.AncestorIDs})
			details = append(details, toNodeDetail(d))
		}
		m, eErr := s.acl.EvaluateBatch(ctx, sid, actor.AccountID, actor.SuperAdmin, targets)
		if eErr != nil {
			continue
		}
		for k, v := range m {
			decisions[k] = v
		}
		if pMap, pErr := lookup.ResolveNodePaths(ctx, sid, details); pErr == nil {
			for k, v := range pMap {
				paths[k] = v
			}
		}
	}
	out := make([]api.NodeLink, 0, len(edges))
	for _, e := range edges {
		src, ok := byID[e.SourceNodeID]
		if !ok {
			continue
		}
		if !hasCap(decisions[src.NodeID], capBrowse) {
			continue
		}
		out = append(out, api.NodeLink{
			LinkID:         e.LinkID,
			SpaceID:        e.SpaceID,
			SourceNodeID:   e.SourceNodeID,
			SourceNodeName: src.Name,
			SourcePath:     paths[src.NodeID],
			TargetSpaceID:  e.TargetSpaceID,
			TargetNodeID:   e.TargetNodeID,
			TargetNodeName: targetDoc.Name,
			LinkKind:       e.LinkKind,
			RawTarget:      e.RawTarget,
			Anchor:         e.Anchor,
			DisplayText:    e.DisplayText,
			Broken:         e.Broken,
			UpdatedAt:      e.UpdatedAt,
		})
	}
	return out, nil
}

// ListOutgoingLinks returns parsed outgoing links for a visible document.
func (s *Store) ListOutgoingLinks(ctx context.Context, spaceID, nodeID string, actor api.Actor) ([]api.NodeLink, error) {
	if !actor.ScopeAllowed("spaces:read") {
		return nil, api.ErrForbidden
	}
	srcDoc, err := s.loadActiveNode(ctx, spaceID, nodeID)
	if err != nil {
		return nil, err
	}
	if _, err := s.requireVisibleAndCap(ctx, spaceID, srcDoc.NodeID, srcDoc.AncestorIDs, actor, capBrowse); err != nil {
		return nil, err
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	edges, err := datastore.FindAll[nodeLinkDoc](ctx, st.Collection(colNodeLinks),
		datastore.And(datastore.Eq("spaceId", spaceID), datastore.Eq("sourceNodeId", nodeID)),
		datastore.WithLimit(200),
	)
	if err != nil {
		return nil, err
	}
	targetIDs := make([]string, 0, len(edges))
	for _, e := range edges {
		if e.TargetNodeID != "" && !slices.Contains(targetIDs, e.TargetNodeID) {
			targetIDs = append(targetIDs, e.TargetNodeID)
		}
	}
	targetNames := make(map[string]string)
	if len(targetIDs) > 0 {
		if tDocs, qErr := datastore.FindAll[nodeDoc](ctx, st.Collection(colNodes),
			datastore.And(datastore.In("nodeId", targetIDs...), datastore.Exists("deletedAt", false)),
			datastore.WithProjection("nodeId", "name"),
		); qErr == nil {
			for _, td := range tDocs {
				targetNames[td.NodeID] = td.Name
			}
		}
	}
	out := make([]api.NodeLink, 0, len(edges))
	for _, e := range edges {
		out = append(out, api.NodeLink{
			LinkID:         e.LinkID,
			SpaceID:        e.SpaceID,
			SourceNodeID:   e.SourceNodeID,
			SourceNodeName: srcDoc.Name,
			TargetSpaceID:  e.TargetSpaceID,
			TargetNodeID:   e.TargetNodeID,
			TargetNodeName: targetNames[e.TargetNodeID],
			LinkKind:       e.LinkKind,
			RawTarget:      e.RawTarget,
			Anchor:         e.Anchor,
			DisplayText:    e.DisplayText,
			Broken:         e.Broken || (e.TargetNodeID != "" && targetNames[e.TargetNodeID] == ""),
			UpdatedAt:      e.UpdatedAt,
		})
	}
	return out, nil
}

// SuggestLinkTargets powers lightweight cross-directory / cross-space [[ and kanri-node:// autocomplete.
func (s *Store) SuggestLinkTargets(ctx context.Context, query, currentSpaceID string, actor api.Actor, limit int) ([]api.LinkSuggestion, error) {
	if !actor.ScopeAllowed("spaces:read") {
		return nil, api.ErrForbidden
	}
	cfg := cfgpkg.Load(ctx, s.runtimeCfg)
	if limit <= 0 || limit > cfg.LinksMaxSuggest {
		limit = cfg.LinksMaxSuggest
	}
	st, err := s.store()
	if err != nil {
		return nil, err
	}
	var allowedSpaces []string
	if !actor.SuperAdmin {
		ids, aErr := s.acl.AccessibleSpaceIDs(ctx, actor.AccountID)
		if aErr != nil {
			return nil, aErr
		}
		if len(ids) == 0 {
			return []api.LinkSuggestion{}, nil
		}
		allowedSpaces = ids
	}
	// Resolve active spaces and names.
	spConds := []datastore.Filter{datastore.Exists("archivedAt", false)}
	if len(allowedSpaces) > 0 {
		spConds = append(spConds, datastore.In("spaceId", allowedSpaces...))
	}
	spRows, err := datastore.FindAll[spaceDoc](ctx, st.Collection(colSpaces), datastore.And(spConds...),
		datastore.WithProjection("spaceId", "name"),
		datastore.WithLimit(200),
	)
	if err != nil {
		return nil, err
	}
	spaceNames := make(map[string]string, len(spRows))
	activeSpaceIDs := make([]string, 0, len(spRows))
	for _, sp := range spRows {
		spaceNames[sp.SpaceID] = sp.Name
		activeSpaceIDs = append(activeSpaceIDs, sp.SpaceID)
	}
	if len(activeSpaceIDs) == 0 {
		return []api.LinkSuggestion{}, nil
	}

	conds := []datastore.Filter{
		datastore.In("spaceId", activeSpaceIDs...),
		datastore.Eq("kind", api.NodeKindFile),
		datastore.Exists("deletedAt", false),
	}
	if kw := strings.TrimSpace(query); kw != "" {
		conds = append(conds, datastore.ContainsFold("name", kw))
	}
	rows, err := datastore.FindAll[nodeDoc](ctx, st.Collection(colNodes), datastore.And(conds...),
		datastore.WithSort(datastore.Desc("updatedAt")),
		datastore.WithLimit(int64(limit*3)),
	)
	if err != nil {
		return nil, err
	}
	bySpace := make(map[string][]nodeDoc)
	for _, d := range rows {
		bySpace[d.SpaceID] = append(bySpace[d.SpaceID], d)
	}
	decisions := make(map[string]ACLDecision, len(rows))
	paths := make(map[string]string, len(rows))
	lookup := NewNodeLookup(s.handle)
	for sid, list := range bySpace {
		targets := make([]ACLNodeTarget, 0, len(list))
		details := make([]api.NodeDetail, 0, len(list))
		for _, d := range list {
			targets = append(targets, ACLNodeTarget{NodeID: d.NodeID, AncestorIDs: d.AncestorIDs})
			details = append(details, toNodeDetail(d))
		}
		if m, eErr := s.acl.EvaluateBatch(ctx, sid, actor.AccountID, actor.SuperAdmin, targets); eErr == nil {
			for k, v := range m {
				decisions[k] = v
			}
		}
		if pMap, pErr := lookup.ResolveNodePaths(ctx, sid, details); pErr == nil {
			for k, v := range pMap {
				paths[k] = v
			}
		}
	}
	// Prioritize matches inside currentSpaceID first, then other accessible spaces.
	curSpaceID := strings.TrimSpace(currentSpaceID)
	var sameSpace, otherSpace []api.LinkSuggestion
	for _, d := range rows {
		if !hasCap(decisions[d.NodeID], capBrowse) {
			continue
		}
		item := api.LinkSuggestion{
			SpaceID:   d.SpaceID,
			SpaceName: spaceNames[d.SpaceID],
			NodeID:    d.NodeID,
			Name:      d.Name,
			Path:      paths[d.NodeID],
			Kind:      d.Kind,
			MIMEType:  d.MIMEType,
		}
		if curSpaceID != "" && d.SpaceID == curSpaceID {
			sameSpace = append(sameSpace, item)
		} else {
			otherSpace = append(otherSpace, item)
		}
	}
	out := append(sameSpace, otherSpace...)
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
