package engine

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"path"
	"strings"

	"github.com/disintegration/imaging"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/signintech/gopdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

const (
	latinRegularFontAlias = "KanriLatin"
	latinBoldFontAlias    = "KanriLatinBold"
	maxDocxImageBudget    = 48 << 20 // 48 MiB total image budget per document
	maxSingleDocxImage    = 12 << 20 // 12 MiB per individual embedded image
	maxPDFImageDim        = 16384
	maxPDFImagePixels     = 64_000_000
)

type pdfDoc struct {
	pdf          *gopdf.GoPdf
	pageW        float64
	pageH        float64
	marginL      float64
	marginR      float64
	marginT      float64
	marginB      float64
	curY         float64
	maxPages     int
	hasCJK       bool
	missingCJK   bool
	curFontSize  float64
	curBold      bool
	imgBudgetRem int64
}

func substituteMissingGlyph(_ rune) rune {
	return ' '
}

func newStyledGoPDF(landscape bool, maxPages int, cjkFontPath string) (*pdfDoc, error) {
	if maxPages <= 0 {
		maxPages = 200
	}
	pageSize := *gopdf.PageSizeA4
	pageW, pageH := 210.0, 297.0
	if landscape {
		pageSize = *gopdf.PageSizeA4Landscape
		pageW, pageH = 297.0, 210.0
	}
	gp := &gopdf.GoPdf{}
	gp.Start(gopdf.Config{
		PageSize: pageSize,
		Unit:     gopdf.UnitMM,
		Image: gopdf.ImageConfig{
			MaxPngDecompressedSize: 64 << 20,
		},
	})
	gp.SetCompressLevel(6)

	opt := gopdf.TtfOption{
		OnGlyphNotFoundSubstitute: substituteMissingGlyph,
	}
	if err := gp.AddTTFFontDataWithOption(latinRegularFontAlias, goregular.TTF, opt); err != nil {
		return nil, fmt.Errorf("register builtin regular font: %w", err)
	}
	if err := gp.AddTTFFontDataWithOption(latinBoldFontAlias, gobold.TTF, opt); err != nil {
		return nil, fmt.Errorf("register builtin bold font: %w", err)
	}

	hasCJK := false
	if ttfBytes, _ := resolveCJKFont(cjkFontPath); len(ttfBytes) > 0 {
		if err := safeAddTTFFont(gp, cjkFontAlias, ttfBytes, opt); err == nil {
			hasCJK = true
		}
	}

	d := &pdfDoc{
		pdf:          gp,
		pageW:        pageW,
		pageH:        pageH,
		marginL:      14,
		marginR:      14,
		marginT:      15,
		marginB:      15,
		curY:         15,
		maxPages:     maxPages,
		hasCJK:       hasCJK,
		imgBudgetRem: maxDocxImageBudget,
	}
	return d, nil
}

func safeAddTTFFont(gp *gopdf.GoPdf, family string, data []byte, opt gopdf.TtfOption) (retErr error) {
	defer func() {
		if r := recover(); r != nil {
			retErr = fmt.Errorf("ttf font parser panicked (%T)", r)
		}
	}()
	return gp.AddTTFFontDataWithOption(family, data, opt)
}

func (d *pdfDoc) usableW() float64 {
	return d.pageW - d.marginL - d.marginR
}

func (d *pdfDoc) pageCount() int {
	return d.pdf.GetNumberOfPages()
}

func (d *pdfDoc) addPage() bool {
	if d.maxPages > 0 && d.pageCount() >= d.maxPages {
		return false
	}
	d.pdf.AddPage()
	d.curY = d.marginT
	if d.curFontSize > 0 {
		d.setFont(d.curBold, d.curFontSize)
	}
	return true
}

func (d *pdfDoc) ensureSpace(needMM float64) bool {
	if d.pageCount() == 0 {
		return d.addPage()
	}
	if d.curY+needMM > d.pageH-d.marginB {
		return d.addPage()
	}
	return true
}

func (d *pdfDoc) setFont(bold bool, sizePt float64) {
	d.curBold = bold
	d.curFontSize = sizePt
	family := latinRegularFontAlias
	if d.hasCJK {
		family = cjkFontAlias
	} else if bold {
		family = latinBoldFontAlias
	}
	_ = d.pdf.SetFont(family, "", sizePt)
}

