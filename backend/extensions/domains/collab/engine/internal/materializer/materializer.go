// Package materializer provides bidirectional authoritative conversion between
// persisted Kanri document bytes (Markdown, Excalidraw Canvas JSON, Univer Sheet JSON,
// plain code text) and multimodal Yjs CRDT documents backed by reearth/ygo.
package materializer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/reearth/ygo/crdt"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"

	"github.com/reina0721/kanri/backend/extensions/domains/collab/engine/api"
)

const (
	FieldBlocks      = "blocks"
	FieldPageMeta    = "pageMeta"
	FieldAnnotations = "annotations"
	FieldCanvas      = "canvas"
	FieldSheets      = "sheets"
	FieldCodeMirror  = "codemirror"
)

var mdParser = goldmark.New(
	goldmark.WithExtensions(
		extension.GFM,
		extension.TaskList,
		extension.Strikethrough,
		extension.Table,
	),
)

// blobHashPattern matches lowercase/uppercase 64-hex SHA-256 hashes preceded by known Kanri
// asset or JSON keys so embedded doc/canvas/sheet CAS attachments remain GC-pinned.
var blobHashPattern = regexp.MustCompile(`(?i)(?:kanri-blob://|/storage/(?:blobs|objects|preview|download)/|"(?:blobHash|sha256|fileId|assetHash)"\s*:\s*")([a-f0-9]{64})`)

// InferModality classifies a Kanri node into its canonical collaboration modality.
func InferModality(name, previewKind, mimeType, requested string) string {
	switch strings.ToLower(strings.TrimSpace(requested)) {
	case api.ModalityPage, api.ModalityCanvas, api.ModalitySheet, api.ModalityCode:
		return strings.ToLower(strings.TrimSpace(requested))
	case FieldCodeMirror:
		return api.ModalityCode
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(name)))
	switch ext {
	case ".kboard", ".excalidraw":
		return api.ModalityCanvas
	case ".ksheet":
		return api.ModalitySheet
	case ".md", ".markdown", ".mdx", ".kdoc":
		return api.ModalityPage
	}
	switch strings.ToLower(strings.TrimSpace(previewKind)) {
	case "board", "canvas", "whiteboard":
		return api.ModalityCanvas
	case "sheet":
		return api.ModalitySheet
	case "markdown":
		return api.ModalityPage
	}
	if strings.Contains(strings.ToLower(mimeType), "markdown") {
		return api.ModalityPage
	}
	return api.ModalityCode
}

// PrimaryFieldForModality returns the primary Yjs root field name for a modality.
func PrimaryFieldForModality(modality string) string {
	switch modality {
	case api.ModalityPage:
		return FieldBlocks
	case api.ModalityCanvas:
		return FieldCanvas
	case api.ModalitySheet:
		return FieldSheets
	default:
		return FieldCodeMirror
	}
}

// SplitFrontmatter separates an optional leading YAML frontmatter block (`---\n...\n---\n`)
// from the Markdown body so frontmatter metadata round-trips losslessly inside Y.Map("pageMeta").
func SplitFrontmatter(raw string) (head, body string) {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	if !strings.HasPrefix(normalized, "---\n") {
		return "", normalized
	}
	rest := normalized[4:]
	idx := strings.Index(rest, "\n---\n")
	if idx >= 0 {
		end := 4 + idx + 5
		return normalized[:end], normalized[end:]
	}
	if strings.HasSuffix(rest, "\n---") {
		return normalized, ""
	}
	return "", normalized
}

// SeedDocFromBytes populates an empty crdt.Doc from canonical persisted node bytes.
func SeedDocFromBytes(doc *crdt.Doc, modality string, raw []byte) {
	if doc == nil {
		return
	}
	switch modality {
	case api.ModalityPage:
		seedPageFromMarkdown(doc, string(raw))
	case api.ModalityCanvas:
		seedMapFromJSON(doc, FieldCanvas, raw)
	case api.ModalitySheet:
		seedMapFromJSON(doc, FieldSheets, raw)
	default:
		textStr := string(raw)
		if textStr != "" && utf8.ValidString(textStr) {
			txt := doc.GetText(FieldCodeMirror)
			doc.Transact(func(txn *crdt.Transaction) {
				if txt.Len() == 0 {
					txt.Insert(txn, 0, textStr, nil)
				}
			}, "server-seed")
		}
	}
}

