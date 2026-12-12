package engine

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"image"
	"io"
	"path"
	"strings"

	"github.com/disintegration/imaging"
	"github.com/go-pdf/fpdf"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
)

// renderStructuredBuiltinPDF builds a structured, paginated pure-Go PDF using fpdf
// preserving Word headings/tables/images, Spreadsheet multi-sheet landscape grids,
// and Presentation 16:9 slide cards with speaker notes.
func renderStructuredBuiltinPDF(data []byte, mimeType, filename, fallbackText string, maxPages int, cjkFontPath string) ([]byte, error) {
	if maxPages <= 0 {
		maxPages = 200
	}
	group := ClassifyFormatGroup(mimeType, filename)
	ext := cleanExt(filename)

	switch {
	case group == FormatGroupSpreadsheet && (ext == ".xlsx" || ext == ".xlsm" || ext == ".xltx" || ext == ".xls" || ext == ".ods"):
		if pdfBytes, err := renderSpreadsheetToPDF(data, mimeType, filename, maxPages, cjkFontPath); err == nil && len(pdfBytes) > 0 {
			return pdfBytes, nil
		}
	case group == FormatGroupPresentation && (ext == ".pptx" || ext == ".pptm" || ext == ".ppsx" || ext == ".potx" || ext == ".odp"):
		if pdfBytes, err := renderPresentationToPDF(data, mimeType, filename, maxPages, cjkFontPath); err == nil && len(pdfBytes) > 0 {
			return pdfBytes, nil
		}
	case group == FormatGroupWord && (ext == ".docx" || ext == ".docm" || ext == ".dotx"):
		if pdfBytes, err := renderDOCXStructuredPDF(data, filename, maxPages, cjkFontPath); err == nil && len(pdfBytes) > 0 {
			return pdfBytes, nil
		}
	}
	return renderTextToPDF(filename, fallbackText, maxPages, cjkFontPath)
}

func newStyledFPDF(orientation, size, cjkFontPath string) (*fpdf.Fpdf, func(string) string, bool) {
	pdf := fpdf.New(orientation, "mm", size, "")
	pdf.SetMargins(14, 15, 14)
	pdf.SetAutoPageBreak(true, 15)
	useUTF8 := false
	if ttfBytes, _ := resolveCJKFont(cjkFontPath); len(ttfBytes) > 0 {
		pdf.AddUTF8FontFromBytes(cjkFontAlias, "", ttfBytes)
		if pdf.Ok() {
			useUTF8 = true
		} else {
			pdf = fpdf.New(orientation, "mm", size, "")
			pdf.SetMargins(14, 15, 14)
			pdf.SetAutoPageBreak(true, 15)
		}
	}
	if useUTF8 {
		return pdf, sanitizeUTF8, true
	}
	return pdf, sanitizeASCII, false
}

func setDocFont(pdf *fpdf.Fpdf, useUTF8 bool, bold bool, size float64) {
	if useUTF8 {
		pdf.SetFont(cjkFontAlias, "", size)
		return
	}
	style := ""
	if bold {
		style = "B"
	}
	pdf.SetFont("Helvetica", style, size)
}

type docxBlock struct {
	kind         string // heading, para, table, image
	headingLevel int
	text         string
	rows         [][]string
	imgBytes     []byte
	imgExt       string
}

