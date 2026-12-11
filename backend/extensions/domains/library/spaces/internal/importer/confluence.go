package importer

import (
	"bytes"
	"encoding/xml"
	"fmt"
	stdhtml "html"
	"io"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	htmltomarkdown "github.com/JohannesKaufmann/html-to-markdown/v2"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/spaces"
	"golang.org/x/net/html"
)

var (
	cdataRe        = regexp.MustCompile(`(?s)<!\[CDATA\[(.*?)\]\]>`)
	selfClosingAcRe = regexp.MustCompile(`<((?:ac|ri):[a-zA-Z0-9_-]+)(\s[^<>]*?)?\s*/>`)
)

func parseConfluenceZip(entries []zipEntry, opts Options) (*Plan, error) {
	// Detect Confluence XML export (entities.xml at root or inside a single top folder).
	var entitiesEntry *zipEntry
	var rootPrefix string
	byRelPath := make(map[string]zipEntry, len(entries))
	for i := range entries {
		byRelPath[strings.ToLower(entries[i].relPath)] = entries[i]
		if !entries[i].isDir && strings.EqualFold(path.Base(entries[i].relPath), "entities.xml") {
			depth := strings.Count(entries[i].relPath, "/")
			if depth <= 1 && entitiesEntry == nil {
				entitiesEntry = &entries[i]
				if dir := path.Dir(entries[i].relPath); dir != "." && dir != "" {
					rootPrefix = dir + "/"
				}
			}
		}
	}
	if entitiesEntry != nil {
		return parseConfluenceXMLExport(entitiesEntry.data, rootPrefix, byRelPath, opts)
	}
	return parseConfluenceHTMLExport(entries, opts)
}

type confPage struct {
	id              string
	title           string
	parentID        string
	contentStatus   string
	originalVersion string
	bodyIDs         []string
	bodyHTML        string
	position        int
}

type confAttachment struct {
	id          string
	title       string
	containerID string
	mediaType   string
	version     int
}