// HydrateModalityFromLegacy populates Y.XmlFragment("blocks") and Y.Map("pageMeta")
// when a persisted page document only holds legacy Y.Text("codemirror") content,
// ensuring mode-aware Cloud Docs clients receive structured blocks over SyncStep2.
func HydrateModalityFromLegacy(doc *crdt.Doc, modality string) bool {
	if doc == nil || modality != api.ModalityPage {
		return false
	}
	if doc.GetXmlFragment(FieldBlocks).Len() > 0 {
		return false
	}
	legacy := doc.GetText(FieldCodeMirror).ToString()
	if strings.TrimSpace(legacy) == "" {
		return false
	}
	seedPageFromMarkdown(doc, legacy)
	return doc.GetXmlFragment(FieldBlocks).Len() > 0
}

// ReconcileExternalBytes updates an existing crdt.Doc when an authoritative non-collab write
// (REST API, version restore, or kanri-desktop sync) produces a newer persisted version.
func ReconcileExternalBytes(doc *crdt.Doc, modality string, raw []byte) {
	if doc == nil {
		return
	}
	switch modality {
	case api.ModalityPage:
		head, body := SplitFrontmatter(string(raw))
		meta := doc.GetMap(FieldPageMeta)
		frag := doc.GetXmlFragment(FieldBlocks)
		doc.Transact(func(txn *crdt.Transaction) {
			if head != "" {
				meta.Set(txn, "frontmatter", head)
			} else {
				meta.Delete(txn, "frontmatter")
			}
			if n := frag.Len(); n > 0 {
				frag.Delete(txn, 0, n)
			}
			appendMarkdownBlocks(txn, frag, []byte(body))
		}, "external-reconcile")
	case api.ModalityCanvas:
		reconcileMapFromJSON(doc, FieldCanvas, raw)
	case api.ModalitySheet:
		reconcileMapFromJSON(doc, FieldSheets, raw)
	default:
		textStr := string(raw)
		if !utf8.ValidString(textStr) {
			return
		}
		txt := doc.GetText(FieldCodeMirror)
		doc.Transact(func(txn *crdt.Transaction) {
			if n := txt.Len(); n > 0 {
				txt.Delete(txn, 0, n)
			}
			if textStr != "" {
				txt.Insert(txn, 0, textStr, nil)
			}
		}, "external-reconcile")
	}
}

// MaterializeBytes deterministically serializes the server's authoritative crdt.Doc
// into persisted bytes + MIME type ready for immutable CAS NodeVersion storage.
func MaterializeBytes(doc *crdt.Doc, modality string) ([]byte, string) {
	if doc == nil {
		return nil, "text/plain; charset=utf-8"
	}
	switch modality {
	case api.ModalityPage:
		md := MaterializeMarkdown(doc)
		return []byte(md), "text/markdown; charset=utf-8"
	case api.ModalityCanvas:
		return materializeMapJSON(doc, FieldCanvas, `{"format":"kanri.board.v1","elements":{}}`), "application/json"
	case api.ModalitySheet:
		return materializeMapJSON(doc, FieldSheets, `{"format":"kanri.sheet.v2","workbook":{}}`), "application/json"
	default:
		txt := doc.GetText(FieldCodeMirror).ToString()
		return []byte(txt), "text/plain; charset=utf-8"
	}
}

// ExtractBlobHashes extracts unique lowercase 64-hex CAS SHA-256 hashes referenced inside
// serialized document/canvas/sheet content for two-phase orphan GC protection.
func ExtractBlobHashes(content []byte) []string {
	if len(content) == 0 {
		return nil
	}
	matches := blobHashPattern.FindAllSubmatch(content, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		h := strings.ToLower(string(m[1]))
		if len(h) != 64 {
			continue
		}
		if _, dup := seen[h]; dup {
			continue
		}
		seen[h] = struct{}{}
		out = append(out, h)
	}
	sort.Strings(out)
	return out
}

