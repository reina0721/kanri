package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/xuri/excelize/v2"
)

func (e *Engine) SupportsSpreadsheet(mimeType, filename string) bool {
	ext := cleanExt(filename)
	mt := cleanMIME(mimeType)
	switch ext {
	case ".xlsx", ".xlsm", ".xltx", ".xls", ".ods":
		return true
	}
	return strings.Contains(mt, "spreadsheetml") ||
		mt == "application/vnd.ms-excel" ||
		mt == "application/vnd.oasis.opendocument.spreadsheet"
}

func (e *Engine) InspectSpreadsheetMeta(_ context.Context, req docpreview.SpreadsheetMetaRequest) (meta docpreview.SpreadsheetMeta, retErr error) {
	defer recoverEnginePanic("InspectSpreadsheetMeta", &retErr)

	if len(req.Data) == 0 {
		return docpreview.SpreadsheetMeta{}, docpreview.ErrCorruptedArchive
	}
	if detectPasswordProtected(req.Data, req.MIMEType, req.Filename) {
		return docpreview.SpreadsheetMeta{}, docpreview.ErrPasswordProtected
	}
	maxRows := req.MaxRowsPerSheet
	if maxRows <= 0 {
		maxRows = 10000
	}
	maxCols := req.MaxCols
	if maxCols <= 0 {
		maxCols = 200
	}
	ext := cleanExt(req.Filename)
	mt := cleanMIME(req.MIMEType)

	switch {
	case ext == ".xlsx" || ext == ".xlsm" || ext == ".xltx" || strings.Contains(mt, "spreadsheetml"):
		return inspectXLSXSpreadsheetMeta(req.Data, req.HideHiddenSheets, maxRows, maxCols)
	case ext == ".xls" || mt == "application/vnd.ms-excel":
		if isZIPMagic(req.Data) {
			return inspectXLSXSpreadsheetMeta(req.Data, req.HideHiddenSheets, maxRows, maxCols)
		}
		if isHTMLOrXMLDocument(req.Data) {
			return inspectHTMLSpreadsheetMeta(req.Data, maxRows, maxCols)
		}
		return inspectXLSSpreadsheetMeta(req.Data, maxRows, maxCols)
	case ext == ".ods" || mt == "application/vnd.oasis.opendocument.spreadsheet":
		return inspectODSSpreadsheetMeta(req.Data, req.HideHiddenSheets, maxRows, maxCols)
	default:
		return docpreview.SpreadsheetMeta{}, docpreview.ErrUnsupportedFormat
	}
}

func (e *Engine) ReadSpreadsheetRows(_ context.Context, req docpreview.SpreadsheetRowsRequest) (page docpreview.SpreadsheetRowsPage, retErr error) {
	defer recoverEnginePanic("ReadSpreadsheetRows", &retErr)

	if len(req.Data) == 0 {
		return docpreview.SpreadsheetRowsPage{}, docpreview.ErrCorruptedArchive
	}
	if detectPasswordProtected(req.Data, req.MIMEType, req.Filename) {
		return docpreview.SpreadsheetRowsPage{}, docpreview.ErrPasswordProtected
	}
	if req.Offset < 0 {
		req.Offset = 0
	}
	if req.Limit <= 0 {
		req.Limit = 200
	}
	if req.Limit > 1000 {
		req.Limit = 1000
	}
	if req.MaxRowsPerSheet <= 0 {
		req.MaxRowsPerSheet = 10000
	}
	if req.MaxCols <= 0 {
		req.MaxCols = 200
	}
	ext := cleanExt(req.Filename)
	mt := cleanMIME(req.MIMEType)

	switch {
	case ext == ".xlsx" || ext == ".xlsm" || ext == ".xltx" || strings.Contains(mt, "spreadsheetml"):
		return readXLSXRows(req)
	case ext == ".xls" || mt == "application/vnd.ms-excel":
		if isZIPMagic(req.Data) {
			return readXLSXRows(req)
		}
		if isHTMLOrXMLDocument(req.Data) {
			return readHTMLSpreadsheetRows(req)
		}
		return readXLSRows(req)
	case ext == ".ods" || mt == "application/vnd.oasis.opendocument.spreadsheet":
		return readODSRows(req)
	default:
		return docpreview.SpreadsheetRowsPage{}, docpreview.ErrUnsupportedFormat
	}
}

