package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/xuri/excelize/v2"
)

func TestConvertWatermarkAndThumbnail(t *testing.T) {
	eng := New(nil, "", "", nil)
	res, err := eng.ConvertToPDF(context.Background(), docpreview.ConvertRequest{
		Data:     []byte("Kanri architecture overview\nLine two content for preview."),
		Filename: "design.md",
		MIMEType: "text/markdown",
	})
	if err != nil {
		t.Fatalf("ConvertToPDF failed: %v", err)
	}
	if !bytes.HasPrefix(res.PDF, []byte("%PDF-")) || res.PageCount < 1 {
		t.Fatalf("expected valid PDF output, got len=%d pages=%d", len(res.PDF), res.PageCount)
	}
	if res.Engine != docpreview.EngineBuiltin || res.RenderProfileHash == "" {
		t.Fatalf("expected builtin engine provenance and profile hash, got engine=%q hash=%q", res.Engine, res.RenderProfileHash)
	}
	wmPDF, err := eng.WatermarkPDF(context.Background(), docpreview.WatermarkRequest{
		PDF:      res.PDF,
		Text:     "Alice (UID:42) 2026-12-08",
		Opacity:  0.3,
		Rotation: -35,
		FontSize: 24,
	})
	if err != nil {
		t.Fatalf("WatermarkPDF failed: %v", err)
	}
	if !bytes.HasPrefix(wmPDF, []byte("%PDF-")) || bytes.Equal(wmPDF, res.PDF) {
		t.Fatalf("expected distinct watermarked PDF bytes")
	}
	page1, err := eng.ExtractPagePDF(context.Background(), wmPDF, 1)
	if err != nil || !bytes.HasPrefix(page1, []byte("%PDF-")) {
		t.Fatalf("ExtractPagePDF failed: err=%v len=%d", err, len(page1))
	}
	thumb, err := eng.GenerateThumbnail(context.Background(), docpreview.ThumbnailRequest{
		Data:      res.PDF,
		Filename:  "design.pdf",
		MIMEType:  "application/pdf",
		MaxWidth:  240,
		MaxHeight: 240,
	})
	if err != nil {
		t.Fatalf("GenerateThumbnail failed: %v", err)
	}
	if err := ValidatePNG(thumb.Data); err != nil {
		t.Fatalf("invalid PNG thumbnail: %v", err)
	}
}

func TestCJKPreviewConversionAndWatermark(t *testing.T) {
	eng := New(nil, "", "", nil)
	cjkBody := "架构演进方案：中文文档纯 Go 预览测试\n日本語ドキュメント\n한국어 문서 테스트"
	res, err := eng.ConvertToPDF(context.Background(), docpreview.ConvertRequest{
		Data:     []byte(cjkBody),
		Filename: "架构文档.md",
		MIMEType: "text/markdown",
	})
	if err != nil {
		t.Fatalf("CJK ConvertToPDF failed: %v", err)
	}
	if !bytes.HasPrefix(res.PDF, []byte("%PDF-")) || res.PageCount < 1 {
		t.Fatalf("invalid CJK PDF: len=%d pages=%d", len(res.PDF), res.PageCount)
	}
	// On hosts with a system CJK TTF font, verify a Unicode Type0/CIDFontType2 subset was embedded.
	if ttf, fontPath := resolveCJKFont(""); len(ttf) > 0 {
		if !bytes.Contains(res.PDF, []byte("/Encoding /Identity-H")) || !bytes.Contains(res.PDF, []byte("/Subtype /CIDFontType2")) {
			t.Fatalf("expected embedded Unicode CIDFontType2 CJK font (from %s) in generated PDF", fontPath)
		}
	}
	wmPDF, err := eng.WatermarkPDF(context.Background(), docpreview.WatermarkRequest{
		PDF:      res.PDF,
		Text:     "机密文档 · 张三 · 2026-12-11",
		Opacity:  0.25,
		Rotation: -35,
		FontSize: 24,
	})
	if err != nil {
		t.Fatalf("CJK WatermarkPDF failed: %v", err)
	}
	if !bytes.HasPrefix(wmPDF, []byte("%PDF-")) || bytes.Equal(wmPDF, res.PDF) {
		t.Fatalf("expected distinct CJK watermarked PDF bytes")
	}
}