// UpdateTaskCheckboxInDoc mutates a matching taskItem node inside Y.XmlFragment("blocks")
// when a user checks or unchecks a linked task from /tasks.
func UpdateTaskCheckboxInDoc(doc *crdt.Doc, blockRef string, checked bool) bool {
	if doc == nil || strings.TrimSpace(blockRef) == "" {
		return false
	}
	ref := strings.TrimSpace(blockRef)
	frag := doc.GetXmlFragment(FieldBlocks)
	updated := false
	doc.Transact(func(txn *crdt.Transaction) {
		idx := 0
		var walk func(f *crdt.YXmlFragment)
		walk = func(f *crdt.YXmlFragment) {
			for _, child := range f.Children() {
				el, ok := child.(*crdt.YXmlElement)
				if !ok {
					continue
				}
				if el.NodeName == "taskItem" {
					idx++
					idAttr, _ := el.GetAttribute("blockId")
					taskAttr, _ := el.GetAttribute("taskId")
					if idAttr == ref || taskAttr == ref || fmt.Sprintf("task:%d", idx) == ref {
						el.SetAttributeValue(txn, "checked", checked)
						updated = true
						return
					}
				}
				walk(&el.YXmlFragment)
				if updated {
					return
				}
			}
		}
		walk(frag)
	}, "tasks-sync")
	return updated
}

// ── Seeding Helpers ───────────────────────────────────────────────────────────

func seedMapFromJSON(doc *crdt.Doc, field string, raw []byte) {
	m := doc.GetMap(field)
	if len(m.Keys()) > 0 || len(bytes.TrimSpace(raw)) == 0 {
		return
	}
	reconcileMapFromJSON(doc, field, raw)
}

func reconcileMapFromJSON(doc *crdt.Doc, field string, raw []byte) {
	m := doc.GetMap(field)
	trimmed := bytes.TrimSpace(raw)
	var parsed map[string]any
	if len(trimmed) > 0 && json.Unmarshal(trimmed, &parsed) == nil && parsed != nil {
		doc.Transact(func(txn *crdt.Transaction) {
			for _, k := range m.Keys() {
				if _, keep := parsed[k]; !keep {
					m.Delete(txn, k)
				}
			}
			for k, v := range parsed {
				if b, err := json.Marshal(v); err == nil {
					m.Set(txn, k, string(b))
				}
			}
		}, "server-seed")
		return
	}
	if len(trimmed) > 0 && utf8.Valid(trimmed) {
		doc.Transact(func(txn *crdt.Transaction) {
			m.Set(txn, "raw", string(trimmed))
		}, "server-seed")
	}
}