func inspectXLSXSpreadsheetMeta(data []byte, hideHidden bool, maxRows, maxCols int) (docpreview.SpreadsheetMeta, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "encrypt") || strings.Contains(lower, "password") {
			return docpreview.SpreadsheetMeta{}, docpreview.ErrPasswordProtected
		}
		return docpreview.SpreadsheetMeta{}, fmt.Errorf("%w: %v", docpreview.ErrCorruptedArchive, err)
	}
	defer func() {
		// Release excelize workbook resources after inspecting sheet metadata.
		_ = f.Close()
	}()

	allSheets := f.GetSheetList()
	out := docpreview.SpreadsheetMeta{
		Format:      "xlsx",
		TotalSheets: len(allSheets),
		Sheets:      make([]docpreview.SheetInfo, 0, len(allSheets)),
	}
	visibleIdx := 0
	for _, name := range allSheets {
		vis, _ := f.GetSheetVisible(name)
		hidden := !vis
		if hidden {
			out.HiddenSheetCount++
			if hideHidden {
				continue
			}
		}
		rows, _ := f.GetRows(name)
		rawRowCount := len(rows)
		truncated := rawRowCount > maxRows
		rowCount := min(rawRowCount, maxRows)
		colCount := 0
		for i := 0; i < rowCount; i++ {
			if len(rows[i]) > colCount {
				colCount = len(rows[i])
			}
		}
		if colCount > maxCols {
			colCount = maxCols
			truncated = true
		}
		var frozen docpreview.FrozenPane
		if panes, pErr := f.GetPanes(name); pErr == nil && panes.Freeze {
			frozen.Rows = panes.YSplit
			frozen.Cols = panes.XSplit
		}
		var merges []docpreview.MergedRange
		if mcList, mErr := f.GetMergeCells(name); mErr == nil {
			for _, mc := range mcList {
				sc, sr, e1 := excelize.CellNameToCoordinates(mc.GetStartAxis())
				ec, er, e2 := excelize.CellNameToCoordinates(mc.GetEndAxis())
				if e1 == nil && e2 == nil && sr >= 1 && sc >= 1 && sr-1 < maxRows && sc-1 < maxCols {
					merges = append(merges, docpreview.MergedRange{
						StartRow: sr - 1,
						StartCol: sc - 1,
						EndRow:   min(er-1, maxRows-1),
						EndCol:   min(ec-1, maxCols-1),
					})
				}
			}
		}
		colWidths := make([]float64, 0, min(colCount, 60))
		for c := 1; c <= min(colCount, 60); c++ {
			colName, err := excelize.ColumnNumberToName(c)
			if err != nil {
				break
			}
			w, wErr := f.GetColWidth(name, colName)
			if wErr != nil || w <= 0 {
				w = 12
			}
			colWidths = append(colWidths, w)
		}
		out.Sheets = append(out.Sheets, docpreview.SheetInfo{
			Index:        visibleIdx,
			Name:         name,
			Hidden:       hidden,
			RowCount:     rowCount,
			ColCount:     colCount,
			Truncated:    truncated,
			Frozen:       frozen,
			MergedRanges: merges,
			ColWidths:    colWidths,
		})
		visibleIdx++
	}
	if hideHidden {
		out.TotalSheets = len(out.Sheets)
	}
	return out, nil
}

type cachedCellStyle struct {
	bold  bool
	align string
	bg    string
	fg    string
}

