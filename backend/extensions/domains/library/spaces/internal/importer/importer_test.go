package importer

import (
	"archive/zip"
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/internal/spaces"
)

func buildTestZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		if strings.HasSuffix(name, "/") {
			if _, err := zw.Create(name); err != nil {
				t.Fatalf("zip dir %s: %v", name, err)
			}
			continue
		}
		fw, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip file %s: %v", name, err)
		}
		if _, err := fw.Write(content); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func TestValidateZipPathAndSanitizeNodeName(t *testing.T) {
	badPaths := []string{
		"",
		"../evil.md",
		"docs/../../etc/passwd",
		"/etc/passwd",
		`\windows\system32\cmd.exe`,
		`C:\evil.txt`,
		"dir/\x00bad.md",
		string([]byte{0xff, 0xfe}),
	}
	for _, p := range badPaths {
		if _, ok := ValidateZipPath(p); ok {
			t.Fatalf("expected ValidateZipPath(%q) to reject unsafe path", p)
		}
	}
	rel, ok := ValidateZipPath("./docs/sub/guide.md")
	if !ok || rel != "docs/sub/guide.md" {
		t.Fatalf("expected clean rel path docs/sub/guide.md, got %q ok=%v", rel, ok)
	}

	// SanitizeNodeName: NFD -> NFC, Windows reserved device names, illegal chars, trailing dots.
	nfdCafe := "Cafe\u0301: draft?.md."
	clean := SanitizeNodeName(nfdCafe)
	if !strings.Contains(clean, "Caf\u00e9") {
		t.Fatalf("expected NFC normalization in %q", clean)
	}
	if _, _, ok := spaces.ValidateNodeName(clean); !ok {
		t.Fatalf("SanitizeNodeName produced invalid name %q", clean)
	}
	reserved := SanitizeNodeName("CON.md")
	if _, _, ok := spaces.ValidateNodeName(reserved); !ok {
		t.Fatalf("expected Windows reserved name to be sanitized safely, got %q", reserved)
	}
	if strings.EqualFold(reserved, "CON.md") {
		t.Fatalf("expected CON.md to be escaped, got %q", reserved)
	}
}

func TestParseArchiveSafetyNegativeControls(t *testing.T) {
	// 1. Zip-Slip rejection
	zipSlip := buildTestZip(t, map[string][]byte{
		"../escape.md": []byte("# evil"),
	})
	if _, err := ParseArchive(zipSlip, Options{Format: api.ImportFormatMarkdownZip}); !errors.Is(err, ErrUnsafeArchivePath) {
		t.Fatalf("expected ErrUnsafeArchivePath for Zip-Slip, got %v", err)
	}

	// 2. Max uncompressed bytes cap
	big := buildTestZip(t, map[string][]byte{
		"big.md": bytes.Repeat([]byte("A"), 2048),
	})
	if _, err := ParseArchive(big, Options{Format: api.ImportFormatMarkdownZip, MaxArchiveBytes: 512}); !errors.Is(err, ErrArchiveTooLarge) {
		t.Fatalf("expected ErrArchiveTooLarge, got %v", err)
	}

	// 3. Max files cap
	many := buildTestZip(t, map[string][]byte{
		"a.md": []byte("a"),
		"b.md": []byte("b"),
		"c.md": []byte("c"),
	})
	if _, err := ParseArchive(many, Options{Format: api.ImportFormatMarkdownZip, MaxFiles: 2}); !errors.Is(err, ErrTooManyFiles) {
		t.Fatalf("expected ErrTooManyFiles, got %v", err)
	}

	// 4. Max depth cap
	deep := buildTestZip(t, map[string][]byte{
		"a/b/c/d/file.md": []byte("deep"),
	})
	if _, err := ParseArchive(deep, Options{Format: api.ImportFormatMarkdownZip, MaxDepth: 2}); !errors.Is(err, ErrMaxDepthExceeded) {
		t.Fatalf("expected ErrMaxDepthExceeded, got %v", err)
	}
}