func parseConfluenceXMLExport(xmlBytes []byte, rootPrefix string, byRelPath map[string]zipEntry, opts Options) (*Plan, error) {
	pages := make(map[string]*confPage)
	bodiesByContent := make(map[string]string)
	bodiesByID := make(map[string]string)
	attachments := make(map[string]*confAttachment)

	dec := xml.NewDecoder(bytes.NewReader(xmlBytes))
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: parse entities.xml: %v", ErrInvalidArchive, err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "object" {
			continue
		}
		className := xmlAttr(se.Attr, "class")
		switch className {
		case "Page", "BlogPost":
			p, pErr := decodeConfluencePage(dec)
			if pErr != nil {
				return nil, fmt.Errorf("%w: decode page: %v", ErrInvalidArchive, pErr)
			}
			if p.id != "" && p.originalVersion == "" && (p.contentStatus == "" || strings.EqualFold(p.contentStatus, "current")) {
				pages[p.id] = p
			}
		case "BodyContent":
			bid, contentID, body, bErr := decodeConfluenceBody(dec)
			if bErr != nil {
				return nil, fmt.Errorf("%w: decode body: %v", ErrInvalidArchive, bErr)
			}
			if bid != "" {
				bodiesByID[bid] = body
			}
			if contentID != "" {
				bodiesByContent[contentID] = body
			}
		case "Attachment":
			att, aErr := decodeConfluenceAttachment(dec)
			if aErr != nil {
				return nil, fmt.Errorf("%w: decode attachment: %v", ErrInvalidArchive, aErr)
			}
			if att.id != "" && att.containerID != "" {
				if prev, exists := attachments[att.id]; !exists || att.version >= prev.version {
					attachments[att.id] = att
				}
			}
		default:
			if skipErr := dec.Skip(); skipErr != nil {
				return nil, fmt.Errorf("%w: skip object: %v", ErrInvalidArchive, skipErr)
			}
		}
	}

	// Bind body HTML to pages and organize child pages & attachments per page.
	childrenOf := make(map[string][]*confPage)
	attsOf := make(map[string][]*confAttachment)
	for _, att := range attachments {
		attsOf[att.containerID] = append(attsOf[att.containerID], att)
	}
	var roots []*confPage
	for _, p := range pages {
		if b, ok := bodiesByContent[p.id]; ok {
			p.bodyHTML = b
		} else {
			for _, bid := range p.bodyIDs {
				if b, ok := bodiesByID[bid]; ok {
					p.bodyHTML = b
					break
				}
			}
		}
		if p.parentID != "" {
			if _, hasParent := pages[p.parentID]; hasParent && p.parentID != p.id {
				childrenOf[p.parentID] = append(childrenOf[p.parentID], p)
				continue
			}
		}
		roots = append(roots, p)
	}
	sortPages := func(list []*confPage) {
		slices.SortFunc(list, func(a, b *confPage) int {
			if a.position != b.position {
				if a.position < b.position {
					return -1
				}
				return 1
			}
			if cmp := strings.Compare(strings.ToLower(a.title), strings.ToLower(b.title)); cmp != 0 {
				return cmp
			}
			return strings.Compare(a.id, b.id)
		})
	}
	sortPages(roots)
	for k := range childrenOf {
		sortPages(childrenOf[k])
	}

	plan := &Plan{}
	seenFolders := make(map[string]struct{})
	visited := make(map[string]bool)

	var walkPage func(p *confPage, parentFolderKey string, depth int)
	walkPage = func(p *confPage, parentFolderKey string, depth int) {
		if visited[p.id] {
			return
		}
		visited[p.id] = true
		if depth > opts.MaxDepth {
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("skipped deeply nested Confluence page %q (id=%s)", p.title, p.id))
			return
		}
		title := strings.TrimSpace(p.title)
		if title == "" {
			title = "Page-" + p.id
		}
		md, convErr := convertConfluenceXHTML(p.bodyHTML, p.id)
		if convErr != nil {
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("fallback text conversion on Confluence page %q: %v", title, convErr))
			md = p.bodyHTML
		}
		docName := ensureMDExt(SanitizeNodeName(title))
		lookups := []string{
			NormalizeLookupKey("confluence-page://" + title),
			NormalizeLookupKey("confluence-page://" + p.id),
			NormalizeLookupKey(title),
			NormalizeLookupKey(docName),
		}
		plan.Docs = append(plan.Docs, PlanDoc{
			Key:        "confluence-page:" + p.id,
			ParentKey:  parentFolderKey,
			Title:      title,
			Name:       docName,
			Markdown:   md,
			SourceDir:  "",
			LookupKeys: lookups,
		})

		kids := childrenOf[p.id]
		pageAtts := attsOf[p.id]
		if len(kids) == 0 && len(pageAtts) == 0 {
			return
		}
		folderKey := uniqueFolderKey(seenFolders, &plan.Folders, parentFolderKey, "confluence-dir:"+p.id, title, depth+1)
		if len(pageAtts) > 0 {
			slices.SortFunc(pageAtts, func(a, b *confAttachment) int {
				return strings.Compare(a.title, b.title)
			})
			for _, att := range pageAtts {
				rawData, found := findConfluenceAttachmentBytes(rootPrefix, p.id, att, byRelPath)
				if !found {
					plan.Warnings = append(plan.Warnings, fmt.Sprintf("missing attachment bytes for %q on page %q", att.title, title))
					continue
				}
				attName := SanitizeNodeName(att.title)
				mt := strings.TrimSpace(att.mediaType)
				if mt == "" {
					mt = spaces.DefaultMIMEForName(attName)
				}
				plan.Assets = append(plan.Assets, PlanAsset{
					Key:       "confluence-att:" + p.id + "/" + att.id,
					ParentKey: folderKey,
					Name:      attName,
					MIMEType:  mt,
					Data:      rawData,
					LookupKeys: []string{
						NormalizeLookupKey("confluence-att://" + p.id + "/" + att.title),
						NormalizeLookupKey("confluence-att://" + att.title),
						NormalizeLookupKey("attachments/" + p.id + "/" + att.title),
					},
				})
			}
		}
		for _, child := range kids {
			walkPage(child, folderKey, depth+1)
		}
	}

	for _, r := range roots {
		walkPage(r, "", 0)
	}
	return plan, nil
}

