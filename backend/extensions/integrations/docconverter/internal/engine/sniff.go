package engine

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/extrame/xls"
	"github.com/gabriel-vasile/mimetype"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/richardlehane/mscfb"
	xhtml "golang.org/x/net/html"
	"golang.org/x/text/encoding/simplifiedchinese"
)

func isZIPMagic(data []byte) bool {
	if len(data) >= 4 && data[0] == 'P' && data[1] == 'K' && data[2] == 0x03 && data[3] == 0x04 {
		return true
	}
	if len(data) >= 4 {
		m := mimetype.Detect(data)
		if m != nil && (m.Is("application/zip") || strings.Contains(m.String(), "openxmlformats")) {
			return true
		}
	}
	return false
}

func isHTMLOrXMLDocument(data []byte) bool {
	trimmed := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	trimmed = bytes.TrimSpace(trimmed)
	if len(trimmed) < 4 {
		return false
	}
	prefix := strings.ToLower(string(trimmed[:min(len(trimmed), 128)]))
	switch {
	case strings.HasPrefix(prefix, "<html"),
		strings.HasPrefix(prefix, "<!doctype html"),
		strings.HasPrefix(prefix, "<table"),
		strings.HasPrefix(prefix, "<head"),
		strings.HasPrefix(prefix, "<body"),
		strings.HasPrefix(prefix, "<?xml"),
		strings.HasPrefix(prefix, "<?mso-application"),
		strings.HasPrefix(prefix, "<workbook"),
		strings.HasPrefix(prefix, "<w:worddocument"),
		strings.HasPrefix(prefix, "<o:"):
		return true
	}
	m := mimetype.Detect(trimmed)
	if m != nil {
		ms := m.String()
		if strings.HasPrefix(ms, "text/html") || strings.HasPrefix(ms, "text/xml") || strings.HasPrefix(ms, "application/xml") {
			return true
		}
	}
	return false
}

func decodeTextWithGB18030Fallback(data []byte) string {
	trimmed := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if utf8.Valid(trimmed) {
		return string(trimmed)
	}
	if decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(trimmed); err == nil && len(decoded) > 0 {
		return string(decoded)
	}
	return string(trimmed)
}

func normalizeXLSString(s string) string {
	if s == "" || utf8.ValidString(s) {
		return s
	}
	if decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes([]byte(s)); err == nil && len(decoded) > 0 {
		return string(decoded)
	}
	return strings.ToValidUTF8(s, "")
}

// detectBIFF8Charset inspects the OLE2 Workbook/Book stream for a BIFF8 CODEPAGE (0x0042)
// record and maps legacy Windows codepages (such as CP936/GB18030) to a charset name.
func detectBIFF8Charset(data []byte) string {
	if len(data) < 8 {
		return "utf-8"
	}
	scanBIFF := func(stream []byte) (uint16, bool) {
		for off := 0; off+6 <= len(stream); {
			recID := binary.LittleEndian.Uint16(stream[off : off+2])
			recLen := int(binary.LittleEndian.Uint16(stream[off+2 : off+4]))
			if recID == 0x0042 && recLen == 2 && off+6 <= len(stream) {
				return binary.LittleEndian.Uint16(stream[off+4 : off+6]), true
			}
			// Guard against malformed zero-length or corrupt record stream jumps.
			next := off + 4 + recLen
			if next <= off || next > len(stream) {
				break
			}
			off = next
		}
		// Fallback byte-pattern search for CODEPAGE record (0x42, 0x00, 0x02, 0x00).
		if idx := bytes.Index(stream, []byte{0x42, 0x00, 0x02, 0x00}); idx >= 0 && idx+6 <= len(stream) {
			return binary.LittleEndian.Uint16(stream[idx+4 : idx+6]), true
		}
		return 0, false
	}

	var cp uint16
	var found bool
	if r, err := mscfb.New(bytes.NewReader(data)); err == nil {
		for entry, eErr := r.Next(); eErr == nil && entry != nil; entry, eErr = r.Next() {
			name := strings.ToLower(strings.TrimSpace(entry.Name))
			if name == "workbook" || name == "book" {
				buf, rErr := io.ReadAll(io.LimitReader(entry, 4<<20))
				if rErr == nil && len(buf) > 0 {
					cp, found = scanBIFF(buf)
				}
				break
			}
		}
	}
	if !found {
		cp, found = scanBIFF(data)
	}
	if !found {
		return "utf-8"
	}
	switch cp {
	case 936, 54936:
		return "gb18030"
	case 950:
		return "big5"
	case 932:
		return "shift_jis"
	case 949:
		return "euc-kr"
	case 1200, 1201, 65001:
		return "utf-8"
	default:
		return "utf-8"
	}
}