func parseDOCXBlocks(data []byte) ([]docxBlock, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	fileMap := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		fileMap[f.Name] = f
	}
	docFile, ok := fileMap["word/document.xml"]
	if !ok {
		return nil, docpreview.ErrCorruptedArchive
	}
	rels := parseOOXMLRels(fileMap["word/_rels/document.xml.rels"], "word/")

	rc, err := docFile.Open()
	if err != nil {
		return nil, err
	}
	defer func() {
		// Release zip entry reader after parsing DOCX blocks.
		_ = rc.Close()
	}()

	dec := xml.NewDecoder(io.LimitReader(rc, 32<<20))
	var blocks []docxBlock
	inTable := false
	var curTable [][]string
	var curRow []string
	inCell := false
	var cellBuf strings.Builder
	inPara := false
	paraHeading := 0
	var paraBuf strings.Builder
	inText := false
	imgCount := 0

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "tbl":
				inTable = true
				curTable = nil
			case "tr":
				if inTable {
					curRow = nil
				}
			case "tc":
				if inTable {
					inCell = true
					cellBuf.Reset()
				}
			case "p":
				if !inTable {
					inPara = true
					paraHeading = 0
					paraBuf.Reset()
				}
			case "pStyle":
				if inPara {
					for _, a := range t.Attr {
						if a.Name.Local == "val" {
							paraHeading = parseHeadingStyleLevel(a.Value)
						}
					}
				}
			case "t":
				inText = true
			case "tab":
				if inCell {
					cellBuf.WriteString("  ")
				} else if inPara {
					paraBuf.WriteString("    ")
				}
			case "br":
				if inCell {
					cellBuf.WriteByte(' ')
				} else if inPara {
					paraBuf.WriteByte('\n')
				}
			case "blip":
				if imgCount < 24 {
					for _, a := range t.Attr {
						if a.Name.Local == "embed" {
							if target, ok := rels[a.Value]; ok {
								if imgF, exists := fileMap[target]; exists {
									if imgRaw := readBoundedZipFile(imgF, 4<<20); len(imgRaw) > 0 {
										ext := strings.ToLower(path.Ext(target))
										if ext == ".png" || ext == ".jpg" || ext == ".jpeg" {
											blocks = append(blocks, docxBlock{kind: "image", imgBytes: imgRaw, imgExt: ext})
											imgCount++
										}
									}
								}
							}
						}
					}
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "tc":
				if inCell {
					curRow = append(curRow, strings.TrimSpace(cellBuf.String()))
					inCell = false
				}
			case "tr":
				if inTable && len(curRow) > 0 {
					curTable = append(curTable, curRow)
				}
			case "tbl":
				if inTable && len(curTable) > 0 {
					blocks = append(blocks, docxBlock{kind: "table", rows: curTable})
				}
				inTable = false
				curTable = nil
			case "p":
				if inTable && inCell {
					if cellBuf.Len() > 0 {
						cellBuf.WriteByte(' ')
					}
				} else if inPara {
					txt := strings.TrimSpace(paraBuf.String())
					if txt != "" {
						kind := "para"
						if paraHeading > 0 {
							kind = "heading"
						}
						blocks = append(blocks, docxBlock{kind: kind, headingLevel: paraHeading, text: txt})
					}
					inPara = false
					paraHeading = 0
				}
			}
		case xml.CharData:
			if inText {
				if inCell {
					cellBuf.Write(t)
				} else if inPara {
					paraBuf.Write(t)
				}
			}
		}
	}
	return blocks, nil
}