func findConfluenceAttachmentBytes(rootPrefix, pageID string, att *confAttachment, byRelPath map[string]zipEntry) ([]byte, bool) {
	ver := att.version
	if ver <= 0 {
		ver = 1
	}
	candidates := []string{
		fmt.Sprintf("%sattachments/%s/%s/%d", rootPrefix, pageID, att.id, ver),
		fmt.Sprintf("%sattachments/%s/%s/1", rootPrefix, pageID, att.id),
		fmt.Sprintf("%sattachments/%s/%s", rootPrefix, pageID, att.id),
		fmt.Sprintf("%sattachments/%s/%s", rootPrefix, pageID, att.title),
		fmt.Sprintf("attachments/%s/%s/%d", pageID, att.id, ver),
		fmt.Sprintf("attachments/%s/%s", pageID, att.id),
		fmt.Sprintf("attachments/%s/%s", pageID, att.title),
	}
	for _, cand := range candidates {
		if e, ok := byRelPath[strings.ToLower(cand)]; ok && !e.isDir {
			return e.data, true
		}
	}
	return nil, false
}

func xmlAttr(attrs []xml.Attr, name string) string {
	for _, a := range attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func decodeConfluencePage(dec *xml.Decoder) (*confPage, error) {
	p := &confPage{}
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return p, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch {
			case depth == 1 && t.Name.Local == "id":
				var val string
				if err := dec.DecodeElement(&val, &t); err != nil {
					return p, err
				}
				p.id = strings.TrimSpace(val)
				continue
			case depth == 1 && t.Name.Local == "property":
				propName := xmlAttr(t.Attr, "name")
				switch propName {
				case "title":
					var val string
					if err := dec.DecodeElement(&val, &t); err != nil {
						return p, err
					}
					p.title = strings.TrimSpace(val)
					continue
				case "contentStatus":
					var val string
					if err := dec.DecodeElement(&val, &t); err != nil {
						return p, err
					}
					p.contentStatus = strings.TrimSpace(val)
					continue
				case "position":
					var val string
					if err := dec.DecodeElement(&val, &t); err != nil {
						return p, err
					}
					if n, convErr := strconv.Atoi(strings.TrimSpace(val)); convErr == nil {
						p.position = n
					}
					continue
				case "parent":
					var ref struct {
						ID string `xml:"id"`
					}
					if err := dec.DecodeElement(&ref, &t); err != nil {
						return p, err
					}
					p.parentID = strings.TrimSpace(ref.ID)
					continue
				case "originalVersion":
					var ref struct {
						ID string `xml:"id"`
					}
					if err := dec.DecodeElement(&ref, &t); err != nil {
						return p, err
					}
					p.originalVersion = strings.TrimSpace(ref.ID)
					continue
				}
			case depth == 1 && t.Name.Local == "collection" && xmlAttr(t.Attr, "name") == "bodyContents":
				var col struct {
					Elements []struct {
						ID string `xml:"id"`
					} `xml:"element"`
				}
				if err := dec.DecodeElement(&col, &t); err != nil {
					return p, err
				}
				for _, el := range col.Elements {
					if id := strings.TrimSpace(el.ID); id != "" {
						p.bodyIDs = append(p.bodyIDs, id)
					}
				}
				continue
			}
			depth++
		case xml.EndElement:
			depth--
		}
	}
	return p, nil
}

func decodeConfluenceBody(dec *xml.Decoder) (id, contentID, body string, err error) {
	depth := 1
	for depth > 0 {
		tok, tErr := dec.Token()
		if tErr != nil {
			return "", "", "", tErr
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch {
			case depth == 1 && t.Name.Local == "id":
				var val string
				if err := dec.DecodeElement(&val, &t); err != nil {
					return "", "", "", err
				}
				id = strings.TrimSpace(val)
				continue
			case depth == 1 && t.Name.Local == "property":
				switch xmlAttr(t.Attr, "name") {
				case "body":
					var val string
					if err := dec.DecodeElement(&val, &t); err != nil {
						return "", "", "", err
					}
					body = val
					continue
				case "content":
					var ref struct {
						ID string `xml:"id"`
					}
					if err := dec.DecodeElement(&ref, &t); err != nil {
						return "", "", "", err
					}
					contentID = strings.TrimSpace(ref.ID)
					continue
				}
			}
			depth++
		case xml.EndElement:
			depth--
		}
	}
	return id, contentID, body, nil
}