func materializeMapJSON(doc *crdt.Doc, field, fallback string) []byte {
	m := doc.GetMap(field)
	keys := m.Keys()
	if len(keys) == 0 {
		return []byte(fallback)
	}
	sort.Strings(keys)
	out := make(map[string]json.RawMessage, len(keys))
	for _, k := range keys {
		val, ok := m.Get(k)
		if !ok || val == nil {
			continue
		}
		if s, isStr := val.(string); isStr {
			trimmed := strings.TrimSpace(s)
			if json.Valid([]byte(trimmed)) {
				out[k] = json.RawMessage(trimmed)
				continue
			}
		}
		if b, err := json.Marshal(val); err == nil {
			out[k] = json.RawMessage(b)
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return []byte(fallback)
	}
	return b
}

func seedPageFromMarkdown(doc *crdt.Doc, raw string) {
	frag := doc.GetXmlFragment(FieldBlocks)
	if frag.Len() > 0 {
		return
	}
	head, body := SplitFrontmatter(raw)
	meta := doc.GetMap(FieldPageMeta)
	doc.Transact(func(txn *crdt.Transaction) {
		if head != "" {
			meta.Set(txn, "frontmatter", head)
		}
		if strings.TrimSpace(body) != "" {
			appendMarkdownBlocks(txn, frag, []byte(body))
		}
	}, "server-seed")
}

func appendMarkdownBlocks(txn *crdt.Transaction, frag *crdt.YXmlFragment, src []byte) {
	if len(bytes.TrimSpace(src)) == 0 {
		p := crdt.NewYXmlElement("paragraph")
		frag.InsertElement(txn, frag.Len(), p)
		return
	}
	root := mdParser.Parser().Parse(text.NewReader(src))
	for n := root.FirstChild(); n != nil; n = n.NextSibling() {
		if elem := buildBlockElement(txn, n, src); elem != nil {
			frag.InsertElement(txn, frag.Len(), elem)
		}
	}
	if frag.Len() == 0 {
		p := crdt.NewYXmlElement("paragraph")
		frag.InsertElement(txn, 0, p)
	}
}

func buildBlockElement(txn *crdt.Transaction, node ast.Node, src []byte) *crdt.YXmlElement {
	switch n := node.(type) {
	case *ast.Heading:
		el := crdt.NewYXmlElement("heading")
		el.SetAttributeValue(txn, "level", n.Level)
		txt := crdt.NewYXmlText()
		offset := 0
		appendInlineRuns(txn, txt, &offset, n, src, nil)
		if offset > 0 {
			el.InsertText(txn, 0, txt)
		}
		return el
	case *ast.Paragraph, *ast.TextBlock:
		el := crdt.NewYXmlElement("paragraph")
		txt := crdt.NewYXmlText()
		offset := 0
		appendInlineRuns(txn, txt, &offset, node, src, nil)
		if offset > 0 {
			el.InsertText(txn, 0, txt)
		}
		return el
	case *ast.Blockquote:
		el := crdt.NewYXmlElement("blockquote")
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			if child := buildBlockElement(txn, c, src); child != nil {
				el.InsertElement(txn, el.Len(), child)
			}
		}
		return el
	case *ast.FencedCodeBlock:
		el := crdt.NewYXmlElement("codeBlock")
		lang := strings.TrimSpace(string(n.Language(src)))
		if lang != "" {
			el.SetAttribute(txn, "language", lang)
		}
		var buf strings.Builder
		lines := n.Lines()
		for i := 0; i < lines.Len(); i++ {
			seg := lines.At(i)
			buf.Write(seg.Value(src))
		}
		codeText := strings.TrimSuffix(buf.String(), "\n")
		if codeText != "" {
			txt := crdt.NewYXmlText()
			txt.Insert(txn, 0, codeText, nil)
			el.InsertText(txn, 0, txt)
		}
		return el
	case *ast.CodeBlock:
		el := crdt.NewYXmlElement("codeBlock")
		var buf strings.Builder
		lines := n.Lines()
		for i := 0; i < lines.Len(); i++ {
			seg := lines.At(i)
			buf.Write(seg.Value(src))
		}
		codeText := strings.TrimSuffix(buf.String(), "\n")
		if codeText != "" {
			txt := crdt.NewYXmlText()
			txt.Insert(txn, 0, codeText, nil)
			el.InsertText(txn, 0, txt)
		}
		return el
	case *ast.ThematicBreak:
		return crdt.NewYXmlElement("horizontalRule")
	case *ast.List:
		isTaskList := listContainsTaskItem(n)
		tag := "bulletList"
		if isTaskList {
			tag = "taskList"
		} else if n.IsOrdered() {
			tag = "orderedList"
		}
		el := crdt.NewYXmlElement(tag)
		if n.IsOrdered() && !isTaskList && n.Start > 1 {
			el.SetAttributeValue(txn, "start", n.Start)
		}
		for item := n.FirstChild(); item != nil; item = item.NextSibling() {
			if li, ok := item.(*ast.ListItem); ok {
				itemEl := buildListItem(txn, li, src, isTaskList)
				el.InsertElement(txn, el.Len(), itemEl)
			}
		}
		return el
	case *east.Table:
		tbl := crdt.NewYXmlElement("table")
		for row := n.FirstChild(); row != nil; row = row.NextSibling() {
			rowEl := crdt.NewYXmlElement("tableRow")
			isHeader := row.Kind() == east.KindTableHeader
			for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
				cellTag := "tableCell"
				if isHeader {
					cellTag = "tableHeader"
				}
				cellEl := crdt.NewYXmlElement(cellTag)
				p := crdt.NewYXmlElement("paragraph")
				txt := crdt.NewYXmlText()
				offset := 0
				appendInlineRuns(txn, txt, &offset, cell, src, nil)
				if offset > 0 {
					p.InsertText(txn, 0, txt)
				}
				cellEl.InsertElement(txn, 0, p)
				rowEl.InsertElement(txn, rowEl.Len(), cellEl)
			}
			tbl.InsertElement(txn, tbl.Len(), rowEl)
		}
		return tbl
	default:
		rawText := strings.TrimSpace(extractPlainText(node, src))
		if rawText == "" {
			return nil
		}
		el := crdt.NewYXmlElement("paragraph")
		txt := crdt.NewYXmlText()
		txt.Insert(txn, 0, rawText, nil)
		el.InsertText(txn, 0, txt)
		return el
	}
}