func openXLSWorkbook(data []byte) (*xls.WorkBook, error) {
	charset := detectBIFF8Charset(data)
	wb, err := xls.OpenReader(bytes.NewReader(data), charset)
	if (err != nil || wb == nil) && charset != "utf-8" {
		wb, err = xls.OpenReader(bytes.NewReader(data), "utf-8")
	}
	return wb, err
}

func extractHTMLOrXMLText(data []byte) string {
	decoded := decodeTextWithGB18030Fallback(data)
	// SpreadsheetML XML (<Workbook><Worksheet><Table><Row><Cell><Data>)
	lowerHead := strings.ToLower(decoded[:min(len(decoded), 512)])
	if strings.Contains(lowerHead, "spreadsheet") && strings.Contains(lowerHead, "<workbook") {
		if sheets, _ := parseSpreadsheetMLTables(decoded, 10000, 200); len(sheets) > 0 {
			var sb strings.Builder
			for _, sh := range sheets {
				if sb.Len() > 0 {
					sb.WriteString("\n\n")
				}
				sb.WriteString("# ")
				sb.WriteString(sh.name)
				sb.WriteByte('\n')
				for _, row := range sh.rows {
					line := strings.TrimSpace(strings.Join(row, "\t"))
					if line != "" {
						sb.WriteString(line)
						sb.WriteByte('\n')
					}
				}
			}
			return strings.TrimSpace(sb.String())
		}
	}

	root, err := xhtml.Parse(strings.NewReader(decoded))
	if err != nil {
		return strings.TrimSpace(decoded)
	}
	var sb strings.Builder
	var walk func(n *xhtml.Node, inCell bool)
	walk = func(n *xhtml.Node, inCell bool) {
		if n.Type == xhtml.ElementNode {
			switch strings.ToLower(n.Data) {
			case "script", "style", "head", "title", "meta", "link":
				return
			case "td", "th":
				if sb.Len() > 0 && !strings.HasSuffix(sb.String(), "\n") && !strings.HasSuffix(sb.String(), "\t") {
					sb.WriteByte('\t')
				}
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c, true)
				}
				return
			case "tr", "p", "div", "li", "h1", "h2", "h3", "h4", "h5", "h6", "br":
				if sb.Len() > 0 && !strings.HasSuffix(sb.String(), "\n") {
					sb.WriteByte('\n')
				}
			}
		}
		if n.Type == xhtml.TextNode {
			txt := strings.TrimSpace(n.Data)
			if txt != "" {
				if sb.Len() > 0 && !strings.HasSuffix(sb.String(), "\n") && !strings.HasSuffix(sb.String(), "\t") && !strings.HasSuffix(sb.String(), " ") {
					sb.WriteByte(' ')
				}
				sb.WriteString(txt)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, inCell)
		}
		if n.Type == xhtml.ElementNode {
			switch strings.ToLower(n.Data) {
			case "tr", "p", "div", "li", "h1", "h2", "h3", "h4", "h5", "h6":
				if sb.Len() > 0 && !strings.HasSuffix(sb.String(), "\n") {
					sb.WriteByte('\n')
				}
			}
		}
	}
	walk(root, false)
	return strings.TrimSpace(sb.String())
}

type htmlSheet struct {
	name string
	rows [][]string
}