func readXLSXRows(req docpreview.SpreadsheetRowsRequest) (docpreview.SpreadsheetRowsPage, error) {
	f, err := excelize.OpenReader(bytes.NewReader(req.Data))
	if err != nil {
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "encrypt") || strings.Contains(lower, "password") {
			return docpreview.SpreadsheetRowsPage{}, docpreview.ErrPasswordProtected
		}
		return docpreview.SpreadsheetRowsPage{}, fmt.Errorf("%w: %v", docpreview.ErrCorruptedArchive, err)
	}
	defer func() {
		// Release excelize workbook resources after reading row window.
		_ = f.Close()
	}()

	visibleSheets := make([]string, 0)
	for _, name := range f.GetSheetList() {
		vis, _ := f.GetSheetVisible(name)
		if req.HideHiddenSheets && !vis {
			continue
		}
		visibleSheets = append(visibleSheets, name)
	}
	if req.SheetIndex < 0 || req.SheetIndex >= len(visibleSheets) {
		return docpreview.SpreadsheetRowsPage{}, fmt.Errorf("spreadsheet sheet %d not found: %w", req.SheetIndex, fs.ErrNotExist)
	}
	sheetName := visibleSheets[req.SheetIndex]
	rawRows, err := f.GetRows(sheetName)
	if err != nil {
		return docpreview.SpreadsheetRowsPage{}, err
	}
	truncated := len(rawRows) > req.MaxRowsPerSheet
	totalRows := min(len(rawRows), req.MaxRowsPerSheet)
	colCount := 0
	for i := 0; i < totalRows; i++ {
		if len(rawRows[i]) > colCount {
			colCount = len(rawRows[i])
		}
	}
	if colCount > req.MaxCols {
		colCount = req.MaxCols
		truncated = true
	}

	needle := strings.ToLower(strings.TrimSpace(req.Query))
	matchedIndices := make([]int, 0, totalRows)
	for rIdx := 0; rIdx < totalRows; rIdx++ {
		row := rawRows[rIdx]
		if needle == "" {
			matchedIndices = append(matchedIndices, rIdx)
			continue
		}
		if req.FilterCol >= 0 {
			if req.FilterCol < len(row) && strings.Contains(strings.ToLower(row[req.FilterCol]), needle) {
				matchedIndices = append(matchedIndices, rIdx)
			}
			continue
		}
		for cIdx := 0; cIdx < min(len(row), req.MaxCols); cIdx++ {
			if strings.Contains(strings.ToLower(row[cIdx]), needle) {
				matchedIndices = append(matchedIndices, rIdx)
				break
			}
		}
	}

	matchedTotal := len(matchedIndices)
	start := min(req.Offset, matchedTotal)
	end := min(start+req.Limit, matchedTotal)
	styleCache := make(map[int]cachedCellStyle)

	resolveStyle := func(styleID int) cachedCellStyle {
		if styleID <= 0 {
			return cachedCellStyle{}
		}
		if st, ok := styleCache[styleID]; ok {
			return st
		}
		var out cachedCellStyle
		if s, err := f.GetStyle(styleID); err == nil && s != nil {
			if s.Font != nil {
				out.bold = s.Font.Bold
				if color := normalizeExcelHexColor(s.Font.Color); color != "" {
					out.fg = color
				}
			}
			if s.Alignment != nil && s.Alignment.Horizontal != "" {
				out.align = strings.ToLower(s.Alignment.Horizontal)
			}
			if s.Fill.Type == "pattern" && len(s.Fill.Color) > 0 {
				if color := normalizeExcelHexColor(s.Fill.Color[0]); color != "" {
					out.bg = color
				}
			}
		}
		styleCache[styleID] = out
		return out
	}

	outRows := make([]docpreview.SpreadsheetRow, 0, end-start)
	for _, rIdx := range matchedIndices[start:end] {
		row := rawRows[rIdx]
		limitCols := min(len(row), req.MaxCols)
		cells := make([]docpreview.SpreadsheetCell, 0, limitCols)
		for cIdx := 0; cIdx < limitCols; cIdx++ {
			val := row[cIdx]
			axis, aErr := excelize.CoordinatesToCellName(cIdx+1, rIdx+1)
			var formula string
			var st cachedCellStyle
			if aErr == nil {
				if !req.HideFormulas {
					if fm, fErr := f.GetCellFormula(sheetName, axis); fErr == nil && strings.TrimSpace(fm) != "" {
						formula = "=" + strings.TrimPrefix(strings.TrimSpace(fm), "=")
					}
				}
				if sid, sErr := f.GetCellStyle(sheetName, axis); sErr == nil && sid > 0 {
					st = resolveStyle(sid)
				}
			}
			if val == "" && formula == "" && !st.bold && st.bg == "" {
				continue
			}
			cellType := "string"
			if _, nErr := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(val), ",", ""), 64); nErr == nil && strings.TrimSpace(val) != "" {
				cellType = "number"
			}
			cells = append(cells, docpreview.SpreadsheetCell{
				Col:     cIdx,
				Value:   val,
				Formula: formula,
				Align:   st.align,
				Bold:    st.bold,
				BgColor: st.bg,
				FgColor: st.fg,
				Type:    cellType,
			})
		}
		outRows = append(outRows, docpreview.SpreadsheetRow{
			RowNumber: rIdx + 1,
			Cells:     cells,
		})
	}

	return docpreview.SpreadsheetRowsPage{
		SheetIndex:  req.SheetIndex,
		SheetName:   sheetName,
		Offset:      start,
		Limit:       req.Limit,
		TotalRows:   totalRows,
		MatchedRows: matchedTotal,
		ColCount:    colCount,
		HasMore:     end < matchedTotal,
		Truncated:   truncated,
		Rows:        outRows,
	}, nil
}