func decodeConfluenceAttachment(dec *xml.Decoder) (*confAttachment, error) {
	att := &confAttachment{version: 1}
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return att, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch {
			case depth == 1 && t.Name.Local == "id":
				var val string
				if err := dec.DecodeElement(&val, &t); err != nil {
					return att, err
				}
				att.id = strings.TrimSpace(val)
				continue
			case depth == 1 && t.Name.Local == "property":
				switch xmlAttr(t.Attr, "name") {
				case "title", "fileName":
					var val string
					if err := dec.DecodeElement(&val, &t); err != nil {
						return att, err
					}
					if strings.TrimSpace(val) != "" {
						att.title = strings.TrimSpace(val)
					}
					continue
				case "mediaType", "contentType":
					var val string
					if err := dec.DecodeElement(&val, &t); err != nil {
						return att, err
					}
					if strings.TrimSpace(val) != "" {
						att.mediaType = strings.TrimSpace(val)
					}
					continue
				case "version":
					var val string
					if err := dec.DecodeElement(&val, &t); err != nil {
						return att, err
					}
					if n, convErr := strconv.Atoi(strings.TrimSpace(val)); convErr == nil && n > 0 {
						att.version = n
					}
					continue
				case "containerContent", "content":
					var ref struct {
						ID string `xml:"id"`
					}
					if err := dec.DecodeElement(&ref, &t); err != nil {
						return att, err
					}
					if strings.TrimSpace(ref.ID) != "" {
						att.containerID = strings.TrimSpace(ref.ID)
					}
					continue
				}
			}
			depth++
		case xml.EndElement:
			depth--
		}
	}
	return att, nil
}

// convertConfluenceXHTML transforms Confluence Storage Format macros/tags using golang.org/x/net/html
// and converts the cleaned DOM to GitHub-Flavored Markdown via html-to-markdown/v2.
func convertConfluenceXHTML(raw, pageID string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	// Replace CDATA sections with escaped text and expand self-closing ac:/ri: XML tags
	// so the HTML5 parser builds an exact DOM tree without swallowing sibling nodes.
	pre := cdataRe.ReplaceAllStringFunc(raw, func(m string) string {
		inner := m[len("<![CDATA[") : len(m)-len("]]>")]
		return stdhtml.EscapeString(inner)
	})
	pre = selfClosingAcRe.ReplaceAllString(pre, `<$1$2></$1>`)

	doc, err := html.Parse(strings.NewReader("<!doctype html><html><body>" + pre + "</body></html>"))
	if err != nil {
		return "", err
	}
	transformConfluenceDOM(doc, pageID)
	body := findElementByTag(doc, "body")
	if body == nil {
		body = doc
	}
	var buf bytes.Buffer
	for c := body.FirstChild; c != nil; c = c.NextSibling {
		if rErr := html.Render(&buf, c); rErr != nil {
			return "", rErr
		}
	}
	md, err := htmltomarkdown.ConvertString(buf.String())
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(md) + "\n", nil
}

func htmlAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func htmlTextContent(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(cur *html.Node) {
		if cur.Type == html.TextNode {
			b.WriteString(cur.Data)
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

func findElementByTag(root *html.Node, tag string) *html.Node {
	if root == nil {
		return nil
	}
	if root.Type == html.ElementNode && strings.EqualFold(root.Data, tag) {
		return root
	}
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		if found := findElementByTag(c, tag); found != nil {
			return found
		}
	}
	return nil
}

func findElementByID(root *html.Node, id string) *html.Node {
	if root == nil {
		return nil
	}
	if root.Type == html.ElementNode && htmlAttr(root, "id") == id {
		return root
	}
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		if found := findElementByID(c, id); found != nil {
			return found
		}
	}
	return nil
}

func transformConfluenceDOM(n *html.Node, pageID string) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode {
			switch strings.ToLower(c.Data) {
			case "ac:structured-macro":
				replacement := convertConfluenceMacro(c, pageID)
				if replacement != nil {
					n.InsertBefore(replacement, c)
				}
				n.RemoveChild(c)
				c = next
				continue
			case "ac:image":
				replacement := convertConfluenceImage(c, pageID)
				if replacement != nil {
					n.InsertBefore(replacement, c)
				}
				n.RemoveChild(c)
				c = next
				continue
			case "ac:link":
				replacement := convertConfluenceLink(c, pageID)
				if replacement != nil {
					n.InsertBefore(replacement, c)
				}
				n.RemoveChild(c)
				c = next
				continue
			case "ac:task-list":
				ul := &html.Node{Type: html.ElementNode, Data: "ul"}
				for child := c.FirstChild; child != nil; child = child.NextSibling {
					if child.Type == html.ElementNode && strings.EqualFold(child.Data, "ac:task") {
						status := strings.TrimSpace(htmlTextContent(findElementByTag(child, "ac:task-status")))
						bodyEl := findElementByTag(child, "ac:task-body")
						prefix := "[ ] "
						if strings.EqualFold(status, "complete") {
							prefix = "[x] "
						}
						li := &html.Node{Type: html.ElementNode, Data: "li"}
						li.AppendChild(&html.Node{Type: html.TextNode, Data: prefix + strings.TrimSpace(htmlTextContent(bodyEl))})
						ul.AppendChild(li)
					}
				}
				n.InsertBefore(ul, c)
				n.RemoveChild(c)
				c = next
				continue
			}
		}
		transformConfluenceDOM(c, pageID)
		c = next
	}
}

func convertConfluenceMacro(macro *html.Node, pageID string) *html.Node {
	name := strings.ToLower(strings.TrimSpace(htmlAttr(macro, "ac:name")))
	switch name {
	case "toc":
		return nil
	case "code", "noformat":
		var lang string
		for c := macro.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && strings.EqualFold(c.Data, "ac:parameter") && strings.EqualFold(htmlAttr(c, "ac:name"), "language") {
				lang = strings.TrimSpace(htmlTextContent(c))
			}
		}
		bodyEl := findElementByTag(macro, "ac:plain-text-body")
		codeText := ""
		if bodyEl != nil {
			codeText = htmlTextContent(bodyEl)
		}
		pre := &html.Node{Type: html.ElementNode, Data: "pre"}
		code := &html.Node{Type: html.ElementNode, Data: "code"}
		if lang != "" {
			code.Attr = []html.Attribute{{Key: "class", Val: "language-" + lang}}
		}
		code.AppendChild(&html.Node{Type: html.TextNode, Data: codeText})
		pre.AppendChild(code)
		return pre
	default:
		// Callouts: info, note, warning, tip, panel, expand, etc.
		rich := findElementByTag(macro, "ac:rich-text-body")
		if rich == nil {
			return nil
		}
		transformConfluenceDOM(rich, pageID)
		bq := &html.Node{Type: html.ElementNode, Data: "blockquote"}
		if name != "" && name != "panel" {
			p := &html.Node{Type: html.ElementNode, Data: "p"}
			strong := &html.Node{Type: html.ElementNode, Data: "strong"}
			strong.AppendChild(&html.Node{Type: html.TextNode, Data: strings.ToUpper(name) + ":"})
			p.AppendChild(strong)
			bq.AppendChild(p)
		}
		for ch := rich.FirstChild; ch != nil; {
			nxt := ch.NextSibling
			rich.RemoveChild(ch)
			bq.AppendChild(ch)
			ch = nxt
		}
		return bq
	}
}

func convertConfluenceImage(imgMacro *html.Node, pageID string) *html.Node {
	alt := strings.TrimSpace(htmlAttr(imgMacro, "ac:alt"))
	if att := findElementByTag(imgMacro, "ri:attachment"); att != nil {
		filename := strings.TrimSpace(htmlAttr(att, "ri:filename"))
		if filename == "" {
			return nil
		}
		if alt == "" {
			alt = filename
		}
		return &html.Node{
			Type: html.ElementNode,
			Data: "img",
			Attr: []html.Attribute{
				{Key: "src", Val: "confluence-att://" + pageID + "/" + filename},
				{Key: "alt", Val: alt},
			},
		}
	}
	if u := findElementByTag(imgMacro, "ri:url"); u != nil {
		val := strings.TrimSpace(htmlAttr(u, "ri:value"))
		if val == "" {
			return nil
		}
		return &html.Node{
			Type: html.ElementNode,
			Data: "img",
			Attr: []html.Attribute{
				{Key: "src", Val: val},
				{Key: "alt", Val: alt},
			},
		}
	}
	return nil
}