func parseSpreadsheetMLTables(decoded string, maxRows, maxCols int) ([]htmlSheet, bool) {
	dec := xml.NewDecoder(strings.NewReader(decoded))
	var sheets []htmlSheet
	var curSheet *htmlSheet
	var curRow []string
	inRow := false
	inCell := false
	inData := false
	var cellBuf strings.Builder
	truncated := false

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch strings.ToLower(t.Name.Local) {
			case "worksheet":
				name := fmt.Sprintf("Sheet%d", len(sheets)+1)
				for _, a := range t.Attr {
					if strings.EqualFold(a.Name.Local, "name") && strings.TrimSpace(a.Value) != "" {
						name = strings.TrimSpace(a.Value)
					}
				}
				sheets = append(sheets, htmlSheet{name: name})
				curSheet = &sheets[len(sheets)-1]
			case "row":
				if curSheet != nil {
					inRow = true
					curRow = nil
				}
			case "cell":
				if inRow {
					inCell = true
					cellBuf.Reset()
				}
			case "data":
				if inCell {
					inData = true
				}
			}
		case xml.EndElement:
			switch strings.ToLower(t.Name.Local) {
			case "data":
				inData = false
			case "cell":
				if inCell {
					if len(curRow) < maxCols {
						curRow = append(curRow, strings.TrimSpace(cellBuf.String()))
					} else {
						truncated = true
					}
					inCell = false
				}
			case "row":
				if inRow && curSheet != nil {
					if len(curSheet.rows) < maxRows {
						curSheet.rows = append(curSheet.rows, curRow)
					} else {
						truncated = true
					}
					inRow = false
				}
			case "worksheet":
				curSheet = nil
			}
		case xml.CharData:
			if inData {
				cellBuf.Write(t)
			}
		}
	}
	return sheets, truncated
}

func parseHTMLSpreadsheetTables(data []byte, maxRows, maxCols int) ([]htmlSheet, bool, error) {
	decoded := decodeTextWithGB18030Fallback(data)
	lowerHead := strings.ToLower(decoded[:min(len(decoded), 512)])
	if strings.Contains(lowerHead, "spreadsheet") && strings.Contains(lowerHead, "<workbook") {
		if sheets, trunc := parseSpreadsheetMLTables(decoded, maxRows, maxCols); len(sheets) > 0 {
			return sheets, trunc, nil
		}
	}

	root, err := xhtml.Parse(strings.NewReader(decoded))
	if err != nil {
		return nil, false, fmt.Errorf("%w: %v", docpreview.ErrCorruptedArchive, err)
	}
	var sheets []htmlSheet
	truncated := false

	var collectText func(n *xhtml.Node, sb *strings.Builder)
	collectText = func(n *xhtml.Node, sb *strings.Builder) {
		if n.Type == xhtml.ElementNode && (strings.EqualFold(n.Data, "script") || strings.EqualFold(n.Data, "style")) {
			return
		}
		if n.Type == xhtml.TextNode {
			sb.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			collectText(c, sb)
		}
	}

	var findTables func(n *xhtml.Node)
	findTables = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && strings.EqualFold(n.Data, "table") {
			sh := htmlSheet{name: fmt.Sprintf("Sheet%d", len(sheets)+1)}
			var walkRows func(node *xhtml.Node)
			walkRows = func(node *xhtml.Node) {
				if node.Type == xhtml.ElementNode && strings.EqualFold(node.Data, "tr") {
					if len(sh.rows) >= maxRows {
						truncated = true
						return
					}
					var row []string
					for cell := node.FirstChild; cell != nil; cell = cell.NextSibling {
						if cell.Type == xhtml.ElementNode && (strings.EqualFold(cell.Data, "td") || strings.EqualFold(cell.Data, "th")) {
							if len(row) >= maxCols {
								truncated = true
								break
							}
							var cb strings.Builder
							collectText(cell, &cb)
							row = append(row, strings.TrimSpace(cb.String()))
						}
					}
					if len(row) > 0 {
						sh.rows = append(sh.rows, row)
					}
					return
				}
				for c := node.FirstChild; c != nil; c = c.NextSibling {
					walkRows(c)
				}
			}
			walkRows(n)
			if len(sh.rows) > 0 {
				sheets = append(sheets, sh)
			}
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			findTables(c)
		}
	}
	findTables(root)
	if len(sheets) == 0 {
		return nil, false, docpreview.ErrCorruptedArchive
	}
	return sheets, truncated, nil
}