func TestParseMarkdownZipAndLinkRewriting(t *testing.T) {
	rawZip := buildTestZip(t, map[string][]byte{
		"__MACOSX/._README.md":  []byte("junk"),
		"docs/index.md":         []byte("# Home\nSee [Guide](./sub/guide.md#install) and ![Diagram](../img/arch.png).\n```md\n[Keep](./sub/guide.md)\n```\nExternal: [Site](https://example.com)\n"),
		"docs/sub/guide.markdown": []byte("# Guide\nBack to [Home](../index.md)\n"),
		"img/arch.png":          []byte("\x89PNG\r\n\x1a\nfake"),
	})
	plan, err := ParseArchive(rawZip, Options{Format: api.ImportFormatMarkdownZip})
	if err != nil {
		t.Fatalf("ParseArchive markdown_zip: %v", err)
	}
	if len(plan.Docs) != 2 {
		t.Fatalf("expected 2 docs, got %d", len(plan.Docs))
	}
	if len(plan.Assets) != 1 {
		t.Fatalf("expected 1 asset, got %d", len(plan.Assets))
	}
	// Build lookup map simulating assigned node IDs.
	targets := make(map[string]string)
	var indexDoc PlanDoc
	for _, d := range plan.Docs {
		id := "node-" + d.Name
		for _, k := range d.LookupKeys {
			targets[NormalizeLookupKey(k)] = id
		}
		if d.Name == "index.md" {
			indexDoc = d
		}
	}
	for _, a := range plan.Assets {
		id := "asset-" + a.Name
		for _, k := range a.LookupKeys {
			targets[NormalizeLookupKey(k)] = id
		}
	}
	// Note guide.markdown was converted to guide.md, while its LookupKeys still include docs/sub/guide.md? Let's also test exact relative match!
	// Wait: index.md links to ./sub/guide.md while file is docs/sub/guide.markdown; LookupKeys stores both docs/sub/guide.markdown and docs/sub/guide (without ext),
	// and lookupVariants strips .md to match docs/sub/guide!
	rewritten, count := RewriteMarkdownLinks(indexDoc.Markdown, indexDoc.SourceDir, targets)
	if count != 2 {
		t.Fatalf("expected 2 rewritten links, got %d:\n%s", count, rewritten)
	}
	if !strings.Contains(rewritten, "[Guide](kanri-node://node-guide.markdown#install)") {
		t.Fatalf("expected guide link with anchor preserved, got:\n%s", rewritten)
	}
	if !strings.Contains(rewritten, "![Diagram](kanri-node://asset-arch.png)") {
		t.Fatalf("expected image link rewritten, got:\n%s", rewritten)
	}
	if !strings.Contains(rewritten, "[Keep](./sub/guide.md)") {
		t.Fatalf("expected fenced code block link preserved untouched, got:\n%s", rewritten)
	}
	if !strings.Contains(rewritten, "https://example.com") {
		t.Fatalf("expected external URL untouched, got:\n%s", rewritten)
	}
}