func normalizeExcelHexColor(raw string) string {
	clean := strings.TrimPrefix(strings.TrimSpace(raw), "#")
	if len(clean) == 8 {
		// ARGB -> RGB
		clean = clean[2:]
	}
	if len(clean) != 6 {
		return ""
	}
	for _, r := range clean {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return ""
		}
	}
	return "#" + strings.ToUpper(clean)
}

func inspectXLSSpreadsheetMeta(data []byte, maxRows, maxCols int) (out docpreview.SpreadsheetMeta, retErr error) {
	defer func() {
		if r := recover(); r != nil {
			retErr = fmt.Errorf("%w: legacy xls metadata parser recovered", docpreview.ErrCorruptedArchive)
		}
	}()
	wb, err := openXLSWorkbook(data)
	if err != nil || wb == nil {
		return docpreview.SpreadsheetMeta{}, fmt.Errorf("%w: %v", docpreview.ErrCorruptedArchive, err)
	}
	out = docpreview.SpreadsheetMeta{
		Format:      "xls",
		TotalSheets: wb.NumSheets(),
		Sheets:      make([]docpreview.SheetInfo, 0, wb.NumSheets()),
	}
	for i := 0; i < wb.NumSheets(); i++ {
		sheet := wb.GetSheet(i)
		if sheet == nil {
			continue
		}
		rawRows := int(sheet.MaxRow) + 1
		truncated := rawRows > maxRows
		rowCount := min(rawRows, maxRows)
		colCount := 0
		for r := 0; r < rowCount; r++ {
			if row := sheet.Row(r); row != nil && row.LastCol() > colCount {
				colCount = row.LastCol()
			}
		}
		if colCount > maxCols {
			colCount = maxCols
			truncated = true
		}
		out.Sheets = append(out.Sheets, docpreview.SheetInfo{
			Index:     len(out.Sheets),
			Name:      normalizeXLSString(sheet.Name),
			RowCount:  rowCount,
			ColCount:  colCount,
			Truncated: truncated,
		})
	}
	out.TotalSheets = len(out.Sheets)
	return out, nil
}

func readXLSRows(req docpreview.SpreadsheetRowsRequest) (out docpreview.SpreadsheetRowsPage, retErr error) {
	defer func() {
		if r := recover(); r != nil {
			retErr = fmt.Errorf("%w: legacy xls row parser recovered", docpreview.ErrCorruptedArchive)
		}
	}()
	wb, err := openXLSWorkbook(req.Data)
	if err != nil || wb == nil {
		return docpreview.SpreadsheetRowsPage{}, fmt.Errorf("%w: %v", docpreview.ErrCorruptedArchive, err)
	}
	if req.SheetIndex < 0 || req.SheetIndex >= wb.NumSheets() {
		return docpreview.SpreadsheetRowsPage{}, fmt.Errorf("spreadsheet sheet %d not found: %w", req.SheetIndex, fs.ErrNotExist)
	}
	sheet := wb.GetSheet(req.SheetIndex)
	if sheet == nil {
		return docpreview.SpreadsheetRowsPage{}, fmt.Errorf("spreadsheet sheet %d not found: %w", req.SheetIndex, fs.ErrNotExist)
	}
	rawRowCount := int(sheet.MaxRow) + 1
	truncated := rawRowCount > req.MaxRowsPerSheet
	totalRows := min(rawRowCount, req.MaxRowsPerSheet)
	colCount := 0
	allRows := make([][]string, 0, totalRows)
	for r := 0; r < totalRows; r++ {
		row := sheet.Row(r)
		if row == nil {
			allRows = append(allRows, nil)
			continue
		}
		lc := min(row.LastCol(), req.MaxCols)
		if lc > colCount {
			colCount = lc
		}
		cells := make([]string, lc)
		for c := 0; c < lc; c++ {
			cells[c] = strings.TrimSpace(normalizeXLSString(row.Col(c)))
		}
		allRows = append(allRows, cells)
	}
	return paginatePlainRows(req, normalizeXLSString(sheet.Name), allRows, colCount, truncated), nil
}

type odsSheetData struct {
	name   string
	rows   [][]string
	merges []docpreview.MergedRange
}