func inspectHTMLSpreadsheetMeta(data []byte, maxRows, maxCols int) (docpreview.SpreadsheetMeta, error) {
	sheets, truncated, err := parseHTMLSpreadsheetTables(data, maxRows, maxCols)
	if err != nil {
		return docpreview.SpreadsheetMeta{}, err
	}
	out := docpreview.SpreadsheetMeta{
		Format:      "xls",
		TotalSheets: len(sheets),
		Sheets:      make([]docpreview.SheetInfo, 0, len(sheets)),
	}
	for i, sh := range sheets {
		colCount := 0
		for _, r := range sh.rows {
			if len(r) > colCount {
				colCount = len(r)
			}
		}
		out.Sheets = append(out.Sheets, docpreview.SheetInfo{
			Index:     i,
			Name:      sh.name,
			RowCount:  len(sh.rows),
			ColCount:  colCount,
			Truncated: truncated,
		})
	}
	return out, nil
}

func readHTMLSpreadsheetRows(req docpreview.SpreadsheetRowsRequest) (docpreview.SpreadsheetRowsPage, error) {
	sheets, truncated, err := parseHTMLSpreadsheetTables(req.Data, req.MaxRowsPerSheet, req.MaxCols)
	if err != nil {
		return docpreview.SpreadsheetRowsPage{}, err
	}
	if req.SheetIndex < 0 || req.SheetIndex >= len(sheets) {
		return docpreview.SpreadsheetRowsPage{}, fmt.Errorf("spreadsheet sheet %d not found: %w", req.SheetIndex, fs.ErrNotExist)
	}
	sh := sheets[req.SheetIndex]
	colCount := 0
	for _, r := range sh.rows {
		if len(r) > colCount {
			colCount = len(r)
		}
	}
	return paginatePlainRows(req, sh.name, sh.rows, colCount, truncated), nil
}

func buildHTMLSpreadsheetSnapshot(data []byte, maxRows, maxCols int) (*docpreview.SpreadsheetSnapshot, error) {
	sheets, truncated, err := parseHTMLSpreadsheetTables(data, maxRows, maxCols)
	if err != nil {
		return nil, err
	}
	snap := &docpreview.SpreadsheetSnapshot{
		Version:         1,
		Format:          "xls",
		TotalSheets:     len(sheets),
		MaxRowsPerSheet: maxRows,
		MaxCols:         maxCols,
		Sheets:          make([]docpreview.SpreadsheetSheetSnapshot, 0, len(sheets)),
	}
	for i, sh := range sheets {
		colCount := 0
		rowsOut := make([]docpreview.SpreadsheetRow, 0, len(sh.rows))
		for rIdx, r := range sh.rows {
			if len(r) > colCount {
				colCount = len(r)
			}
			cells := make([]docpreview.SpreadsheetCell, 0, len(r))
			for cIdx, v := range r {
				if v == "" {
					continue
				}
				cellType := "string"
				if _, nErr := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(v), ",", ""), 64); nErr == nil {
					cellType = "number"
				}
				cells = append(cells, docpreview.SpreadsheetCell{Col: cIdx, Value: v, Type: cellType})
			}
			rowsOut = append(rowsOut, docpreview.SpreadsheetRow{RowNumber: rIdx + 1, Cells: cells})
		}
		snap.Sheets = append(snap.Sheets, docpreview.SpreadsheetSheetSnapshot{
			Info: docpreview.SheetInfo{
				Index:     i,
				Name:      sh.name,
				RowCount:  len(sh.rows),
				ColCount:  colCount,
				Truncated: truncated,
			},
			Rows: rowsOut,
		})
	}
	return snap, nil
}