func TestDOCXFullExtractionOutlineAndStructuredPDF(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := map[string]string{
		"docProps/core.xml": `<?xml version="1.0"?><cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>Quarterly Spec</dc:title><dc:creator>Alice</dc:creator></cp:coreProperties>`,
		"word/header1.xml":  `<?xml version="1.0"?><w:hdr xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:p><w:r><w:t>CONFIDENTIAL HEADER</w:t></w:r></w:p></w:hdr>`,
		"word/footer1.xml":  `<?xml version="1.0"?><w:ftr xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:p><w:r><w:t>PAGE FOOTER TEXT</w:t></w:r></w:p></w:ftr>`,
		"word/comments.xml": `<?xml version="1.0"?><w:comments xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:comment><w:p><w:r><w:t>REVIEW COMMENT</w:t></w:r></w:p></w:comment></w:comments>`,
		"word/document.xml": `<?xml version="1.0"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` +
			`<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Overview Section</w:t></w:r></w:p>` +
			`<w:p><w:r><w:t>Body paragraph text.</w:t></w:r></w:p>` +
			`<w:tbl><w:tr><w:tc><w:p><w:r><w:t>ColA</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>ColB</w:t></w:r></w:p></w:tc></w:tr></w:tbl>` +
			`</w:body></w:document>`,
	}
	for k, v := range files {
		w, _ := zw.Create(k)
		_, _ = io.WriteString(w, v)
	}
	_ = zw.Close()

	eng := New(nil, "", "", nil)
	txt, err := eng.ExtractText(context.Background(), buf.Bytes(), "", "spec.docx")
	if err != nil {
		t.Fatalf("ExtractText docx: %v", err)
	}
	for _, want := range []string{"CONFIDENTIAL HEADER", "Overview Section", "ColA\tColB", "REVIEW COMMENT", "PAGE FOOTER TEXT"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("expected %q in extracted docx text, got:\n%s", want, txt)
		}
	}
	meta, err := eng.InspectDocumentMeta(context.Background(), buf.Bytes(), "", "spec.docx")
	if err != nil {
		t.Fatalf("InspectDocumentMeta: %v", err)
	}
	if meta.Title != "Quarterly Spec" || meta.Author != "Alice" || len(meta.Outline) != 1 || meta.Outline[0].Title != "Overview Section" {
		t.Fatalf("unexpected docx meta: %+v", meta)
	}
	conv, err := eng.ConvertToPDF(context.Background(), docpreview.ConvertRequest{
		Data:     buf.Bytes(),
		Filename: "spec.docx",
	})
	if err != nil || !bytes.HasPrefix(conv.PDF, []byte("%PDF-")) || conv.Engine != docpreview.EngineBuiltin {
		t.Fatalf("structured docx pdf conversion failed: err=%v engine=%q len=%d", err, conv.Engine, len(conv.PDF))
	}
}

func TestPPTXNumericSlideOrderingAndNotesMeta(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	addZipFile := func(name, content string) {
		w, _ := zw.Create(name)
		_, _ = io.WriteString(w, content)
	}
	addZipFile("ppt/presentation.xml", `<?xml version="1.0"?><p:presentation xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"><p:sldSz cx="12192000" cy="6858000"/></p:presentation>`)
	// Intentionally insert slide10 before slide2 to verify numeric sorting.
	for _, n := range []int{10, 1, 2} {
		slideXML := `<?xml version="1.0"?><p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree>` +
			`<p:sp><p:nvSpPr><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:r><a:t>Title ` + itoa(n) + `</a:t></a:r></a:p></p:txBody></p:sp>` +
			`</p:spTree></p:cSld></p:sld>`
		addZipFile("ppt/slides/slide"+itoa(n)+".xml", slideXML)
		addZipFile("ppt/slides/_rels/slide"+itoa(n)+".xml.rels", `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Target="../notesSlides/notesSlide`+itoa(n)+`.xml"/></Relationships>`)
		addZipFile("ppt/notesSlides/notesSlide"+itoa(n)+".xml", `<?xml version="1.0"?><p:notes xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>Speaker note `+itoa(n)+`</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:notes>`)
	}
	_ = zw.Close()

	eng := New(nil, "", "", nil)
	txt, err := eng.ExtractText(context.Background(), buf.Bytes(), "", "deck.pptx")
	if err != nil {
		t.Fatalf("ExtractText pptx: %v", err)
	}
	pos2 := strings.Index(txt, "Title 2")
	pos10 := strings.Index(txt, "Title 10")
	if pos2 < 0 || pos10 < 0 || pos2 >= pos10 {
		t.Fatalf("expected Title 2 before Title 10, got pos2=%d pos10=%d text:\n%s", pos2, pos10, txt)
	}
	if !strings.Contains(txt, "Speaker note 10") {
		t.Fatalf("expected speaker notes in extracted text")
	}

	sm, err := eng.InspectSlidesMeta(context.Background(), docpreview.SlidesMetaRequest{
		Data:     buf.Bytes(),
		Filename: "deck.pptx",
	})
	if err != nil {
		t.Fatalf("InspectSlidesMeta failed: %v", err)
	}
	if sm.SlideCount != 3 || sm.AspectRatio != "16:9" {
		t.Fatalf("unexpected slides meta: %+v", sm)
	}
	if sm.Slides[1].Title != "Title 2" || sm.Slides[2].Title != "Title 10" || sm.Slides[2].Notes != "Speaker note 10" {
		t.Fatalf("slides not numerically sorted or notes missing: %+v", sm.Slides)
	}
}