func parseODSSheets(data []byte, maxRows, maxCols int) ([]odsSheetData, bool, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, false, fmt.Errorf("%w: %v", docpreview.ErrCorruptedArchive, err)
	}
	var contentFile *zip.File
	for _, f := range zr.File {
		if f.Name == "content.xml" {
			contentFile = f
			break
		}
	}
	if contentFile == nil {
		return nil, false, docpreview.ErrCorruptedArchive
	}
	rc, err := contentFile.Open()
	if err != nil {
		return nil, false, err
	}
	defer func() {
		// Release zip entry reader after parsing ODS workbook.
		_ = rc.Close()
	}()
	dec := xml.NewDecoder(io.LimitReader(rc, 32<<20))
	var sheets []odsSheetData
	var curSheet *odsSheetData
	var curRow []string
	var cellBuf strings.Builder
	inCell := false
	cellRepeat := 1
	colSpan := 1
	rowSpan := 1
	truncated := false

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, false, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "table":
				name := fmt.Sprintf("Sheet%d", len(sheets)+1)
				for _, a := range t.Attr {
					if a.Name.Local == "name" && strings.TrimSpace(a.Value) != "" {
						name = strings.TrimSpace(a.Value)
					}
				}
				sheets = append(sheets, odsSheetData{name: name})
				curSheet = &sheets[len(sheets)-1]
			case "table-row":
				curRow = nil
			case "table-cell", "covered-table-cell":
				inCell = true
				cellBuf.Reset()
				cellRepeat = 1
				colSpan = 1
				rowSpan = 1
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "number-columns-repeated":
						if v, err := strconv.Atoi(a.Value); err == nil && v > 0 {
							cellRepeat = v
						}
					case "number-columns-spanned":
						if v, err := strconv.Atoi(a.Value); err == nil && v > 1 {
							colSpan = v
						}
					case "number-rows-spanned":
						if v, err := strconv.Atoi(a.Value); err == nil && v > 1 {
							rowSpan = v
						}
					}
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "table-cell", "covered-table-cell":
				if inCell && curSheet != nil {
					val := strings.TrimSpace(cellBuf.String())
					// Cap excessive trailing blank cell repeats common in ODS files.
					rep := cellRepeat
					if val == "" && rep > 16 {
						rep = 0
					}
					if colSpan > 1 || rowSpan > 1 {
						r0 := len(curSheet.rows)
						c0 := len(curRow)
						if r0 < maxRows && c0 < maxCols {
							curSheet.merges = append(curSheet.merges, docpreview.MergedRange{
								StartRow: r0,
								StartCol: c0,
								EndRow:   min(r0+rowSpan-1, maxRows-1),
								EndCol:   min(c0+colSpan-1, maxCols-1),
							})
						}
					}
					for k := 0; k < rep && len(curRow) < maxCols; k++ {
						curRow = append(curRow, val)
					}
				}
				inCell = false
			case "table-row":
				if curSheet != nil && len(curRow) > 0 {
					if len(curSheet.rows) < maxRows {
						curSheet.rows = append(curSheet.rows, curRow)
					} else {
						truncated = true
					}
				}
			case "table":
				curSheet = nil
			}
		case xml.CharData:
			if inCell {
				cellBuf.Write(t)
			}
		}
	}
	return sheets, truncated, nil
}

func inspectODSSpreadsheetMeta(data []byte, _ bool, maxRows, maxCols int) (docpreview.SpreadsheetMeta, error) {
	sheets, truncated, err := parseODSSheets(data, maxRows, maxCols)
	if err != nil {
		return docpreview.SpreadsheetMeta{}, err
	}
	out := docpreview.SpreadsheetMeta{
		Format:      "ods",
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
			Index:        i,
			Name:         sh.name,
			RowCount:     len(sh.rows),
			ColCount:     colCount,
			Truncated:    truncated,
			MergedRanges: sh.merges,
		})
	}
	return out, nil
}