func renderDOCXStructuredPDF(data []byte, filename string, maxPages int, cjkFontPath string) ([]byte, error) {
	blocks, err := parseDOCXBlocks(data)
	if err != nil || len(blocks) == 0 {
		return nil, err
	}
	pdf, clean, useUTF8 := newStyledFPDF("P", "A4", cjkFontPath)
	pdf.AddPage()

	// Document banner header
	pdf.SetFillColor(241, 245, 249)
	pdf.SetTextColor(15, 23, 42)
	setDocFont(pdf, useUTF8, true, 12)
	pdf.CellFormat(0, 9, clean(filename), "B", 1, "L", true, 0, "")
	pdf.Ln(3)

	pageW, _ := pdf.GetPageSize()
	usableW := pageW - 28

	imgSeq := 0
	for _, b := range blocks {
		if pdf.PageNo() > maxPages {
			break
		}
		switch b.kind {
		case "heading":
			size := 13.5 - float64(min(b.headingLevel-1, 3))*1.2
			pdf.Ln(2.5)
			pdf.SetTextColor(15, 23, 42)
			setDocFont(pdf, useUTF8, true, size)
			pdf.MultiCell(0, 6.5, clean(b.text), "", "L", false)
			if b.headingLevel <= 2 {
				pdf.SetDrawColor(203, 213, 225)
				y := pdf.GetY()
				pdf.Line(14, y, pageW-14, y)
			}
			pdf.Ln(1.5)
		case "para":
			pdf.SetTextColor(30, 41, 59)
			setDocFont(pdf, useUTF8, false, 10)
			pdf.MultiCell(0, 5.2, clean(b.text), "", "L", false)
			pdf.Ln(1.2)
		case "table":
			renderPDFTable(pdf, b.rows, usableW, maxPages, useUTF8, clean)
			pdf.Ln(2.5)
		case "image":
			imgSeq++
			renderPDFEmbeddedImage(pdf, b.imgBytes, b.imgExt, fmt.Sprintf("docx_img_%d", imgSeq), usableW, 85)
		}
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func renderPDFTable(pdf *fpdf.Fpdf, rows [][]string, usableW float64, maxPages int, useUTF8 bool, clean func(string) string) {
	if len(rows) == 0 {
		return
	}
	maxCols := 0
	for _, r := range rows {
		if len(r) > maxCols {
			maxCols = len(r)
		}
	}
	if maxCols == 0 {
		return
	}
	displayCols := min(maxCols, 10)
	colW := usableW / float64(displayCols)
	pdf.SetDrawColor(203, 213, 225)

	for rIdx, row := range rows {
		if pdf.PageNo() > maxPages {
			break
		}
		isHeader := rIdx == 0
		if isHeader {
			pdf.SetFillColor(226, 232, 240)
			pdf.SetTextColor(15, 23, 42)
			setDocFont(pdf, useUTF8, true, 8.5)
		} else {
			if rIdx%2 == 0 {
				pdf.SetFillColor(248, 250, 252)
			} else {
				pdf.SetFillColor(255, 255, 255)
			}
			pdf.SetTextColor(30, 41, 59)
			setDocFont(pdf, useUTF8, false, 8.5)
		}
		for c := 0; c < displayCols; c++ {
			val := ""
			if c < len(row) {
				val = clean(row[c])
			}
			val = truncatePDFCell(val, max(8, int(colW/2.2)))
			pdf.CellFormat(colW, 6.2, val, "1", 0, "L", true, 0, "")
		}
		pdf.Ln(-1)
	}
}

func renderPDFEmbeddedImage(pdf *fpdf.Fpdf, raw []byte, ext, name string, maxW, maxH float64) {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return
	}
	var pngBuf bytes.Buffer
	if err := imaging.Encode(&pngBuf, imaging.Fit(img, 960, 720, imaging.Linear), imaging.PNG); err != nil {
		return
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(pngBuf.Bytes()))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return
	}
	opt := fpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}
	pdf.RegisterImageOptionsReader(name, opt, bytes.NewReader(pngBuf.Bytes()))
	if !pdf.Ok() {
		return
	}
	wMM := maxW
	hMM := wMM * float64(cfg.Height) / float64(cfg.Width)
	if hMM > maxH {
		hMM = maxH
		wMM = hMM * float64(cfg.Width) / float64(cfg.Height)
	}
	_, pageH := pdf.GetPageSize()
	if pdf.GetY()+hMM > pageH-18 {
		pdf.AddPage()
	}
	pdf.ImageOptions(name, 14, pdf.GetY(), wMM, hMM, false, opt, 0, "")
	pdf.Ln(hMM + 3)
}