func TestSpreadsheetInspectorRedactionPaginationAndSearch(t *testing.T) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	_ = f.SetSheetName(f.GetSheetName(0), "Public")
	_ = f.SetCellValue("Public", "A1", "Item")
	_ = f.SetCellValue("Public", "B1", "Amount")
	_ = f.SetCellValue("Public", "A2", "Alpha")
	_ = f.SetCellValue("Public", "B2", 100)
	_ = f.SetCellValue("Public", "A3", "Total")
	_ = f.SetCellFormula("Public", "B3", "SUM(B2:B2)")
	_ = f.MergeCell("Public", "A1", "A1")
	_ = f.SetPanes("Public", &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})

	_, _ = f.NewSheet("Secret")
	_ = f.SetCellValue("Secret", "A1", "Hidden Salary")
	_ = f.SetSheetVisible("Secret", false)

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatalf("write xlsx: %v", err)
	}

	eng := New(nil, "", "", nil)
	metaRedacted, err := eng.InspectSpreadsheetMeta(context.Background(), docpreview.SpreadsheetMetaRequest{
		Data:             buf.Bytes(),
		Filename:         "finance.xlsx",
		HideHiddenSheets: true,
	})
	if err != nil {
		t.Fatalf("InspectSpreadsheetMeta: %v", err)
	}
	if metaRedacted.TotalSheets != 1 || metaRedacted.HiddenSheetCount != 1 {
		t.Fatalf("expected hidden sheet redacted, got %+v", metaRedacted)
	}
	if metaRedacted.Sheets[0].Frozen.Rows != 1 {
		t.Fatalf("expected 1 frozen row, got %+v", metaRedacted.Sheets[0].Frozen)
	}

	// Negative control: attempting to read hidden sheet index when HideHiddenSheets is true must fail.
	if _, err := eng.ReadSpreadsheetRows(context.Background(), docpreview.SpreadsheetRowsRequest{
		Data:             buf.Bytes(),
		Filename:         "finance.xlsx",
		SheetIndex:       1,
		HideHiddenSheets: true,
	}); err == nil {
		t.Fatalf("expected error reading hidden sheet when HideHiddenSheets=true")
	}

	// Formula redaction check.
	rowsRedacted, err := eng.ReadSpreadsheetRows(context.Background(), docpreview.SpreadsheetRowsRequest{
		Data:         buf.Bytes(),
		Filename:     "finance.xlsx",
		SheetIndex:   0,
		Limit:        50,
		FilterCol:    -1,
		HideFormulas: true,
	})
	if err != nil {
		t.Fatalf("ReadSpreadsheetRows: %v", err)
	}
	for _, r := range rowsRedacted.Rows {
		for _, c := range r.Cells {
			if c.Formula != "" {
				t.Fatalf("expected formula redacted when HideFormulas=true, got %q", c.Formula)
			}
		}
	}

	// Formula visible when HideFormulas=false + search query filter.
	rowsSearch, err := eng.ReadSpreadsheetRows(context.Background(), docpreview.SpreadsheetRowsRequest{
		Data:         buf.Bytes(),
		Filename:     "finance.xlsx",
		SheetIndex:   0,
		Limit:        50,
		Query:        "Total",
		FilterCol:    -1,
		HideFormulas: false,
	})
	if err != nil {
		t.Fatalf("ReadSpreadsheetRows search: %v", err)
	}
	if rowsSearch.MatchedRows != 1 || len(rowsSearch.Rows) != 1 {
		t.Fatalf("expected 1 matched row for query 'Total', got %+v", rowsSearch)
	}
	foundFormula := false
	for _, c := range rowsSearch.Rows[0].Cells {
		if strings.Contains(c.Formula, "SUM") {
			foundFormula = true
		}
	}
	if !foundFormula {
		t.Fatalf("expected SUM formula visible when HideFormulas=false, got %+v", rowsSearch.Rows[0].Cells)
	}
}