func TestParseConfluenceXMLExport(t *testing.T) {
	entitiesXML := `<?xml version="1.0" encoding="UTF-8"?>
<hibernate-generic>
  <object class="Page" package="com.atlassian.confluence.pages">
    <id name="id">100</id>
    <property name="title">Engineering Home</property>
    <property name="contentStatus">current</property>
    <property name="version">1</property>
  </object>
  <object class="Page" package="com.atlassian.confluence.pages">
    <id name="id">101</id>
    <property name="title">Architecture</property>
    <property name="contentStatus">current</property>
    <property name="version">2</property>
    <property name="parent" class="Page"><id name="id">100</id></property>
  </object>
  <object class="BodyContent" package="com.atlassian.confluence.core">
    <id name="id">200</id>
    <property name="content" class="Page"><id name="id">101</id></property>
    <property name="body">&lt;h1&gt;System Design&lt;/h1&gt;&lt;p&gt;Return to &lt;ac:link&gt;&lt;ri:page ri:content-title="Engineering Home"/&gt;&lt;/ac:link&gt;.&lt;/p&gt;&lt;ac:structured-macro ac:name="info"&gt;&lt;ac:rich-text-body&gt;&lt;p&gt;Important operational note.&lt;/p&gt;&lt;/ac:rich-text-body&gt;&lt;/ac:structured-macro&gt;&lt;ac:structured-macro ac:name="code"&gt;&lt;ac:parameter ac:name="language"&gt;go&lt;/ac:parameter&gt;&lt;ac:plain-text-body&gt;&lt;![CDATA[fmt.Println("ok")]]&gt;&lt;/ac:plain-text-body&gt;&lt;/ac:structured-macro&gt;&lt;ac:image&gt;&lt;ri:attachment ri:filename="diagram.png"/&gt;&lt;/ac:image&gt;</property>
  </object>
  <object class="Attachment" package="com.atlassian.confluence.pages">
    <id name="id">300</id>
    <property name="title">diagram.png</property>
    <property name="mediaType">image/png</property>
    <property name="containerContent" class="Page"><id name="id">101</id></property>
  </object>
</hibernate-generic>`

	rawZip := buildTestZip(t, map[string][]byte{
		"entities.xml":             []byte(entitiesXML),
		"attachments/101/300/1":    []byte("\x89PNG\r\n\x1a\nconfluence"),
	})
	plan, err := ParseArchive(rawZip, Options{Format: api.ImportFormatConfluence})
	if err != nil {
		t.Fatalf("ParseArchive confluence XML: %v", err)
	}
	if len(plan.Docs) != 2 {
		t.Fatalf("expected 2 Confluence pages, got %d", len(plan.Docs))
	}
	if len(plan.Assets) != 1 || plan.Assets[0].Name != "diagram.png" {
		t.Fatalf("expected 1 attachment diagram.png, got %+v", plan.Assets)
	}
	// Page 100 has child 101 so a folder for Engineering Home must exist and Architecture must live inside it.
	if len(plan.Folders) == 0 {
		t.Fatalf("expected folder created for parent Confluence page")
	}
	var archDoc PlanDoc
	targets := make(map[string]string)
	for _, d := range plan.Docs {
		id := "pg-" + d.Key
		for _, k := range d.LookupKeys {
			targets[NormalizeLookupKey(k)] = id
		}
		if d.Title == "Architecture" {
			archDoc = d
		}
	}
	for _, a := range plan.Assets {
		for _, k := range a.LookupKeys {
			targets[NormalizeLookupKey(k)] = "att-300"
		}
	}
	if archDoc.ParentKey == "" {
		t.Fatalf("expected Architecture page to be nested under parent folder, got empty ParentKey")
	}
	if !strings.Contains(archDoc.Markdown, "Important operational note.") {
		t.Fatalf("expected info macro body converted to Markdown, got:\n%s", archDoc.Markdown)
	}
	if !strings.Contains(archDoc.Markdown, "fmt.Println") {
		t.Fatalf("expected code macro converted to Markdown, got:\n%s", archDoc.Markdown)
	}
	rewritten, n := RewriteMarkdownLinks(archDoc.Markdown, archDoc.SourceDir, targets)
	if n != 2 {
		t.Fatalf("expected 2 Confluence placeholder links rewritten (page + attachment), got %d:\n%s", n, rewritten)
	}
	if !strings.Contains(rewritten, "kanri-node://att-300") {
		t.Fatalf("expected attachment link rewritten to kanri-node://att-300, got:\n%s", rewritten)
	}
}

func TestParseConfluenceHTMLExport(t *testing.T) {
	rawZip := buildTestZip(t, map[string][]byte{
		"space/index.html":                      []byte(`<html><head><title>Space Home</title></head><body><h1>Welcome</h1><p><a href="Runbook_42.html">Runbook</a></p></body></html>`),
		"space/Runbook_42.html":                 []byte(`<html><head><title>Runbook</title></head><body><p>Check <img src="attachments/42/chart.png" alt="Chart"/></p></body></html>`),
		"space/attachments/42/chart.png":        []byte("\x89PNG\r\n\x1a\nhtml"),
	})
	plan, err := ParseArchive(rawZip, Options{Format: api.ImportFormatConfluence})
	if err != nil {
		t.Fatalf("ParseArchive confluence HTML: %v", err)
	}
	if len(plan.Docs) != 2 || len(plan.Assets) != 1 {
		t.Fatalf("expected 2 docs + 1 asset, got docs=%d assets=%d", len(plan.Docs), len(plan.Assets))
	}
	targets := make(map[string]string)
	var homeDoc PlanDoc
	for _, d := range plan.Docs {
		id := "id-" + d.Name
		for _, k := range d.LookupKeys {
			targets[NormalizeLookupKey(k)] = id
		}
		if d.Name == "Space Home.md" {
			homeDoc = d
		}
	}
	rewritten, n := RewriteMarkdownLinks(homeDoc.Markdown, homeDoc.SourceDir, targets)
	if n != 1 || !strings.Contains(rewritten, "kanri-node://id-Runbook.md") {
		t.Fatalf("expected HTML export page link rewritten, n=%d md=\n%s", n, rewritten)
	}
}

