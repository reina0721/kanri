package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/simplifiedchinese"
)

func buildMinimalDOCXBytes(t *testing.T, text string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>` + text + `</w:t></w:r></w:p></w:body></w:document>`)) // Test zip fixture.
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func buildMinimalXLSXBytes(t *testing.T, sheetName, a1, b1 string) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }() // Release test excelize workbook.
	def := f.GetSheetName(0)
	_ = f.SetSheetName(def, sheetName) // Rename default sheet for test.
	_ = f.SetCellValue(sheetName, "A1", a1)
	_ = f.SetCellValue(sheetName, "B1", b1)
	raw, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return raw.Bytes()
}

func TestMagicByteSniffingMisnamedDocXlsAndGB18030HTML(t *testing.T) {
	ctx := context.Background()
	eng := New(nil, "", "", nil)

	// 1. OOXML .docx renamed to .doc must route through DOCX parser via PK\x03\x04 magic.
	docxBytes := buildMinimalDOCXBytes(t, "项目验收报告 2026")
	txt, err := ExtractText(docxBytes, "application/msword", "report.doc")
	if err != nil || !strings.Contains(txt, "项目验收报告 2026") {
		t.Fatalf("misnamed .doc ExtractText = (%q, %v)", txt, err)
	}

	// 2. OOXML .xlsx renamed to .xls must route through XLSX parser for ExtractText + SpreadsheetMeta/Rows.
	xlsxBytes := buildMinimalXLSXBytes(t, "积分表", "姓名", "分数")
	txt, err = ExtractText(xlsxBytes, "application/vnd.ms-excel", "积分表2026年8月6日 .xls")
	if err != nil || !strings.Contains(txt, "积分表") || !strings.Contains(txt, "姓名") {
		t.Fatalf("misnamed .xls ExtractText = (%q, %v)", txt, err)
	}
	meta, err := eng.InspectSpreadsheetMeta(ctx, docpreview.SpreadsheetMetaRequest{
		Data:     xlsxBytes,
		Filename: "积分表.xls",
		MIMEType: "application/vnd.ms-excel",
	})
	if err != nil || len(meta.Sheets) != 1 || meta.Sheets[0].Name != "积分表" {
		t.Fatalf("misnamed .xls InspectSpreadsheetMeta = (%+v, %v)", meta, err)
	}

	// 3. Out-of-range sheetIndex returns fs.ErrNotExist (not ErrUnsupportedFormat).
	_, err = eng.ReadSpreadsheetRows(ctx, docpreview.SpreadsheetRowsRequest{
		Data:       xlsxBytes,
		Filename:   "积分表.xls",
		MIMEType:   "application/vnd.ms-excel",
		SheetIndex: 5,
	})
	if !errors.Is(err, fs.ErrNotExist) || errors.Is(err, docpreview.ErrUnsupportedFormat) {
		t.Fatalf("expected fs.ErrNotExist on out-of-range sheetIndex, got %v", err)
	}

	// 4. HTML table exported as .xls with GB18030 encoding extracts and parses Chinese cleanly.
	utf8HTML := `<html><body><table><tr><th>部门</th><th>积分</th></tr><tr><td>研发部</td><td>98</td></tr></table></body></html>`
	gbBytes, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(utf8HTML))
	if err != nil {
		t.Fatal(err)
	}
	txt, err = ExtractText(gbBytes, "application/vnd.ms-excel", "export.xls")
	if err != nil || !strings.Contains(txt, "研发部") || !strings.Contains(txt, "98") {
		t.Fatalf("GB18030 HTML .xls ExtractText = (%q, %v)", txt, err)
	}
	htmlMeta, err := eng.InspectSpreadsheetMeta(ctx, docpreview.SpreadsheetMetaRequest{
		Data:     gbBytes,
		Filename: "export.xls",
		MIMEType: "application/vnd.ms-excel",
	})
	if err != nil || len(htmlMeta.Sheets) != 1 || htmlMeta.Sheets[0].RowCount != 2 {
		t.Fatalf("GB18030 HTML .xls InspectSpreadsheetMeta = (%+v, %v)", htmlMeta, err)
	}
	htmlRows, err := eng.ReadSpreadsheetRows(ctx, docpreview.SpreadsheetRowsRequest{
		Data:       gbBytes,
		Filename:   "export.xls",
		MIMEType:   "application/vnd.ms-excel",
		SheetIndex: 0,
	})
	if err != nil || len(htmlRows.Rows) != 2 || htmlRows.Rows[1].Cells[0].Value != "研发部" {
		t.Fatalf("GB18030 HTML .xls ReadSpreadsheetRows = (%+v, %v)", htmlRows, err)
	}

	// 5. BIFF8 CODEPAGE 936 record detection returns gb18030.
	biff := make([]byte, 12)
	binary.LittleEndian.PutUint16(biff[0:2], 0x0809) // BOF
	binary.LittleEndian.PutUint16(biff[2:4], 2)
	binary.LittleEndian.PutUint16(biff[6:8], 0x0042) // CODEPAGE
	binary.LittleEndian.PutUint16(biff[8:10], 2)
	binary.LittleEndian.PutUint16(biff[10:12], 936)
	if cs := detectBIFF8Charset(biff); cs != "gb18030" {
		t.Fatalf("detectBIFF8Charset = %q, want gb18030", cs)
	}
}

func TestBuiltinPDFRejectsCJKWithoutFont(t *testing.T) {
	doc, err := newStyledGoPDF(false, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	// Simulate host without CJK font installed.
	doc.hasCJK = false
	doc.addPage()
	doc.setFont(false, 10)
	doc.writeWrapped(doc.marginL, doc.usableW(), 5, "中文合同正文")
	if _, err := doc.output(); !errors.Is(err, docpreview.ErrFontUnavailable) {
		t.Fatalf("expected ErrFontUnavailable when CJK text rendered without CJK font, got %v", err)
	}
}