func TestODFRTFEMLAndEPUBExtraction(t *testing.T) {
	eng := New(nil, "", "", nil)

	// RTF with Unicode escape.
	rtf := `{\rtf1\ansi{\fonttbl\f0 Arial;}Hello \u20013?\u25991? World\par Second line}`
	txt, err := eng.ExtractText(context.Background(), []byte(rtf), "application/rtf", "note.rtf")
	if err != nil || !strings.Contains(txt, "Hello 中文 World") || !strings.Contains(txt, "Second line") {
		t.Fatalf("RTF extraction failed: err=%v txt=%q", err, txt)
	}

	// EML.
	eml := "From: alice@example.com\r\nTo: bob@example.com\r\nSubject: Project Update\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nHello Bob, quarterly deck attached.\r\n"
	emlTxt, err := eng.ExtractText(context.Background(), []byte(eml), "message/rfc822", "mail.eml")
	if err != nil || !strings.Contains(emlTxt, "Project Update") || !strings.Contains(emlTxt, "quarterly deck") {
		t.Fatalf("EML extraction failed: err=%v txt=%q", err, emlTxt)
	}

	// ODP.
	var odpBuf bytes.Buffer
	zw := zip.NewWriter(&odpBuf)
	w, _ := zw.Create("content.xml")
	_, _ = io.WriteString(w, `<?xml version="1.0"?><office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:draw="urn:oasis:names:tc:opendocument:xmlns:drawing:1.0" xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" xmlns:presentation="urn:oasis:names:tc:opendocument:xmlns:presentation:1.0"><office:body><office:presentation><draw:page draw:name="page1"><draw:frame><draw:text-box><text:p>ODP Slide One</text:p></draw:text-box></draw:frame><presentation:notes><draw:frame><draw:text-box><text:p>ODP Speaker Note</text:p></draw:text-box></draw:frame></presentation:notes></draw:page></office:presentation></office:body></office:document-content>`)
	_ = zw.Close()

	odpMeta, err := eng.InspectSlidesMeta(context.Background(), docpreview.SlidesMetaRequest{Data: odpBuf.Bytes(), Filename: "deck.odp"})
	if err != nil || odpMeta.SlideCount != 1 || odpMeta.Slides[0].Title != "ODP Slide One" || odpMeta.Slides[0].Notes != "ODP Speaker Note" {
		t.Fatalf("ODP slides meta failed: err=%v meta=%+v", err, odpMeta)
	}

	// EPUB.
	var epubBuf bytes.Buffer
	ew := zip.NewWriter(&epubBuf)
	opf, _ := ew.Create("OEBPS/content.opf")
	_, _ = io.WriteString(opf, `<package><metadata><dc:title>Kanri Manual</dc:title><dc:creator>Ops Team</dc:creator></metadata></package>`)
	ch, _ := ew.Create("OEBPS/ch1.xhtml")
	_, _ = io.WriteString(ch, `<html><body><h1>Chapter One</h1><p>Read-only EPUB content.</p></body></html>`)
	_ = ew.Close()

	epubTxt, err := eng.ExtractText(context.Background(), epubBuf.Bytes(), "application/epub+zip", "manual.epub")
	if err != nil || !strings.Contains(epubTxt, "Chapter One") || !strings.Contains(epubTxt, "Read-only EPUB content") {
		t.Fatalf("EPUB extraction failed: err=%v txt=%q", err, epubTxt)
	}
	epubMeta, _ := eng.InspectDocumentMeta(context.Background(), epubBuf.Bytes(), "application/epub+zip", "manual.epub")
	if epubMeta.Title != "Kanri Manual" || epubMeta.Author != "Ops Team" {
		t.Fatalf("EPUB meta mismatch: %+v", epubMeta)
	}
}