func renderSpreadsheetToPDF(data []byte, mimeType, filename string, maxPages int, cjkFontPath string) ([]byte, error) {
	eng := &Engine{}
	meta, err := eng.InspectSpreadsheetMeta(nil, docpreview.SpreadsheetMetaRequest{
		Data:            data,
		Filename:        filename,
		MIMEType:        mimeType,
		MaxRowsPerSheet: 1500,
		MaxCols:         24,
	})
	if err != nil || len(meta.Sheets) == 0 {
		return nil, err
	}
	pdf, clean, useUTF8 := newStyledFPDF("L", "A4", cjkFontPath)
	pageW, _ := pdf.GetPageSize()
	usableW := pageW - 28

	for _, sheet := range meta.Sheets {
		if pdf.PageNo() >= maxPages {
			break
		}
		pdf.AddPage()
		pdf.SetFillColor(236, 253, 245)
		pdf.SetTextColor(6, 95, 70)
		setDocFont(pdf, useUTF8, true, 11)
		header := fmt.Sprintf("%s  —  %s (%d x %d)", filename, sheet.Name, sheet.RowCount, sheet.ColCount)
		pdf.CellFormat(0, 8.5, clean(header), "B", 1, "L", true, 0, "")
		pdf.Ln(2)

		page, rErr := eng.ReadSpreadsheetRows(nil, docpreview.SpreadsheetRowsRequest{
			Data:            data,
			Filename:        filename,
			MIMEType:        mimeType,
			SheetIndex:      sheet.Index,
			Offset:          0,
			Limit:           400,
			FilterCol:       -1,
			HideFormulas:    true,
			MaxRowsPerSheet: 1500,
			MaxCols:         12,
		})
		if rErr != nil || len(page.Rows) == 0 {
			setDocFont(pdf, useUTF8, false, 9.5)
			pdf.SetTextColor(100, 116, 139)
			pdf.CellFormat(0, 7, "(Empty worksheet)", "", 1, "L", false, 0, "")
			continue
		}
		cols := min(max(page.ColCount, 1), 12)
		rows := make([][]string, 0, len(page.Rows))
		for _, r := range page.Rows {
			line := make([]string, cols)
			for _, cell := range r.Cells {
				if cell.Col >= 0 && cell.Col < cols {
					line[cell.Col] = cell.Value
				}
			}
			rows = append(rows, line)
		}
		renderPDFTable(pdf, rows, usableW, maxPages, useUTF8, clean)
		if page.HasMore || sheet.Truncated {
			pdf.Ln(2)
			setDocFont(pdf, useUTF8, false, 8.5)
			pdf.SetTextColor(100, 116, 139)
			pdf.CellFormat(0, 6, clean(fmt.Sprintf("Showing first %d of %d rows (use Spreadsheet Grid view for full workbook)", len(page.Rows), sheet.RowCount)), "", 1, "L", false, 0, "")
		}
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func renderPresentationToPDF(data []byte, mimeType, filename string, maxPages int, cjkFontPath string) ([]byte, error) {
	slides, err := extractPresentationSlideCards(data, mimeType, filename)
	if err != nil || len(slides) == 0 {
		return nil, err
	}
	pdf, clean, useUTF8 := newStyledFPDF("L", "A4", cjkFontPath)
	pdf.SetAutoPageBreak(false, 10)
	pageW, pageH := pdf.GetPageSize()
	cardX, cardY := 14.0, 14.0
	cardW, cardH := pageW-28.0, pageH-28.0

	for idx, sl := range slides {
		if idx >= maxPages {
			break
		}
		pdf.AddPage()
		// Slide outer card
		pdf.SetFillColor(255, 255, 255)
		pdf.SetDrawColor(203, 213, 225)
		pdf.Rect(cardX, cardY, cardW, cardH, "FD")

		// Accent header band
		pdf.SetFillColor(239, 246, 255)
		pdf.Rect(cardX, cardY, cardW, 20, "F")
		pdf.SetXY(cardX+6, cardY+5)
		pdf.SetTextColor(30, 58, 138)
		setDocFont(pdf, useUTF8, true, 14)
		title := strings.TrimSpace(sl.title)
		if title == "" {
			title = fmt.Sprintf("%s — Slide %d", filename, idx+1)
		}
		pdf.CellFormat(cardW-36, 10, clean(truncatePDFCell(title, 80)), "", 0, "L", false, 0, "")
		setDocFont(pdf, useUTF8, false, 9.5)
		pdf.SetTextColor(100, 116, 139)
		pdf.CellFormat(24, 10, fmt.Sprintf("%d / %d", idx+1, len(slides)), "", 1, "R", false, 0, "")

		// Body lines
		bodyMaxY := cardY + cardH - 12
		if strings.TrimSpace(sl.notes) != "" {
			bodyMaxY = cardY + cardH - 36
		}
		pdf.SetXY(cardX+8, cardY+26)
		pdf.SetTextColor(30, 41, 59)
		setDocFont(pdf, useUTF8, false, 10.5)
		for _, line := range sl.lines {
			if pdf.GetY() >= bodyMaxY-6 {
				break
			}
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || trimmed == title {
				continue
			}
			pdf.SetX(cardX + 8)
			pdf.MultiCell(cardW-16, 6.2, clean("• "+trimmed), "", "L", false)
			pdf.Ln(1)
		}

		// Speaker notes panel at bottom when present
		if notes := strings.TrimSpace(sl.notes); notes != "" {
			notesY := cardY + cardH - 30
			pdf.SetFillColor(248, 250, 252)
			pdf.SetDrawColor(226, 232, 240)
			pdf.Rect(cardX+4, notesY, cardW-8, 26, "FD")
			pdf.SetXY(cardX+7, notesY+2.5)
			setDocFont(pdf, useUTF8, true, 8.5)
			pdf.SetTextColor(71, 85, 105)
			pdf.CellFormat(cardW-14, 4.5, "Speaker Notes:", "", 1, "L", false, 0, "")
			pdf.SetX(cardX + 7)
			setDocFont(pdf, useUTF8, false, 8.5)
			pdf.MultiCell(cardW-14, 4.3, clean(truncatePDFCell(notes, 320)), "", "L", false)
		}
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type slideCardData struct {
	title string
	lines []string
	notes string
}

func extractPresentationSlideCards(data []byte, mimeType, filename string) ([]slideCardData, error) {
	ext := cleanExt(filename)
	if ext == ".odp" || cleanMIME(mimeType) == "application/vnd.oasis.opendocument.presentation" {
		sm, err := inspectODPSlidesMeta(data)
		if err != nil {
			return nil, err
		}
		cards := make([]slideCardData, 0, len(sm.Slides))
		for _, sl := range sm.Slides {
			cards = append(cards, slideCardData{title: sl.Title, notes: sl.Notes})
		}
		return cards, nil
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	slidesMeta, _ := inspectPPTXSlidesMeta(data)
	notesByIdx := make(map[int]string, len(slidesMeta.Slides))
	titleByIdx := make(map[int]string, len(slidesMeta.Slides))
	for _, sm := range slidesMeta.Slides {
		notesByIdx[sm.Index] = sm.Notes
		titleByIdx[sm.Index] = sm.Title
	}
	slideFiles := make([]*zip.File, 0)
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "ppt/slides/slide") && strings.HasSuffix(f.Name, ".xml") {
			slideFiles = append(slideFiles, f)
		}
	}
	sortZipFilesByNumericSuffix(slideFiles)
	out := make([]slideCardData, 0, len(slideFiles))
	for i, f := range slideFiles {
		var sb strings.Builder
		if err := extractOOXMLTextFile(f, &sb, "t", "p"); err != nil {
			continue
		}
		rawLines := strings.Split(strings.TrimSpace(sb.String()), "\n")
		lines := make([]string, 0, len(rawLines))
		for _, ln := range rawLines {
			if t := strings.TrimSpace(ln); t != "" {
				lines = append(lines, t)
			}
		}
		title := titleByIdx[i+1]
		if title == "" && len(lines) > 0 {
			title = lines[0]
		}
		out = append(out, slideCardData{
			title: title,
			lines: lines,
			notes: notesByIdx[i+1],
		})
	}
	return out, nil
}

func parseOOXMLRels(f *zip.File, baseDir string) map[string]string {
	out := make(map[string]string)
	if f == nil {
		return out
	}
	rc, err := f.Open()
	if err != nil {
		return out
	}
	defer func() {
		// Release zip entry reader after parsing OOXML relationships.
		_ = rc.Close()
	}()
	dec := xml.NewDecoder(io.LimitReader(rc, 2<<20))
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "Relationship" {
			var id, target string
			for _, a := range se.Attr {
				switch a.Name.Local {
				case "Id":
					id = a.Value
				case "Target":
					target = a.Value
				}
			}
			if id != "" && target != "" && !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") {
				resolved := path.Clean(baseDir + strings.TrimPrefix(target, "/"))
				if strings.HasPrefix(target, "/") {
					resolved = strings.TrimPrefix(path.Clean(target), "/")
				}
				out[id] = resolved
			}
		}
	}
	return out
}

func readBoundedZipFile(f *zip.File, limit int64) []byte {
	rc, err := f.Open()
	if err != nil {
		return nil
	}
	defer func() {
		// Release zip entry reader after bounded asset read.
		_ = rc.Close()
	}()
	raw, err := io.ReadAll(io.LimitReader(rc, limit))
	if err != nil {
		return nil
	}
	return raw
}

func truncatePDFCell(s string, maxRunes int) string {
	s = strings.NewReplacer("\r", " ", "\n", " ").Replace(strings.TrimSpace(s))
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	if maxRunes <= 3 {
		return string(runes[:maxRunes])
	}
	return string(runes[:maxRunes-1]) + "…"
}