func convertConfluenceLink(linkMacro *html.Node, pageID string) *html.Node {
	label := ""
	if plain := findElementByTag(linkMacro, "ac:plain-text-link-body"); plain != nil {
		label = strings.TrimSpace(htmlTextContent(plain))
	} else if body := findElementByTag(linkMacro, "ac:link-body"); body != nil {
		label = strings.TrimSpace(htmlTextContent(body))
	}
	if pg := findElementByTag(linkMacro, "ri:page"); pg != nil {
		title := strings.TrimSpace(htmlAttr(pg, "ri:content-title"))
		if title == "" {
			return nil
		}
		if label == "" {
			label = title
		}
		a := &html.Node{
			Type: html.ElementNode,
			Data: "a",
			Attr: []html.Attribute{{Key: "href", Val: "confluence-page://" + title}},
		}
		a.AppendChild(&html.Node{Type: html.TextNode, Data: label})
		return a
	}
	if att := findElementByTag(linkMacro, "ri:attachment"); att != nil {
		filename := strings.TrimSpace(htmlAttr(att, "ri:filename"))
		if filename == "" {
			return nil
		}
		if label == "" {
			label = filename
		}
		a := &html.Node{
			Type: html.ElementNode,
			Data: "a",
			Attr: []html.Attribute{{Key: "href", Val: "confluence-att://" + pageID + "/" + filename}},
		}
		a.AppendChild(&html.Node{Type: html.TextNode, Data: label})
		return a
	}
	return nil
}

func parseConfluenceHTMLExport(entries []zipEntry, opts Options) (*Plan, error) {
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

		if isHTMLExt(base) {
			title, md, err := convertHTMLDocument(e.data, strings.TrimSuffix(base, path.Ext(base)), "main-content")
			if err != nil {
				plan.Warnings = append(plan.Warnings, fmt.Sprintf("HTML conversion warning on %s: %v", e.relPath, err))
				md = string(e.data)
			}
			if idx := strings.Index(title, " : "); idx > 0 {
				title = strings.TrimSpace(title[idx+3:])
			}
			docName := ensureMDExt(SanitizeNodeName(title))
			lookups := []string{
				NormalizeLookupKey(e.relPath),
				NormalizeLookupKey(base),
				NormalizeLookupKey(title),
				NormalizeLookupKey(docName),
			}
			if decodedPath != "" && decodedPath != e.relPath {
				lookups = append(lookups, NormalizeLookupKey(decodedPath))
			}
			plan.Docs = append(plan.Docs, PlanDoc{
				Key:        e.relPath,
				ParentKey:  parentKey,
				Title:      title,
				Name:       docName,
				Markdown:   md,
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

func convertHTMLDocument(raw []byte, fallbackTitle, contentElementID string) (title, md string, err error) {
	doc, err := html.Parse(bytes.NewReader(raw))
	if err != nil {
		return fallbackTitle, "", err
	}
	title = fallbackTitle
	if tNode := findElementByTag(doc, "title"); tNode != nil {
		if t := strings.TrimSpace(htmlTextContent(tNode)); t != "" {
			title = t
		}
	}
	var root *html.Node
	if contentElementID != "" {
		root = findElementByID(doc, contentElementID)
	}
	if root == nil {
		root = findElementByTag(doc, "article")
	}
	if root == nil {
		root = findElementByTag(doc, "body")
	}
	if root == nil {
		root = doc
	}
	var buf bytes.Buffer
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		if rErr := html.Render(&buf, c); rErr != nil {
			return title, "", rErr
		}
	}
	converted, err := htmltomarkdown.ConvertString(buf.String())
	if err != nil {
		return title, "", err
	}
	return title, strings.TrimSpace(converted) + "\n", nil
}