func containsCJK(s string) bool {
	for _, r := range s {
		if r >= 0x2E80 {
			return true
		}
	}
	return false
}

func (d *pdfDoc) cleanText(s string) string {
	if d.hasCJK {
		return sanitizeUTF8(s)
	}
	if containsCJK(s) {
		d.missingCJK = true
	}
	return sanitizeASCII(s)
}

func (d *pdfDoc) wrapText(text string, maxW float64) []string {
	cleaned := d.cleanText(text)
	if cleaned == "" {
		return nil
	}
	if maxW <= 4 {
		maxW = 4
	}
	paras := strings.Split(cleaned, "\n")
	out := make([]string, 0, len(paras))
	for _, para := range paras {
		if para == "" {
			out = append(out, "")
			continue
		}
		lines, err := d.pdf.SplitTextWithWordWrap(para, maxW)
		if err != nil || len(lines) == 0 {
			lines, err = d.pdf.SplitText(para, maxW)
		}
		if err != nil || len(lines) == 0 {
			out = append(out, chunkRunes(para, max(8, int(maxW/2.4)))...)
			continue
		}
		out = append(out, lines...)
	}
	return out
}

func chunkRunes(s string, maxRunes int) []string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return []string{s}
	}
	var out []string
	for len(runes) > 0 {
		n := min(len(runes), maxRunes)
		out = append(out, string(runes[:n]))
		runes = runes[n:]
	}
	return out
}

func (d *pdfDoc) drawCell(x, y, w, h float64, text string, align int) {
	d.pdf.SetXY(x, y)
	_ = d.pdf.CellWithOption(&gopdf.Rect{W: w, H: h}, text, gopdf.CellOption{
		Align: align,
	})
}

func (d *pdfDoc) writeWrapped(x, maxW, lineH float64, text string) bool {
	lines := d.wrapText(text, maxW)
	for _, line := range lines {
		if !d.ensureSpace(lineH) {
			return false
		}
		if line != "" {
			d.drawCell(x, d.curY, maxW, lineH, line, gopdf.Left|gopdf.Middle)
		}
		d.curY += lineH
	}
	return true
}

func (d *pdfDoc) drawBanner(title string, fillR, fillG, fillB, textR, textG, textB uint8, sizePt float64) {
	h := 9.0
	if !d.ensureSpace(h + 3) {
		return
	}
	d.pdf.SetFillColor(fillR, fillG, fillB)
	d.pdf.SetStrokeColor(203, 213, 225)
	d.pdf.SetLineWidth(0.25)
	d.pdf.RectFromUpperLeftWithStyle(d.marginL, d.curY, d.usableW(), h, "F")
	d.pdf.Line(d.marginL, d.curY+h, d.marginL+d.usableW(), d.curY+h)
	d.pdf.SetTextColor(textR, textG, textB)
	d.setFont(true, sizePt)
	d.drawCell(d.marginL+2, d.curY, d.usableW()-4, h, d.cleanText(truncatePDFCell(title, 96)), gopdf.Left|gopdf.Middle)
	d.curY += h + 3
}

func (d *pdfDoc) output() ([]byte, error) {
	if d.missingCJK && !d.hasCJK {
		return nil, docpreview.ErrFontUnavailable
	}
	return d.pdf.GetBytesPdfReturnErr()
}