func TestNegativeControlsEncryptedAndSizeLimitAndStrategy(t *testing.T) {
	eng := New(nil, "", "", func(context.Context) docpreview.RuntimeSettings {
		return docpreview.RuntimeSettings{
			ConversionStrategy: docpreview.StrategyExternalRequired,
			MaxSourceSizeMB:    1,
		}
	})

	// File too large negative control.
	big := bytes.Repeat([]byte("a"), 2<<20)
	res, err := eng.ConvertToPDF(context.Background(), docpreview.ConvertRequest{
		Data:     big,
		Filename: "huge.docx",
	})
	if !errors.Is(err, docpreview.ErrFileTooLarge) || res.ErrorCode != docpreview.ErrorCodeFileTooLarge {
		t.Fatalf("expected ErrFileTooLarge, got err=%v code=%q", err, res.ErrorCode)
	}

	// StrategyExternalRequired must fail closed instead of falling back to builtin.
	sampleDocx, err := buildSampleDOCX()
	if err != nil {
		t.Fatalf("buildSampleDOCX: %v", err)
	}
	res, err = eng.ConvertToPDF(context.Background(), docpreview.ConvertRequest{
		Data:     sampleDocx,
		Filename: "sample.docx",
	})
	if !errors.Is(err, docpreview.ErrConverterUnavailable) || res.ErrorCode != docpreview.ErrorCodeConverterUnavailable {
		t.Fatalf("expected ErrConverterUnavailable for external_required without endpoint, got err=%v code=%q", err, res.ErrorCode)
	}

	// Encrypted ZIP entry negative control.
	var encZip bytes.Buffer
	zw := zip.NewWriter(&encZip)
	w, _ := zw.Create("word/document.xml")
	_, _ = io.WriteString(w, "stub")
	_ = zw.Close()
	raw := encZip.Bytes()
	// Set general purpose bit flag 0x01 (encrypted) in local file header offset 6 and central directory entry.
	binary.LittleEndian.PutUint16(raw[6:8], binary.LittleEndian.Uint16(raw[6:8])|0x01)
	if cdIdx := bytes.Index(raw, []byte("PK\x01\x02")); cdIdx > 0 {
		binary.LittleEndian.PutUint16(raw[cdIdx+8:cdIdx+10], binary.LittleEndian.Uint16(raw[cdIdx+8:cdIdx+10])|0x01)
	}
	res, err = eng.ConvertToPDF(context.Background(), docpreview.ConvertRequest{
		Data:     raw,
		Filename: "locked.docx",
	})
	if !errors.Is(err, docpreview.ErrPasswordProtected) || res.ErrorCode != docpreview.ErrorCodePasswordProtected {
		t.Fatalf("expected ErrPasswordProtected for encrypted archive, got err=%v code=%q", err, res.ErrorCode)
	}
}

type mockSafeHTTPClient struct {
	handler func(req *http.Request) (*http.Response, error)
}

func (m mockSafeHTTPClient) DoWithPolicy(req *http.Request, _ []string, _ bool) (*http.Response, error) {
	return m.handler(req)
}