func readODSRows(req docpreview.SpreadsheetRowsRequest) (docpreview.SpreadsheetRowsPage, error) {
	sheets, truncated, err := parseODSSheets(req.Data, req.MaxRowsPerSheet, req.MaxCols)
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

func paginatePlainRows(req docpreview.SpreadsheetRowsRequest, sheetName string, allRows [][]string, colCount int, truncated bool) docpreview.SpreadsheetRowsPage {
	needle := strings.ToLower(strings.TrimSpace(req.Query))
	matched := make([]int, 0, len(allRows))
	for i, row := range allRows {
		if needle == "" {
			matched = append(matched, i)
			continue
		}
		if req.FilterCol >= 0 {
			if req.FilterCol < len(row) && strings.Contains(strings.ToLower(row[req.FilterCol]), needle) {
				matched = append(matched, i)
			}
			continue
		}
		for _, v := range row {
			if strings.Contains(strings.ToLower(v), needle) {
				matched = append(matched, i)
				break
			}
		}
	}
	start := min(req.Offset, len(matched))
	end := min(start+req.Limit, len(matched))
	rowsOut := make([]docpreview.SpreadsheetRow, 0, end-start)
	for _, rIdx := range matched[start:end] {
		row := allRows[rIdx]
		cells := make([]docpreview.SpreadsheetCell, 0, len(row))
		for cIdx, v := range row {
			if v == "" {
				continue
			}
			cells = append(cells, docpreview.SpreadsheetCell{Col: cIdx, Value: v})
		}
		rowsOut = append(rowsOut, docpreview.SpreadsheetRow{RowNumber: rIdx + 1, Cells: cells})
	}
	return docpreview.SpreadsheetRowsPage{
		SheetIndex:  req.SheetIndex,
		SheetName:   sheetName,
		Offset:      start,
		Limit:       req.Limit,
		TotalRows:   len(allRows),
		MatchedRows: len(matched),
		ColCount:    colCount,
		HasMore:     end < len(matched),
		Truncated:   truncated,
		Rows:        rowsOut,
	}
}

// BuildSpreadsheetSnapshot parses a workbook once into a reusable structured snapshot
// (including hidden sheets and formulas; callers project via MetaFromSpreadsheetSnapshot
// and QuerySpreadsheetSnapshot to enforce per-viewer DLP policies without re-parsing).
func (e *Engine) BuildSpreadsheetSnapshot(_ context.Context, req docpreview.SpreadsheetMetaRequest) (snap *docpreview.SpreadsheetSnapshot, retErr error) {
	defer recoverEnginePanic("BuildSpreadsheetSnapshot", &retErr)

	if len(req.Data) == 0 {
		return nil, docpreview.ErrCorruptedArchive
	}
	if detectPasswordProtected(req.Data, req.MIMEType, req.Filename) {
		return nil, docpreview.ErrPasswordProtected
	}
	maxRows := req.MaxRowsPerSheet
	if maxRows <= 0 {
		maxRows = 10000
	}
	maxCols := req.MaxCols
	if maxCols <= 0 {
		maxCols = 200
	}
	ext := cleanExt(req.Filename)
	mt := cleanMIME(req.MIMEType)
	switch {
	case ext == ".xlsx" || ext == ".xlsm" || ext == ".xltx" || strings.Contains(mt, "spreadsheetml"):
		return buildXLSXSnapshot(req.Data, maxRows, maxCols)
	case ext == ".xls" || mt == "application/vnd.ms-excel":
		if isZIPMagic(req.Data) {
			return buildXLSXSnapshot(req.Data, maxRows, maxCols)
		}
		if isHTMLOrXMLDocument(req.Data) {
			return buildHTMLSpreadsheetSnapshot(req.Data, maxRows, maxCols)
		}
		return buildXLSSnapshot(req.Data, maxRows, maxCols)
	case ext == ".ods" || mt == "application/vnd.oasis.opendocument.spreadsheet":
		return buildODSSnapshot(req.Data, maxRows, maxCols)
	default:
		return nil, docpreview.ErrUnsupportedFormat
	}
}

func buildXLSXSnapshot(data []byte, maxRows, maxCols int) (*docpreview.SpreadsheetSnapshot, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "encrypt") || strings.Contains(lower, "password") {
			return nil, docpreview.ErrPasswordProtected
		}
		return nil, fmt.Errorf("%w: %v", docpreview.ErrCorruptedArchive, err)
	}
	defer func() {
		// In-memory excelize reader already parsed; close error cannot alter extracted snapshot.
		_ = f.Close()
	}()

	allSheets := f.GetSheetList()
	snap := &docpreview.SpreadsheetSnapshot{
		Version:         1,
		Format:          "xlsx",
		TotalSheets:     len(allSheets),
		MaxRowsPerSheet: maxRows,
		MaxCols:         maxCols,
		Sheets:          make([]docpreview.SpreadsheetSheetSnapshot, 0, len(allSheets)),
	}
	styleCache := make(map[int]cachedCellStyle)
	resolveStyle := func(styleID int) cachedCellStyle {
		if styleID <= 0 {
			return cachedCellStyle{}
		}
		if st, ok := styleCache[styleID]; ok {
			return st
		}
		var out cachedCellStyle
		if s, err := f.GetStyle(styleID); err == nil && s != nil {
			if s.Font != nil {
				out.bold = s.Font.Bold
				if color := normalizeExcelHexColor(s.Font.Color); color != "" {
					out.fg = color
				}
			}
			if s.Alignment != nil && s.Alignment.Horizontal != "" {
				out.align = strings.ToLower(s.Alignment.Horizontal)
			}
			if s.Fill.Type == "pattern" && len(s.Fill.Color) > 0 {
				if color := normalizeExcelHexColor(s.Fill.Color[0]); color != "" {
					out.bg = color
				}
			}
		}
		styleCache[styleID] = out
		return out
	}

	for idx, name := range allSheets {
		vis, _ := f.GetSheetVisible(name)
		hidden := !vis
		if hidden {
			snap.HiddenSheetCount++
		}
		rawRows, _ := f.GetRows(name)
		truncated := len(rawRows) > maxRows
		rowCount := min(len(rawRows), maxRows)
		colCount := 0
		for i := 0; i < rowCount; i++ {
			if len(rawRows[i]) > colCount {
				colCount = len(rawRows[i])
			}
		}
		if colCount > maxCols {
			colCount = maxCols
			truncated = true
		}
		var frozen docpreview.FrozenPane
		if panes, pErr := f.GetPanes(name); pErr == nil && panes.Freeze {
			frozen.Rows = panes.YSplit
			frozen.Cols = panes.XSplit
		}
		var merges []docpreview.MergedRange
		if mcList, mErr := f.GetMergeCells(name); mErr == nil {
			for _, mc := range mcList {
				sc, sr, e1 := excelize.CellNameToCoordinates(mc.GetStartAxis())
				ec, er, e2 := excelize.CellNameToCoordinates(mc.GetEndAxis())
				if e1 == nil && e2 == nil && sr >= 1 && sc >= 1 && sr-1 < maxRows && sc-1 < maxCols {
					merges = append(merges, docpreview.MergedRange{
						StartRow: sr - 1,
						StartCol: sc - 1,
						EndRow:   min(er-1, maxRows-1),
						EndCol:   min(ec-1, maxCols-1),
					})
				}
			}
		}
		colWidths := make([]float64, 0, min(colCount, 60))
		for c := 1; c <= min(colCount, 60); c++ {
			colName, err := excelize.ColumnNumberToName(c)
			if err != nil {
				break
			}
			w, wErr := f.GetColWidth(name, colName)
			if wErr != nil || w <= 0 {
				w = 12
			}
			colWidths = append(colWidths, w)
		}

		rowsOut := make([]docpreview.SpreadsheetRow, 0, rowCount)
		for rIdx := 0; rIdx < rowCount; rIdx++ {
			row := rawRows[rIdx]
			limitCols := min(len(row), maxCols)
			cells := make([]docpreview.SpreadsheetCell, 0, limitCols)
			for cIdx := 0; cIdx < limitCols; cIdx++ {
				val := row[cIdx]
				axis, aErr := excelize.CoordinatesToCellName(cIdx+1, rIdx+1)
				var formula string
				var st cachedCellStyle
				if aErr == nil {
					if fm, fErr := f.GetCellFormula(name, axis); fErr == nil && strings.TrimSpace(fm) != "" {
						formula = "=" + strings.TrimPrefix(strings.TrimSpace(fm), "=")
					}
					if sid, sErr := f.GetCellStyle(name, axis); sErr == nil && sid > 0 {
						st = resolveStyle(sid)
					}
				}
				if val == "" && formula == "" && !st.bold && st.bg == "" {
					continue
				}
				cellType := "string"
				if _, nErr := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(val), ",", ""), 64); nErr == nil && strings.TrimSpace(val) != "" {
					cellType = "number"
				}
				cells = append(cells, docpreview.SpreadsheetCell{
					Col:     cIdx,
					Value:   val,
					Formula: formula,
					Align:   st.align,
					Bold:    st.bold,
					BgColor: st.bg,
					FgColor: st.fg,
					Type:    cellType,
				})
			}
			rowsOut = append(rowsOut, docpreview.SpreadsheetRow{
				RowNumber: rIdx + 1,
				Cells:     cells,
			})
		}

		snap.Sheets = append(snap.Sheets, docpreview.SpreadsheetSheetSnapshot{
			Info: docpreview.SheetInfo{
				Index:        idx,
				Name:         name,
				Hidden:       hidden,
				RowCount:     rowCount,
				ColCount:     colCount,
				Truncated:    truncated,
				Frozen:       frozen,
				MergedRanges: merges,
				ColWidths:    colWidths,
			},
			Rows: rowsOut,
		})
	}
	return snap, nil
}