func TestParseNotionExportNestedZipUUIDCSVAndHTML(t *testing.T) {
	uuidHome := "0123456789abcdef0123456789abcdef"
	uuidSpec := "fedcba9876543210fedcba9876543210"
	uuidTasks := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	innerZip := buildTestZip(t, map[string][]byte{
		"Workspace Home " + uuidHome + ".md": []byte("# Workspace\nSee [Spec](Engineering%20Spec%20" + uuidSpec + ".html) and [Notion Link](https://www.notion.so/team/Spec-" + uuidSpec + ") and ![Logo](Workspace%20Home%20" + uuidHome + "/logo.png)\n"),
		"Workspace Home " + uuidHome + "/logo.png": []byte("\x89PNG\r\n\x1a\nnotion"),
		"Engineering Spec " + uuidSpec + ".html":   []byte(`<html><body><h1>Engineering Spec</h1><p>Structured content</p></body></html>`),
		"Roadmap " + uuidTasks + ".csv":            []byte("Task,Owner,Status\nAuth,Alice,Done\nImport,Bob,Active\n"),
	})
	outerZip := buildTestZip(t, map[string][]byte{
		"Export-abc123-Part-1.zip": innerZip,
	})

	plan, err := ParseArchive(outerZip, Options{Format: api.ImportFormatNotion})
	if err != nil {
		t.Fatalf("ParseArchive notion: %v", err)
	}
	if len(plan.Docs) != 3 {
		t.Fatalf("expected 3 docs (md + html + csv), got %d", len(plan.Docs))
	}
	if len(plan.Assets) != 1 || plan.Assets[0].Name != "logo.png" {
		t.Fatalf("expected 1 asset logo.png, got %+v", plan.Assets)
	}
	targets := make(map[string]string)
	var homeDoc, specDoc, roadmapDoc PlanDoc
	for _, d := range plan.Docs {
		id := "n-" + d.Name
		for _, k := range d.LookupKeys {
			targets[NormalizeLookupKey(k)] = id
		}
		switch d.Name {
		case "Workspace Home.md":
			homeDoc = d
		case "Engineering Spec.md":
			specDoc = d
		case "Roadmap.md":
			roadmapDoc = d
		}
	}
	for _, a := range plan.Assets {
		for _, k := range a.LookupKeys {
			targets[NormalizeLookupKey(k)] = "asset-logo"
		}
	}
	if homeDoc.Name == "" || specDoc.Name == "" || roadmapDoc.Name == "" {
		t.Fatalf("expected 32-hex Notion UUID suffixes stripped from all 3 docs, got %+v", plan.Docs)
	}
	if !strings.Contains(roadmapDoc.Markdown, "| Task | Owner | Status |") || !strings.Contains(roadmapDoc.Markdown, "| Auth | Alice | Done |") {
		t.Fatalf("expected CSV converted to Markdown table, got:\n%s", roadmapDoc.Markdown)
	}
	if !strings.Contains(specDoc.Markdown, "Engineering Spec") {
		t.Fatalf("expected HTML converted to Markdown, got:\n%s", specDoc.Markdown)
	}
	rewritten, n := RewriteMarkdownLinks(homeDoc.Markdown, homeDoc.SourceDir, targets)
	if n != 3 {
		t.Fatalf("expected 3 rewritten links (relative HTML + notion.so UUID URL + sibling image), got %d:\n%s", n, rewritten)
	}
	if !strings.Contains(rewritten, "![Logo](kanri-node://asset-logo)") {
		t.Fatalf("expected sibling asset rewritten, got:\n%s", rewritten)
	}
	if strings.Count(rewritten, "kanri-node://n-Engineering Spec.md") != 2 {
		t.Fatalf("expected both relative and notion.so UUID links rewritten to Engineering Spec, got:\n%s", rewritten)
	}
}