func TestGotenbergV9AdaptationProbeAndCircuitBreaker(t *testing.T) {
	samplePDF, err := renderTextToPDF("sample.xlsx", "sheet", 1, "")
	if err != nil {
		t.Fatalf("render sample pdf: %v", err)
	}
	var capturedFields map[string]string
	var failConvert atomic.Bool
	var calls atomic.Int32

	client := mockSafeHTTPClient{handler: func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/health":
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"status":"up","details":{"chromium":{"status":"up"},"libreoffice":{"status":"up"}}}`)),
			}, nil
		case "/version":
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader("9.1.0")),
			}, nil
		case "/forms/libreoffice/convert":
			calls.Add(1)
			if failConvert.Load() {
				return &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(strings.NewReader("boom"))}, nil
			}
			_, params, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
			if err != nil {
				return nil, err
			}
			mr := multipart.NewReader(req.Body, params["boundary"])
			capturedFields = make(map[string]string)
			for {
				p, err := mr.NextPart()
				if err == io.EOF {
					break
				}
				if err != nil {
					return nil, err
				}
				val, _ := io.ReadAll(p)
				if p.FileName() == "" {
					capturedFields[p.FormName()] = string(val)
				}
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(bytes.NewReader(samplePDF)),
			}, nil
		default:
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("not found"))}, nil
		}
	}}

	eng := New(client, "", "", func(context.Context) docpreview.RuntimeSettings {
		return docpreview.RuntimeSettings{
			ExternalServiceURL:             "http://gotenberg.internal:3000",
			EnableExternalFallback:         true,
			ConversionStrategy:             docpreview.StrategyExternalPreferred,
			FailoverToBuiltin:              false,
			GotenbergAPIVersion:            "auto",
			GotenbergLandscapeSpreadsheets: true,
			GotenbergSinglePageSheets:      true,
			GotenbergNativeBookmarks:       true,
			GotenbergPDFA:                  "PDF/A-1b",
		}
	})

	probe, err := eng.ProbeExternal(context.Background(), docpreview.RuntimeSettings{})
	if err != nil || !probe.Healthy || probe.Version != "9.1.0" || probe.Submodules["libreoffice"] != "up" {
		t.Fatalf("unexpected probe result: err=%v res=%+v", err, probe)
	}

	sampleXLSX, err := buildSampleXLSX()
	if err != nil {
		t.Fatalf("buildSampleXLSX: %v", err)
	}
	conv, err := eng.ConvertToPDF(context.Background(), docpreview.ConvertRequest{
		Data:     sampleXLSX,
		Filename: "budget.xlsx",
	})
	if err != nil || conv.Engine != docpreview.EngineGotenberg || conv.EngineVersion != "9.1.0" {
		t.Fatalf("gotenberg convert failed: err=%v engine=%q ver=%q", err, conv.Engine, conv.EngineVersion)
	}
	if capturedFields["landscape"] != "true" || capturedFields["singlePageSheets"] != "true" ||
		capturedFields["exportBookmarks"] != "true" || capturedFields["exportOutline"] != "true" ||
		capturedFields["pdfa"] != "PDF/A-2b" {
		t.Fatalf("unexpected Gotenberg v9 form fields: %+v", capturedFields)
	}

	// Circuit breaker opens after 5 consecutive 5xx failures and short-circuits call 6.
	failConvert.Store(true)
	beforeCalls := calls.Load()
	for i := 0; i < 6; i++ {
		_, _ = eng.ConvertToPDF(context.Background(), docpreview.ConvertRequest{
			Data:     sampleXLSX,
			Filename: "budget.xlsx",
		})
	}
	if calls.Load()-beforeCalls != 5 {
		t.Fatalf("expected circuit breaker to open after 5 failures and block 6th call, actual calls=%d", calls.Load()-beforeCalls)
	}
}

func TestProbeExternalDetectsDownLibreOfficeSubmodule(t *testing.T) {
	client := mockSafeHTTPClient{handler: func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"status":"up","details":{"libreoffice":{"status":"down"}}}`)),
		}, nil
	}}
	eng := New(client, "http://gotenberg.internal:3000", "", nil)
	probe, err := eng.ProbeExternal(context.Background(), docpreview.RuntimeSettings{})
	if err == nil || probe.Healthy {
		t.Fatalf("expected unhealthy probe when libreoffice submodule is down, got err=%v res=%+v", err, probe)
	}
}

func TestSmokeTestAndHTTPRasterizerThumbnail(t *testing.T) {
	// Build a small valid PNG for HTTP rasterizer mock.
	var pngBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 120, 90))
	for y := 0; y < 90; y++ {
		for x := 0; x < 120; x++ {
			img.Set(x, y, color.RGBA{R: 30, G: 144, B: 255, A: 255})
		}
	}
	_ = png.Encode(&pngBuf, img)

	client := mockSafeHTTPClient{handler: func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/render" {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(bytes.NewReader(pngBuf.Bytes())),
			}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	}}

	eng := New(client, "", "", func(context.Context) docpreview.RuntimeSettings {
		return docpreview.RuntimeSettings{
			ConversionStrategy: docpreview.StrategyBuiltinOnly,
			RasterizerDriver:   docpreview.RasterDriverHTTP,
			RasterizerEndpoint: "http://raster.internal:8080",
			RasterizerDPI:      150,
			DisabledFormats:    []string{"wps"},
		}
	})

	for _, format := range []string{"docx", "xlsx", "pptx"} {
		res, err := eng.RunSmokeTest(context.Background(), docpreview.SmokeTestRequest{Format: format})
		if err != nil || !res.Healthy || res.PageCount < 1 || res.PDFSizeBytes <= 0 || len(res.PreviewPNG) == 0 {
			t.Fatalf("smoke test %s failed: err=%v res=%+v", format, err, res)
		}
		if err := ValidatePNG(res.PreviewPNG); err != nil {
			t.Fatalf("smoke test %s preview png invalid: %v", format, err)
		}
	}

	matrix := eng.FormatSupportMatrix(context.Background())
	foundDisabled := false
	for _, entry := range matrix {
		if entry.Extension == "wps" {
			if entry.Enabled {
				t.Fatalf("expected wps to be disabled in format support matrix")
			}
			foundDisabled = true
		}
	}
	if !foundDisabled {
		t.Fatalf("expected wps entry in format support matrix")
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [12]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}