func buildXLSSnapshot(data []byte, maxRows, maxCols int) (snap *docpreview.SpreadsheetSnapshot, retErr error) {
	defer func() {
		if r := recover(); r != nil {
			retErr = fmt.Errorf("%w: legacy xls snapshot parser recovered", docpreview.ErrCorruptedArchive)
		}
	}()
	wb, err := openXLSWorkbook(data)
	if err != nil || wb == nil {
		return nil, fmt.Errorf("%w: %v", docpreview.ErrCorruptedArchive, err)
	}
	snap = &docpreview.SpreadsheetSnapshot{
		Version:         1,
		Format:          "xls",
		TotalSheets:     wb.NumSheets(),
		MaxRowsPerSheet: maxRows,
		MaxCols:         maxCols,
		Sheets:          make([]docpreview.SpreadsheetSheetSnapshot, 0, wb.NumSheets()),
	}
	for i := 0; i < wb.NumSheets(); i++ {
		sheet := wb.GetSheet(i)
		if sheet == nil {
			continue
		}
		rawRows := int(sheet.MaxRow) + 1
		truncated := rawRows > maxRows
		rowCount := min(rawRows, maxRows)
		colCount := 0
		rowsOut := make([]docpreview.SpreadsheetRow, 0, rowCount)
		for r := 0; r < rowCount; r++ {
			row := sheet.Row(r)
			if row == nil {
				rowsOut = append(rowsOut, docpreview.SpreadsheetRow{RowNumber: r + 1})
				continue
			}
			lc := min(row.LastCol(), maxCols)
			if row.LastCol() > maxCols {
				truncated = true
			}
			if lc > colCount {
				colCount = lc
			}
			cells := make([]docpreview.SpreadsheetCell, 0, lc)
			for c := 0; c < lc; c++ {
				v := strings.TrimSpace(normalizeXLSString(row.Col(c)))
				if v == "" {
					continue
				}
				cells = append(cells, docpreview.SpreadsheetCell{Col: c, Value: v})
			}
			rowsOut = append(rowsOut, docpreview.SpreadsheetRow{RowNumber: r + 1, Cells: cells})
		}
		snap.Sheets = append(snap.Sheets, docpreview.SpreadsheetSheetSnapshot{
			Info: docpreview.SheetInfo{
				Index:     len(snap.Sheets),
				Name:      normalizeXLSString(sheet.Name),
				RowCount:  rowCount,
				ColCount:  colCount,
				Truncated: truncated,
			},
			Rows: rowsOut,
		})
	}
	snap.TotalSheets = len(snap.Sheets)
	return snap, nil
}