func listContainsTaskItem(list *ast.List) bool {
	for li := list.FirstChild(); li != nil; li = li.NextSibling() {
		if fc := li.FirstChild(); fc != nil {
			if cb, ok := fc.FirstChild().(*east.TaskCheckBox); ok && cb != nil {
				return true
			}
		}
	}
	return false
}

func buildListItem(txn *crdt.Transaction, li *ast.ListItem, src []byte, isTaskList bool) *crdt.YXmlElement {
	tag := "listItem"
	checked := false
	if isTaskList {
		tag = "taskItem"
		if fc := li.FirstChild(); fc != nil {
			if cb, ok := fc.FirstChild().(*east.TaskCheckBox); ok {
				checked = cb.IsChecked
			}
		}
	}
	el := crdt.NewYXmlElement(tag)
	if isTaskList {
		el.SetAttributeValue(txn, "checked", checked)
	}
	for c := li.FirstChild(); c != nil; c = c.NextSibling() {
		if child := buildBlockElement(txn, c, src); child != nil {
			el.InsertElement(txn, el.Len(), child)
		}
	}
	if el.Len() == 0 {
		el.InsertElement(txn, 0, crdt.NewYXmlElement("paragraph"))
	}
	return el
}

func cloneMarks(m crdt.Attributes) crdt.Attributes {
	if len(m) == 0 {
		return crdt.Attributes{}
	}
	cp := make(crdt.Attributes, len(m))
	for k, v := range m {
		cp[k] = v
	}
	return cp
}

func appendInlineRuns(txn *crdt.Transaction, txt *crdt.YXmlText, offset *int, parent ast.Node, src []byte, marks crdt.Attributes) {
	insertSeg := func(s string, m crdt.Attributes) {
		if s == "" {
			return
		}
		// Explicitly pass non-nil Attributes (with nil for unset known marks) so YText
		// closes preceding formatting spans instead of inheriting left-neighbor marks.
		explicit := crdt.Attributes{
			"bold":   nil,
			"italic": nil,
			"strike": nil,
			"code":   nil,
			"link":   nil,
		}
		for k, v := range m {
			explicit[k] = v
		}
		txt.Insert(txn, *offset, s, explicit)
		*offset += utf8.RuneCountInString(s)
	}
	for c := parent.FirstChild(); c != nil; c = c.NextSibling() {
		switch n := c.(type) {
		case *east.TaskCheckBox:
			continue
		case *ast.Text:
			seg := string(n.Segment.Value(src))
			insertSeg(seg, marks)
			if n.HardLineBreak() {
				insertSeg("\n", marks)
			} else if n.SoftLineBreak() {
				insertSeg(" ", marks)
			}
		case *ast.String:
			if len(n.Value) > 0 {
				insertSeg(string(n.Value), marks)
			}
		case *ast.CodeSpan:
			next := cloneMarks(marks)
			next["code"] = map[string]any{}
			insertSeg(extractPlainText(n, src), next)
		case *ast.Emphasis:
			next := cloneMarks(marks)
			if n.Level == 2 {
				next["bold"] = map[string]any{}
			} else {
				next["italic"] = map[string]any{}
			}
			appendInlineRuns(txn, txt, offset, n, src, next)
		case *east.Strikethrough:
			next := cloneMarks(marks)
			next["strike"] = map[string]any{}
			appendInlineRuns(txn, txt, offset, n, src, next)
		case *ast.Link:
			next := cloneMarks(marks)
			next["link"] = map[string]any{"href": string(n.Destination)}
			appendInlineRuns(txn, txt, offset, n, src, next)
		case *ast.AutoLink:
			next := cloneMarks(marks)
			url := string(n.URL(src))
			next["link"] = map[string]any{"href": url}
			insertSeg(string(n.Label(src)), next)
		case *ast.Image:
			alt := extractPlainText(n, src)
			dest := string(n.Destination)
			insertSeg(fmt.Sprintf("![%s](%s)", alt, dest), marks)
		default:
			appendInlineRuns(txn, txt, offset, c, src, marks)
		}
	}
}