func TestDOCXWithEmojisNonBMPCJKTextboxesAndMultiImagesNoPanic(t *testing.T) {
	// Build synthetic JPEG and PNG screenshots to verify JPEG pass-through and non-BMP safety
	// (the exact class of DOCX content that previously caused go-pdf/fpdf slice-bounds panics).
	img := image.NewRGBA(image.Rect(0, 0, 120, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 120; x++ {
			img.Set(x, y, color.RGBA{R: 40, G: 110, B: 200, A: 255})
		}
	}
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	addRaw := func(name string, content []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip.Create %s: %v", name, err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatalf("zip.Write %s: %v", name, err)
		}
	}
	addRaw("word/_rels/document.xml.rels", []byte(`<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`+
		`<Relationship Id="rIdImg1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/shot1.jpg"/>`+
		`<Relationship Id="rIdImg2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/shot2.png"/>`+
		`</Relationships>`))
	addRaw("word/media/shot1.jpg", jpgBuf.Bytes())
	addRaw("word/media/shot2.png", pngBuf.Bytes())
	addRaw("word/document.xml", []byte(`<?xml version="1.0" encoding="UTF-8"?>`+
		`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">`+
		`<w:body>`+
		`<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>FB账户登录及比特设置 ✅ 👉 🔥 😀</w:t></w:r></w:p>`+
		`<w:p><w:r><w:t>步骤一：检查环境与扩展汉字 𠀀，然后粘贴验证码。</w:t></w:r>`+
		`<w:drawing><a:blip r:embed="rIdImg1"/></w:drawing>`+
		`<w:txbxContent><w:p><w:r><w:t>文本框提示：不要泄露 Token 🚀</w:t></w:r></w:p></w:txbxContent>`+
		`<w:r><w:t>步骤二：确认截图生效。</w:t></w:r></w:p>`+
		`<w:p><w:drawing><a:blip r:embed="rIdImg2"/></w:drawing></w:p>`+
		`</w:body></w:document>`))
	if err := zw.Close(); err != nil {
		t.Fatalf("zip.Close: %v", err)
	}

	eng := New(nil, "", "", nil)
	res, err := eng.ConvertToPDF(context.Background(), docpreview.ConvertRequest{
		Data:     buf.Bytes(),
		Filename: "FB账户登录及比特设置.docx",
		MIMEType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	})
	if err != nil {
		t.Fatalf("ConvertToPDF emoji/CJK/image docx failed: %v", err)
	}
	if !bytes.HasPrefix(res.PDF, []byte("%PDF-")) || res.PageCount < 1 {
		t.Fatalf("expected valid PDF output, got len=%d pages=%d", len(res.PDF), res.PageCount)
	}
	if res.Engine != docpreview.EngineBuiltin || res.EngineVersion != "builtin-v3" {
		t.Fatalf("unexpected engine metadata: %q / %q", res.Engine, res.EngineVersion)
	}
	// Verify nested textbox and outer paragraph both survived block parsing.
	blocks, err := parseDOCXBlocks(buf.Bytes())
	if err != nil {
		t.Fatalf("parseDOCXBlocks: %v", err)
	}
	var sawTextbox, sawOuter, sawImages int
	for _, b := range blocks {
		if strings.Contains(b.text, "文本框提示") {
			sawTextbox++
		}
		if strings.Contains(b.text, "步骤二") {
			sawOuter++
		}
		if b.kind == "image" {
			sawImages++
		}
	}
	if sawTextbox == 0 || sawOuter == 0 || sawImages != 2 {
		t.Fatalf("expected textbox=%d outer=%d images=%d (want >0, >0, 2)", sawTextbox, sawOuter, sawImages)
	}
}