// renderStructuredBuiltinPDF builds a structured, paginated pure-Go PDF using signintech/gopdf,
// preserving Word headings/tables/images/textboxes, Spreadsheet multi-sheet landscape grids,
// and Presentation 16:9 slide cards with speaker notes.
func renderStructuredBuiltinPDF(data []byte, mimeType, filename, fallbackText string, maxPages int, cjkFontPath string) (pdfOut []byte, retErr error) {
	defer recoverEnginePanic("renderStructuredBuiltinPDF", &retErr)

	if maxPages <= 0 {
		maxPages = 200
	}
	group := ClassifyFormatGroup(mimeType, filename)
	ext := cleanExt(filename)

	switch {
	case group == FormatGroupSpreadsheet && (ext == ".xlsx" || ext == ".xlsm" || ext == ".xltx" || ext == ".xls" || ext == ".ods"):
		if pdfBytes, err := renderSpreadsheetToPDF(data, mimeType, filename, maxPages, cjkFontPath); err == nil && len(pdfBytes) > 0 {
			return pdfBytes, nil
		} else if errors.Is(err, docpreview.ErrFontUnavailable) {
			return nil, err
		}
	case group == FormatGroupPresentation && (ext == ".pptx" || ext == ".pptm" || ext == ".ppsx" || ext == ".potx" || ext == ".odp"):
		if pdfBytes, err := renderPresentationToPDF(data, mimeType, filename, maxPages, cjkFontPath); err == nil && len(pdfBytes) > 0 {
			return pdfBytes, nil
		} else if errors.Is(err, docpreview.ErrFontUnavailable) {
			return nil, err
		}
	case group == FormatGroupWord && (ext == ".docx" || ext == ".docm" || ext == ".dotx"):
		if pdfBytes, err := renderDOCXStructuredPDF(data, filename, maxPages, cjkFontPath); err == nil && len(pdfBytes) > 0 {
			return pdfBytes, nil
		} else if errors.Is(err, docpreview.ErrFontUnavailable) {
			return nil, err
		}
	}
	return renderTextToPDF(filename, fallbackText, maxPages, cjkFontPath)
}

type docxBlock struct {
	kind         string // heading, para, table, image
	headingLevel int
	text         string
	rows         [][]string
	imgBytes     []byte
	imgExt       string
}

type paraState struct {
	heading int
	buf     strings.Builder
}