func extractPlainText(node ast.Node, src []byte) string {
	var buf strings.Builder
	_ = ast.Walk(node, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch v := n.(type) {
		case *ast.Text:
			buf.Write(v.Segment.Value(src))
		case *ast.String:
			buf.Write(v.Value)
		}
		return ast.WalkContinue, nil
	})
	return buf.String()
}

// ── Authoritative Y.XmlFragment("blocks") -> Canonical Markdown Serializer ────

// MaterializeMarkdown deterministically converts Y.XmlFragment("blocks") + Y.Map("pageMeta")
// into canonical Markdown. Falls back to Y.Text("codemirror") if blocks is empty and codemirror has text.
func MaterializeMarkdown(doc *crdt.Doc) string {
	if doc == nil {
		return ""
	}
	var head string
	meta := doc.GetMap(FieldPageMeta)
	if v, ok := meta.Get("frontmatter"); ok {
		if s, isStr := v.(string); isStr && s != "" {
			head = s
			if !strings.HasSuffix(head, "\n") {
				head += "\n"
			}
		}
	}

	frag := doc.GetXmlFragment(FieldBlocks)
	children := frag.Children()
	if len(children) == 0 {
		// Backward-compatible fallback if a legacy client only wrote Y.Text("codemirror").
		if legacy := doc.GetText(FieldCodeMirror).ToString(); legacy != "" {
			return legacy
		}
		return head
	}

	blocks := make([]string, 0, len(children))
	for _, child := range children {
		if rendered := renderXMLBlock(child, 0); rendered != "" {
			blocks = append(blocks, rendered)
		}
	}
	body := strings.Join(blocks, "\n\n")
	if body != "" && !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	return head + body
}

func renderXMLBlock(node any, listDepth int) string {
	switch n := node.(type) {
	case *crdt.YXmlText:
		return renderYTextInline(&n.YText)
	case *crdt.YXmlElement:
		switch n.NodeName {
		case "heading":
			lvl := 1
			if raw, ok := n.GetAttribute("level"); ok {
				if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 1 && parsed <= 6 {
					lvl = parsed
				}
			}
			return strings.Repeat("#", lvl) + " " + renderInlineChildren(&n.YXmlFragment)
		case "paragraph":
			return renderInlineChildren(&n.YXmlFragment)
		case "blockquote":
			inner := renderContainerChildren(&n.YXmlFragment, listDepth)
			if inner == "" {
				return ">"
			}
			lines := strings.Split(inner, "\n")
			for i := range lines {
				lines[i] = "> " + lines[i]
			}
			return strings.Join(lines, "\n")
		case "codeBlock":
			lang, _ := n.GetAttribute("language")
			code := renderPlainChildren(&n.YXmlFragment)
			fence := "```"
			if strings.Contains(code, "```") {
				fence = "~~~~"
			}
			return fence + lang + "\n" + code + "\n" + fence
		case "horizontalRule":
			return "---"
		case "image":
			src, _ := n.GetAttribute("src")
			alt, _ := n.GetAttribute("alt")
			return fmt.Sprintf("![%s](%s)", alt, src)
		case "bulletList":
			return renderList(&n.YXmlFragment, false, false, 1, listDepth)
		case "orderedList":
			start := 1
			if raw, ok := n.GetAttribute("start"); ok {
				if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 1 {
					start = parsed
				}
			}
			return renderList(&n.YXmlFragment, true, false, start, listDepth)
		case "taskList":
			return renderList(&n.YXmlFragment, false, true, 1, listDepth)
		case "table":
			return renderTable(&n.YXmlFragment)
		case "callout":
			kind, _ := n.GetAttribute("kind")
			if kind == "" {
				kind = "info"
			}
			title, _ := n.GetAttribute("title")
			inner := renderContainerChildren(&n.YXmlFragment, listDepth)
			header := ":::callout{kind=\"" + kind + "\""
			if title != "" {
				header += " title=\"" + strings.ReplaceAll(title, "\"", "'") + "\""
			}
			header += "}"
			return header + "\n" + inner + "\n:::"
		case "columns":
			var cols []string
			for _, c := range n.Children() {
				if colEl, ok := c.(*crdt.YXmlElement); ok {
					cols = append(cols, ":::column\n"+renderContainerChildren(&colEl.YXmlFragment, listDepth)+"\n:::")
				}
			}
			return ":::columns\n" + strings.Join(cols, "\n") + "\n:::"
		case "details":
			summary, _ := n.GetAttribute("summary")
			inner := renderContainerChildren(&n.YXmlFragment, listDepth)
			return fmt.Sprintf(":::toggle{summary=%q}\n%s\n:::", summary, inner)
		case "mermaidBlock":
			code, _ := n.GetAttribute("code")
			if code == "" {
				code = renderPlainChildren(&n.YXmlFragment)
			}
			return "```mermaid\n" + code + "\n```"
		case "mathBlock":
			latex, _ := n.GetAttribute("latex")
			if latex == "" {
				latex = renderPlainChildren(&n.YXmlFragment)
			}
			return "$$\n" + latex + "\n$$"
		case "rawSpecialBlock":
			raw, _ := n.GetAttribute("raw")
			if raw != "" {
				return raw
			}
			return renderPlainChildren(&n.YXmlFragment)
		case "databaseView", "syncedBlock", "whiteboardBlock", "pollBlock", "bookmark", "templateButton":
			attrs := n.GetAttributeValues()
			b, _ := json.Marshal(attrs)
			return fmt.Sprintf(":::%s %s\n:::", n.NodeName, string(b))
		default:
			return renderContainerChildren(&n.YXmlFragment, listDepth)
		}
	}
	return ""
}