func buildODSSnapshot(data []byte, maxRows, maxCols int) (*docpreview.SpreadsheetSnapshot, error) {
	sheets, truncated, err := parseODSSheets(data, maxRows, maxCols)
	if err != nil {
		return nil, err
	}
	snap := &docpreview.SpreadsheetSnapshot{
		Version:         1,
		Format:          "ods",
		TotalSheets:     len(sheets),
		MaxRowsPerSheet: maxRows,
		MaxCols:         maxCols,
		Sheets:          make([]docpreview.SpreadsheetSheetSnapshot, 0, len(sheets)),
	}
	for i, sh := range sheets {
		colCount := 0
		rowsOut := make([]docpreview.SpreadsheetRow, 0, len(sh.rows))
		for rIdx, row := range sh.rows {
			if len(row) > colCount {
				colCount = len(row)
			}
			cells := make([]docpreview.SpreadsheetCell, 0, len(row))
			for cIdx, v := range row {
				if v == "" {
					continue
				}
				cells = append(cells, docpreview.SpreadsheetCell{Col: cIdx, Value: v})
			}
			rowsOut = append(rowsOut, docpreview.SpreadsheetRow{RowNumber: rIdx + 1, Cells: cells})
		}
		snap.Sheets = append(snap.Sheets, docpreview.SpreadsheetSheetSnapshot{
			Info: docpreview.SheetInfo{
				Index:        i,
				Name:         sh.name,
				RowCount:     len(sh.rows),
				ColCount:     colCount,
				Truncated:    truncated,
				MergedRanges: sh.merges,
			},
			Rows: rowsOut,
		})
	}
	return snap, nil
}