func isSupportedDOCXImageExt(ext string) bool {
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".bmp", ".webp", ".tif", ".tiff":
		return true
	default:
		return false
	}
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

	dec := xml.NewDecoder(io.LimitReader(rc, 48<<20))
	var blocks []docxBlock
	tableDepth := 0
	var curTable [][]string
	var curRow []string
	inCell := false
	var cellBuf strings.Builder
	var paraStack []*paraState
	inText := false
	var imgBytesTotal int64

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
				tableDepth++
				if tableDepth == 1 {
					curTable = nil
				}
			case "tr":
				if tableDepth == 1 {
					curRow = nil
				}
			case "tc":
				if tableDepth == 1 {
					inCell = true
					cellBuf.Reset()
				}
			case "p":
				if tableDepth == 0 {
					paraStack = append(paraStack, &paraState{})
				}
			case "pStyle":
				if tableDepth == 0 && len(paraStack) > 0 {
					top := paraStack[len(paraStack)-1]
					for _, a := range t.Attr {
						if a.Name.Local == "val" {
							top.heading = parseHeadingStyleLevel(a.Value)
						}
					}
				}
			case "t":
				inText = true
			case "tab":
				if inCell {
					cellBuf.WriteString("  ")
				} else if len(paraStack) > 0 {
					paraStack[len(paraStack)-1].buf.WriteString("    ")
				}
			case "br":
				if inCell {
					cellBuf.WriteByte(' ')
				} else if len(paraStack) > 0 {
					paraStack[len(paraStack)-1].buf.WriteByte('\n')
				}
			case "blip", "imagedata":
				if imgBytesTotal < maxDocxImageBudget {
					for _, a := range t.Attr {
						if a.Name.Local == "embed" || a.Name.Local == "id" {
							if target, ok := rels[a.Value]; ok {
								if imgF, exists := fileMap[target]; exists {
									ext := strings.ToLower(path.Ext(target))
									if !isSupportedDOCXImageExt(ext) {
										continue
									}
									remaining := min(int64(maxSingleDocxImage), maxDocxImageBudget-imgBytesTotal)
									if imgRaw := readBoundedZipFile(imgF, remaining); len(imgRaw) > 0 {
										blocks = append(blocks, docxBlock{kind: "image", imgBytes: imgRaw, imgExt: ext})
										imgBytesTotal += int64(len(imgRaw))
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
				if tableDepth == 1 && inCell {
					curRow = append(curRow, strings.TrimSpace(cellBuf.String()))
					inCell = false
				}
			case "tr":
				if tableDepth == 1 && len(curRow) > 0 {
					curTable = append(curTable, curRow)
				}
			case "tbl":
				if tableDepth == 1 && len(curTable) > 0 {
					blocks = append(blocks, docxBlock{kind: "table", rows: curTable})
					curTable = nil
				}
				if tableDepth > 0 {
					tableDepth--
				}
			case "p":
				if tableDepth > 0 && inCell {
					if cellBuf.Len() > 0 {
						cellBuf.WriteByte(' ')
					}
				} else if len(paraStack) > 0 {
					top := paraStack[len(paraStack)-1]
					paraStack = paraStack[:len(paraStack)-1]
					txt := strings.TrimSpace(top.buf.String())
					if txt != "" {
						kind := "para"
						if top.heading > 0 {
							kind = "heading"
						}
						blocks = append(blocks, docxBlock{kind: kind, headingLevel: top.heading, text: txt})
					}
				}
			}
		case xml.CharData:
			if inText {
				if inCell {
					cellBuf.Write(t)
				} else if len(paraStack) > 0 {
					paraStack[len(paraStack)-1].buf.Write(t)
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
	doc, err := newStyledGoPDF(false, maxPages, cjkFontPath)
	if err != nil {
		return nil, err
	}
	doc.addPage()
	doc.drawBanner(filename, 241, 245, 249, 15, 23, 42, 12)

	usableW := doc.usableW()
	for _, b := range blocks {
		if doc.pageCount() > maxPages {
			break
		}
		switch b.kind {
		case "heading":
			size := 13.5 - float64(min(max(b.headingLevel-1, 0), 3))*1.2
			doc.curY += 2.5
			if !doc.ensureSpace(10) {
				break
			}
			if b.headingLevel <= 2 {
				doc.pdf.AddOutlineWithPosition(doc.cleanText(truncatePDFCell(b.text, 80)))
			}
			doc.pdf.SetTextColor(15, 23, 42)
			doc.setFont(true, size)
			if !doc.writeWrapped(doc.marginL, usableW, 6.5, b.text) {
				break
			}
			if b.headingLevel <= 2 {
				doc.pdf.SetStrokeColor(203, 213, 225)
				doc.pdf.SetLineWidth(0.25)
				doc.pdf.Line(doc.marginL, doc.curY, doc.pageW-doc.marginR, doc.curY)
			}
			doc.curY += 1.5
		case "para":
			doc.pdf.SetTextColor(30, 41, 59)
			doc.setFont(false, 10)
			if !doc.writeWrapped(doc.marginL, usableW, 5.2, b.text) {
				break
			}
			doc.curY += 1.2
		case "table":
			renderPDFTable(doc, b.rows, usableW)
			doc.curY += 2.5
		case "image":
			renderPDFEmbeddedImage(doc, b.imgBytes, usableW, 105)
		}
	}
	return doc.output()
}

func renderPDFTable(doc *pdfDoc, rows [][]string, usableW float64) {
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
	rowH := 6.2
	doc.pdf.SetStrokeColor(203, 213, 225)
	doc.pdf.SetLineWidth(0.2)

	for rIdx, row := range rows {
		if !doc.ensureSpace(rowH) {
			break
		}
		isHeader := rIdx == 0
		if isHeader {
			doc.pdf.SetFillColor(226, 232, 240)
			doc.pdf.SetTextColor(15, 23, 42)
			doc.setFont(true, 8.5)
		} else {
			if rIdx%2 == 0 {
				doc.pdf.SetFillColor(248, 250, 252)
			} else {
				doc.pdf.SetFillColor(255, 255, 255)
			}
			doc.pdf.SetTextColor(30, 41, 59)
			doc.setFont(false, 8.5)
		}
		for c := 0; c < displayCols; c++ {
			cellX := doc.marginL + float64(c)*colW
			doc.pdf.RectFromUpperLeftWithStyle(cellX, doc.curY, colW, rowH, "FD")
			val := ""
			if c < len(row) {
				val = doc.cleanText(row[c])
			}
			val = truncatePDFCell(val, max(6, int(colW/2.4)))
			if val != "" {
				doc.drawCell(cellX+1.2, doc.curY, colW-2.4, rowH, val, gopdf.Left|gopdf.Middle)
			}
		}
		doc.curY += rowH
	}
}

func hasAlphaTransparency(img image.Image) bool {
	if op, ok := img.(interface{ Opaque() bool }); ok {
		return !op.Opaque()
	}
	return false
}

func renderPDFEmbeddedImage(doc *pdfDoc, raw []byte, maxW, maxH float64) {
	if len(raw) == 0 || doc.imgBudgetRem <= 0 {
		return
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return
	}
	if cfg.Width > maxPDFImageDim || cfg.Height > maxPDFImageDim || int64(cfg.Width)*int64(cfg.Height) > maxPDFImagePixels {
		return
	}

	var encoded []byte
	outW, outH := cfg.Width, cfg.Height

	// Direct JPEG pass-through avoids expensive decode + lossless PNG bloat for screenshots.
	if format == "jpeg" && cfg.Width <= 1600 && cfg.Height <= 1600 && len(raw) <= 2<<20 {
		encoded = raw
	} else {
		img, _, decErr := image.Decode(bytes.NewReader(raw))
		if decErr != nil {
			return
		}
		fitted := imaging.Fit(img, 1280, 960, imaging.Linear)
		b := fitted.Bounds()
		if b.Dx() <= 0 || b.Dy() <= 0 {
			return
		}
		outW, outH = b.Dx(), b.Dy()
		var buf bytes.Buffer
		if format == "png" && hasAlphaTransparency(fitted) {
			if err := png.Encode(&buf, fitted); err != nil {
				return
			}
		} else {
			if err := jpeg.Encode(&buf, fitted, &jpeg.Options{Quality: 82}); err != nil {
				return
			}
		}
		encoded = buf.Bytes()
	}

	if len(encoded) == 0 || int64(len(encoded)) > doc.imgBudgetRem {
		return
	}
	holder, err := gopdf.ImageHolderByBytes(encoded)
	if err != nil {
		return
	}

	wMM := maxW
	hMM := wMM * float64(outH) / float64(outW)
	if hMM > maxH {
		hMM = maxH
		wMM = hMM * float64(outW) / float64(outH)
	}
	if !doc.ensureSpace(hMM + 3) {
		return
	}
	if err := doc.pdf.ImageByHolder(holder, doc.marginL, doc.curY, &gopdf.Rect{W: wMM, H: hMM}); err != nil {
		return
	}
	doc.imgBudgetRem -= int64(len(encoded))
	doc.curY += hMM + 3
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
	doc, err := newStyledGoPDF(true, maxPages, cjkFontPath)
	if err != nil {
		return nil, err
	}
	usableW := doc.usableW()

	for _, sheet := range meta.Sheets {
		if !doc.addPage() {
			break
		}
		doc.pdf.AddOutlineWithPosition(doc.cleanText(truncatePDFCell(sheet.Name, 64)))
		header := fmt.Sprintf("%s  —  %s (%d x %d)", filename, sheet.Name, sheet.RowCount, sheet.ColCount)
		doc.drawBanner(header, 236, 253, 245, 6, 95, 70, 11)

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
			doc.setFont(false, 9.5)
			doc.pdf.SetTextColor(100, 116, 139)
			doc.writeWrapped(doc.marginL, usableW, 6, "(Empty worksheet)")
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
		renderPDFTable(doc, rows, usableW)
		if page.HasMore || sheet.Truncated {
			doc.curY += 2
			doc.setFont(false, 8.5)
			doc.pdf.SetTextColor(100, 116, 139)
			doc.writeWrapped(doc.marginL, usableW, 5.5, fmt.Sprintf("Showing first %d of %d rows (use Spreadsheet Grid view for full workbook)", len(page.Rows), sheet.RowCount))
		}
	}
	return doc.output()
}

func renderPresentationToPDF(data []byte, mimeType, filename string, maxPages int, cjkFontPath string) ([]byte, error) {
	slides, err := extractPresentationSlideCards(data, mimeType, filename)
	if err != nil || len(slides) == 0 {
		return nil, err
	}
	doc, err := newStyledGoPDF(true, maxPages, cjkFontPath)
	if err != nil {
		return nil, err
	}
	cardX, cardY := 14.0, 14.0
	cardW, cardH := doc.pageW-28.0, doc.pageH-28.0

	for idx, sl := range slides {
		if !doc.addPage() {
			break
		}
		// Slide outer card
		doc.pdf.SetFillColor(255, 255, 255)
		doc.pdf.SetStrokeColor(203, 213, 225)
		doc.pdf.SetLineWidth(0.3)
		doc.pdf.RectFromUpperLeftWithStyle(cardX, cardY, cardW, cardH, "FD")

		// Accent header band
		doc.pdf.SetFillColor(239, 246, 255)
		doc.pdf.RectFromUpperLeftWithStyle(cardX+0.2, cardY+0.2, cardW-0.4, 20, "F")

		title := strings.TrimSpace(sl.title)
		if title == "" {
			title = fmt.Sprintf("%s — Slide %d", filename, idx+1)
		}
		doc.pdf.AddOutlineWithPosition(doc.cleanText(truncatePDFCell(title, 80)))
		doc.pdf.SetTextColor(30, 58, 138)
		doc.setFont(true, 14)
		doc.drawCell(cardX+6, cardY+5, cardW-36, 10, doc.cleanText(truncatePDFCell(title, 80)), gopdf.Left|gopdf.Middle)

		doc.setFont(false, 9.5)
		doc.pdf.SetTextColor(100, 116, 139)
		doc.drawCell(cardX+cardW-30, cardY+5, 24, 10, fmt.Sprintf("%d / %d", idx+1, len(slides)), gopdf.Right|gopdf.Middle)

		// Body lines (clamped within slide card; no automatic overflow page inside slide mode)
		bodyMaxY := cardY + cardH - 12
		if strings.TrimSpace(sl.notes) != "" {
			bodyMaxY = cardY + cardH - 36
		}
		curY := cardY + 26
		doc.pdf.SetTextColor(30, 41, 59)
		doc.setFont(false, 10.5)
		for _, line := range sl.lines {
			if curY >= bodyMaxY-6 {
				break
			}
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || trimmed == title {
				continue
			}
			wrapped := doc.wrapText("• "+trimmed, cardW-16)
			for _, wl := range wrapped {
				if curY >= bodyMaxY-6 {
					break
				}
				doc.drawCell(cardX+8, curY, cardW-16, 6.2, wl, gopdf.Left|gopdf.Middle)
				curY += 6.2
			}
			curY += 1.0
		}

		// Speaker notes panel at bottom when present
		if notes := strings.TrimSpace(sl.notes); notes != "" {
			notesY := cardY + cardH - 30
			doc.pdf.SetFillColor(248, 250, 252)
			doc.pdf.SetStrokeColor(226, 232, 240)
			doc.pdf.SetLineWidth(0.2)
			doc.pdf.RectFromUpperLeftWithStyle(cardX+4, notesY, cardW-8, 26, "FD")
			doc.setFont(true, 8.5)
			doc.pdf.SetTextColor(71, 85, 105)
			doc.drawCell(cardX+7, notesY+2, cardW-14, 4.5, "Speaker Notes:", gopdf.Left|gopdf.Middle)
			doc.setFont(false, 8.5)
			noteLines := doc.wrapText(truncatePDFCell(notes, 320), cardW-14)
			ny := notesY + 7.2
			for _, nl := range noteLines {
				if ny+4.2 > notesY+25 {
					break
				}
				doc.drawCell(cardX+7, ny, cardW-14, 4.2, nl, gopdf.Left|gopdf.Middle)
				ny += 4.2
			}
		}
	}
	return doc.output()
}

func renderTextToPDF(filename, text string, maxPages int, cjkFontPath string) ([]byte, error) {
	doc, err := newStyledGoPDF(false, maxPages, cjkFontPath)
	if err != nil {
		return nil, err
	}
	doc.marginL, doc.marginR, doc.marginT, doc.marginB = 15, 15, 18, 18
	doc.addPage()

	title := strings.TrimSpace(filename)
	if title == "" {
		title = "Document Preview"
	}
	doc.pdf.SetTextColor(15, 23, 42)
	doc.setFont(true, 13)
	doc.writeWrapped(doc.marginL, doc.usableW(), 7, title)
	doc.curY += 3

	doc.pdf.SetTextColor(30, 41, 59)
	doc.setFont(false, 10)
	if strings.TrimSpace(text) == "" {
		text = "(No extractable text preview available)"
	}
	lines := strings.Split(text, "\n")
	for _, line := range lines {
		if maxPages > 0 && doc.pageCount() > maxPages {
			break
		}
		if line == "" {
			doc.curY += 3.5
			continue
		}
		if !doc.writeWrapped(doc.marginL, doc.usableW(), 5.2, line) {
			break
		}
	}
	return doc.output()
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