func renderContainerChildren(frag *crdt.YXmlFragment, listDepth int) string {
	var parts []string
	for _, c := range frag.Children() {
		if s := renderXMLBlock(c, listDepth); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "\n\n")
}

func renderPlainChildren(frag *crdt.YXmlFragment) string {
	var buf strings.Builder
	for _, c := range frag.Children() {
		switch v := c.(type) {
		case *crdt.YXmlText:
			buf.WriteString(v.ToString())
		case *crdt.YXmlElement:
			buf.WriteString(renderPlainChildren(&v.YXmlFragment))
		}
	}
	return buf.String()
}

func renderInlineChildren(frag *crdt.YXmlFragment) string {
	var buf strings.Builder
	for _, c := range frag.Children() {
		switch v := c.(type) {
		case *crdt.YXmlText:
			buf.WriteString(renderYTextInline(&v.YText))
		case *crdt.YXmlElement:
			switch v.NodeName {
			case "hardBreak":
				buf.WriteString("  \n")
			case "image":
				src, _ := v.GetAttribute("src")
				alt, _ := v.GetAttribute("alt")
				buf.WriteString(fmt.Sprintf("![%s](%s)", alt, src))
			case "wikiLink":
				target, _ := v.GetAttribute("target")
				alias, _ := v.GetAttribute("alias")
				if alias != "" && alias != target {
					buf.WriteString(fmt.Sprintf("[[%s|%s]]", target, alias))
				} else {
					buf.WriteString(fmt.Sprintf("[[%s]]", target))
				}
			case "mention":
				id, _ := v.GetAttribute("id")
				label, _ := v.GetAttribute("label")
				kind, _ := v.GetAttribute("kind")
				if kind == "" {
					kind = "user"
				}
				buf.WriteString(fmt.Sprintf("@[%s](%s:%s)", label, kind, id))
			case "inlineMath":
				latex, _ := v.GetAttribute("latex")
				buf.WriteString("$" + latex + "$")
			default:
				buf.WriteString(renderInlineChildren(&v.YXmlFragment))
			}
		}
	}
	return buf.String()
}