func TestSpreadsheetSnapshotCachingAndDLPProjection(t *testing.T) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	_ = f.SetSheetName(f.GetSheetName(0), "Public")
	_ = f.SetCellValue("Public", "A1", "Item")
	_ = f.SetCellValue("Public", "B1", "Price")
	_ = f.SetCellValue("Public", "A2", "Widget")
	_ = f.SetCellFormula("Public", "B2", "10+5")
	_ = f.SetCellValue("Public", "B2", "15")
	_, _ = f.NewSheet("Secret")
	_ = f.SetCellValue("Secret", "A1", "HiddenMargin")
	_ = f.SetSheetVisible("Secret", false)

	var wbBuf bytes.Buffer
	if err := f.Write(&wbBuf); err != nil {
		t.Fatalf("xlsx write: %v", err)
	}

	eng := New(nil, "", "", nil)
	snap, err := eng.BuildSpreadsheetSnapshot(context.Background(), docpreview.SpreadsheetMetaRequest{
		Data:     wbBuf.Bytes(),
		Filename: "budget.xlsx",
		MIMEType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	})
	if err != nil {
		t.Fatalf("BuildSpreadsheetSnapshot: %v", err)
	}

	fullMeta := docpreview.MetaFromSpreadsheetSnapshot(snap, false)
	if fullMeta.TotalSheets != 2 || fullMeta.HiddenSheetCount != 1 {
		t.Fatalf("unexpected full meta: %+v", fullMeta)
	}
	redactedMeta := docpreview.MetaFromSpreadsheetSnapshot(snap, true)
	if redactedMeta.TotalSheets != 1 || len(redactedMeta.Sheets) != 1 || redactedMeta.Sheets[0].Name != "Public" {
		t.Fatalf("expected hidden sheet redacted: %+v", redactedMeta)
	}

	pageHiddenFormulas, err := docpreview.QuerySpreadsheetSnapshot(snap, docpreview.SpreadsheetRowsRequest{
		SheetIndex:       0,
		Offset:           0,
		Limit:            10,
		Query:            "widget",
		FilterCol:        0,
		HideHiddenSheets: true,
		HideFormulas:     true,
	})
	if err != nil || pageHiddenFormulas.MatchedRows != 1 || len(pageHiddenFormulas.Rows) != 1 {
		t.Fatalf("QuerySpreadsheetSnapshot failed: err=%v page=%+v", err, pageHiddenFormulas)
	}
	for _, c := range pageHiddenFormulas.Rows[0].Cells {
		if c.Formula != "" {
			t.Fatalf("expected formula redacted on preview_only, got %q", c.Formula)
		}
	}
}

func TestGotenbergV9ImageDownscaleFields(t *testing.T) {
	var seenFields map[string]string
	client := mockSafeHTTPClient{handler: func(req *http.Request) (*http.Response, error) {
		if strings.HasSuffix(req.URL.Path, "/forms/libreoffice/convert") {
			_, params, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
			if err != nil {
				t.Fatalf("ParseMediaType: %v", err)
			}
			mr := multipart.NewReader(req.Body, params["boundary"])
			seenFields = map[string]string{}
			for {
				p, err := mr.NextPart()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatalf("NextPart: %v", err)
				}
				if p.FileName() == "" {
					val, _ := io.ReadAll(p)
					seenFields[p.FormName()] = string(val)
				}
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader([]byte("%PDF-1.7\n%%EOF\n")))}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("9.2.0"))}, nil
	}}

	eng := New(client, "", "", func(context.Context) docpreview.RuntimeSettings {
		return docpreview.RuntimeSettings{
			ConversionStrategy:    docpreview.StrategyExternalRequired,
			ExternalServiceURL:    "http://gotenberg.internal:3000",
			GotenbergAPIVersion:   "v9",
			GotenbergImageMaxDPI:  150,
			GotenbergImageQuality: 85,
		}
	})
	if _, err := eng.ConvertToPDF(context.Background(), docpreview.ConvertRequest{
		Data:     []byte("hello"),
		Filename: "slides.pptx",
	}); err != nil {
		t.Fatalf("ConvertToPDF via Gotenberg v9: %v", err)
	}
	if seenFields["nativeReduceImageResolution"] != "true" || seenFields["nativeMaxImageResolution"] != "150" || seenFields["nativeQuality"] != "85" || seenFields["nativeLosslessImageCompression"] != "false" {
		t.Fatalf("unexpected Gotenberg v9 image compression fields: %+v", seenFields)
	}
}

func TestEnginePanicIsolationNegativeControl(t *testing.T) {
	fn := func() (err error) {
		defer recoverEnginePanic("syntheticOp", &err)
		panic("simulated third-party out-of-bounds")
	}
	err := fn()
	if !errors.Is(err, docpreview.ErrConversionFailed) {
		t.Fatalf("expected recovered panic to wrap ErrConversionFailed, got %v", err)
	}
}