func renderYTextInline(txt *crdt.YText) string {
	deltas := txt.ToDelta()
	var buf strings.Builder
	for _, d := range deltas {
		if d.Op != crdt.DeltaOpInsert {
			continue
		}
		str, ok := d.Insert.(string)
		if !ok || str == "" {
			continue
		}
		attrs := d.Attributes
		if len(attrs) == 0 {
			buf.WriteString(str)
			continue
		}
		// Skip unaccepted deletion suggestions only on canonical view? Keep suggestion text cleanly wrapped.
		if _, hasCode := attrs["code"]; hasCode {
			str = "`" + str + "`"
		}
		_, hasBold := attrs["bold"]
		_, hasItalic := attrs["italic"]
		_, hasStrike := attrs["strike"]
		if hasBold && hasItalic {
			str = "***" + str + "***"
		} else if hasBold {
			str = "**" + str + "**"
		} else if hasItalic {
			str = "*" + str + "*"
		}
		if hasStrike {
			str = "~~" + str + "~~"
		}
		if linkVal, hasLink := attrs["link"]; hasLink {
			href := ""
			if m, ok := linkVal.(map[string]any); ok {
				if h, ok := m["href"].(string); ok {
					href = h
				}
			} else if s, ok := linkVal.(string); ok {
				href = s
			}
			if href != "" {
				str = fmt.Sprintf("[%s](%s)", str, href)
			}
		}
		buf.WriteString(str)
	}
	return buf.String()
}

func renderList(frag *crdt.YXmlFragment, ordered, task bool, start, depth int) string {
	indent := strings.Repeat("  ", depth)
	var lines []string
	idx := start
	for _, child := range frag.Children() {
		item, ok := child.(*crdt.YXmlElement)
		if !ok {
			continue
		}
		prefix := "- "
		if task {
			checked := false
			if v, ok := item.GetAttributeValue("checked"); ok {
				if b, isBool := v.(bool); isBool {
					checked = b
				} else if s, isStr := v.(string); isStr {
					checked = strings.EqualFold(s, "true")
				}
			}
			if checked {
				prefix = "- [x] "
			} else {
				prefix = "- [ ] "
			}
		} else if ordered {
			prefix = fmt.Sprintf("%d. ", idx)
			idx++
		}
		var itemLines []string
		for _, sub := range item.Children() {
			subEl, isEl := sub.(*crdt.YXmlElement)
			if isEl && (subEl.NodeName == "bulletList" || subEl.NodeName == "orderedList" || subEl.NodeName == "taskList") {
				itemLines = append(itemLines, renderXMLBlock(subEl, depth+1))
			} else if rendered := renderXMLBlock(sub, depth); rendered != "" {
				if len(itemLines) == 0 {
					itemLines = append(itemLines, indent+prefix+rendered)
				} else {
					itemLines = append(itemLines, indent+"  "+rendered)
				}
			}
		}
		if len(itemLines) == 0 {
			itemLines = append(itemLines, indent+prefix)
		}
		lines = append(lines, strings.Join(itemLines, "\n"))
	}
	return strings.Join(lines, "\n")
}

func renderTable(frag *crdt.YXmlFragment) string {
	var rows [][]string
	for _, r := range frag.Children() {
		rowEl, ok := r.(*crdt.YXmlElement)
		if !ok {
			continue
		}
		var cells []string
		for _, c := range rowEl.Children() {
			cellEl, ok := c.(*crdt.YXmlElement)
			if !ok {
				continue
			}
			cellText := strings.ReplaceAll(renderContainerChildren(&cellEl.YXmlFragment, 0), "\n", " ")
			cellText = strings.ReplaceAll(cellText, "|", "\\|")
			cells = append(cells, strings.TrimSpace(cellText))
		}
		if len(cells) > 0 {
			rows = append(rows, cells)
		}
	}
	if len(rows) == 0 {
		return ""
	}
	cols := 0
	for _, r := range rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	padRow := func(r []string) string {
		padded := make([]string, cols)
		for i := 0; i < cols; i++ {
			if i < len(r) {
				padded[i] = r[i]
			}
		}
		return "| " + strings.Join(padded, " | ") + " |"
	}
	sep := make([]string, cols)
	for i := range sep {
		sep[i] = "---"
	}
	out := make([]string, 0, len(rows)+1)
	out = append(out, padRow(rows[0]))
	out = append(out, "| "+strings.Join(sep, " | ")+" |")
	for _, r := range rows[1:] {
		out = append(out, padRow(r))
	}
	return strings.Join(out, "\n")
}

// EqualStringSlices compares two sorted string slices for equality.
func EqualStringSlices(a, b []string) bool {
	return slices.Equal(a, b)
}
