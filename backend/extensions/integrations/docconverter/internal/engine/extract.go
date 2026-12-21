package engine

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	dpdf "github.com/dslipak/pdf"
	"github.com/emersion/go-message/mail"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/richardlehane/mscfb"
	"github.com/xuri/excelize/v2"
	xhtml "golang.org/x/net/html"
)

const maxExtractedRunes = 256 * 1024

// ExtractText extracts searchable UTF-8 plain text from PDF, OOXML (DOCX/XLSX/PPTX),
// ODF (ODT/ODS/ODP), RTF, legacy OLE2 Office (DOC/XLS/PPT/MSG), EML, EPUB,
// Markdown, code, and plain text files using pure-Go permissive libraries.
func ExtractText(data []byte, mimeType, filename string) (string, error) {
	if len(data) == 0 {
		return "", nil
	}
	ext := cleanExt(filename)
	mt := cleanMIME(mimeType)

	if detectPasswordProtected(data, mimeType, filename) {
		return "", docpreview.ErrPasswordProtected
	}

	switch {
	case ext == ".pdf" || mt == "application/pdf":
		return extractPDFText(data)
	case ext == ".xlsx" || ext == ".xlsm" || ext == ".xltx" || strings.Contains(mt, "spreadsheetml"):
		return extractXLSXText(data)
	case ext == ".xls" || mt == "application/vnd.ms-excel":
		if isZIPMagic(data) {
			return extractXLSXText(data)
		}
		if isHTMLOrXMLDocument(data) {
			return trimRunes(extractHTMLOrXMLText(data), maxExtractedRunes), nil
		}
		return extractXLSText(data)
	case ext == ".docx" || ext == ".docm" || ext == ".dotx" || strings.Contains(mt, "wordprocessingml"):
		return extractDOCXText(data)
	case ext == ".pptx" || ext == ".pptm" || ext == ".ppsx" || ext == ".potx" || strings.Contains(mt, "presentationml"):
		return extractPPTXText(data)
	case ext == ".odt" || mt == "application/vnd.oasis.opendocument.text":
		return extractODTText(data)
	case ext == ".ods" || mt == "application/vnd.oasis.opendocument.spreadsheet":
		return extractODSText(data)
	case ext == ".odp" || mt == "application/vnd.oasis.opendocument.presentation":
		return extractODPText(data)
	case ext == ".rtf" || mt == "application/rtf" || mt == "text/rtf":
		return extractRTFText(data), nil
	case ext == ".doc" || mt == "application/msword":
		if isZIPMagic(data) {
			return extractDOCXText(data)
		}
		if isHTMLOrXMLDocument(data) {
			return trimRunes(extractHTMLOrXMLText(data), maxExtractedRunes), nil
		}
		if bytes.HasPrefix(bytes.TrimSpace(data), []byte("{\\rtf")) {
			return extractRTFText(data), nil
		}
		return extractLegacyOLEText(data, "worddocument")
	case ext == ".ppt" || mt == "application/vnd.ms-powerpoint":
		return extractLegacyOLEText(data, "powerpoint document")
	case ext == ".eml" || mt == "message/rfc822":
		return extractEMLText(data)
	case ext == ".msg" || mt == "application/vnd.ms-outlook":
		return extractMSGText(data)
	case ext == ".epub" || mt == "application/epub+zip":
		return extractEPUBText(data)
	case isPlainTextFormat(ext, mt):
		return trimRunes(string(data), maxExtractedRunes), nil
	default:
		if utf8.Valid(data) && !bytes.ContainsRune(data[:min(len(data), 4096)], 0) {
			return trimRunes(string(data), maxExtractedRunes), nil
		}
		return "", nil
	}
}

func isPlainTextFormat(ext, mt string) bool {
	if strings.HasPrefix(mt, "text/") || mt == "application/json" || mt == "application/xml" || mt == "application/yaml" {
		return true
	}
	switch ext {
	case ".md", ".markdown", ".mdx", ".txt", ".log", ".csv", ".tsv", ".json", ".yaml", ".yml",
		".toml", ".xml", ".html", ".htm", ".css", ".scss", ".sql", ".sh", ".ps1",
		".go", ".ts", ".tsx", ".js", ".jsx", ".py", ".rs", ".java", ".c", ".cpp", ".h", ".hpp", ".cs":
		return true
	default:
		return false
	}
}

func extractPDFText(data []byte) (string, error) {
	if len(data) == 0 {
		return "", nil
	}
	r, err := dpdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "encrypt") || strings.Contains(lower, "password") {
			return "", docpreview.ErrPasswordProtected
		}
		return "", err
	}
	var sb strings.Builder
	plain, err := r.GetPlainText()
	if err == nil && plain != nil {
		raw, rErr := io.ReadAll(io.LimitReader(plain, maxExtractedRunes*4))
		if rErr == nil && len(raw) > 0 {
			return trimRunes(strings.TrimSpace(string(raw)), maxExtractedRunes), nil
		}
	}
	total := r.NumPage()
	for i := 1; i <= total; i++ {
		p := r.Page(i)
		if p.V.IsNull() {
			continue
		}
		txt, pErr := p.GetPlainText(nil)
		if pErr != nil || txt == "" {
			continue
		}
		if sb.Len() > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(txt)
		if sb.Len() >= maxExtractedRunes*4 {
			break
		}
	}
	return trimRunes(strings.TrimSpace(sb.String()), maxExtractedRunes), nil
}

func extractXLSXText(data []byte) (string, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "encrypt") || strings.Contains(lower, "password") {
			return "", docpreview.ErrPasswordProtected
		}
		return "", fmt.Errorf("%w: %v", docpreview.ErrCorruptedArchive, err)
	}
	defer func() {
		// Release in-memory spreadsheet resources after text extraction finishes.
		_ = f.Close()
	}()
	var sb strings.Builder
	for _, sheet := range f.GetSheetList() {
		rows, err := f.GetRows(sheet)
		if err != nil {
			continue
		}
		if sb.Len() > 0 {
			sb.WriteString("\n\n")
		}
		sb.WriteString("# ")
		sb.WriteString(sheet)
		sb.WriteByte('\n')
		for _, row := range rows {
			line := strings.TrimSpace(strings.Join(row, "\t"))
			if line != "" {
				sb.WriteString(line)
				sb.WriteByte('\n')
			}
			if sb.Len() >= maxExtractedRunes*4 {
				return trimRunes(sb.String(), maxExtractedRunes), nil
			}
		}
	}
	return trimRunes(strings.TrimSpace(sb.String()), maxExtractedRunes), nil
}

func extractXLSText(data []byte) (out string, retErr error) {
	defer func() {
		if r := recover(); r != nil {
			retErr = fmt.Errorf("%w: legacy xls parser recovered", docpreview.ErrCorruptedArchive)
		}
	}()
	wb, err := openXLSWorkbook(data)
	if err != nil || wb == nil {
		return "", fmt.Errorf("%w: %v", docpreview.ErrCorruptedArchive, err)
	}
	var sb strings.Builder
	for i := 0; i < wb.NumSheets(); i++ {
		sheet := wb.GetSheet(i)
		if sheet == nil {
			continue
		}
		if sb.Len() > 0 {
			sb.WriteString("\n\n")
		}
		sb.WriteString("# ")
		sb.WriteString(normalizeXLSString(sheet.Name))
		sb.WriteByte('\n')
		maxRow := int(sheet.MaxRow)
		for r := 0; r <= maxRow; r++ {
			row := sheet.Row(r)
			if row == nil {
				continue
			}
			firstCol := row.FirstCol()
			lastCol := row.LastCol()
			if lastCol < firstCol {
				continue
			}
			cells := make([]string, 0, lastCol-firstCol+1)
			for c := firstCol; c <= lastCol; c++ {
				cells = append(cells, strings.TrimSpace(normalizeXLSString(row.Col(c))))
			}
			line := strings.TrimSpace(strings.Join(cells, "\t"))
			if line != "" {
				sb.WriteString(line)
				sb.WriteByte('\n')
			}
			if sb.Len() >= maxExtractedRunes*4 {
				return trimRunes(sb.String(), maxExtractedRunes), nil
			}
		}
	}
	return trimRunes(strings.TrimSpace(sb.String()), maxExtractedRunes), nil
}

func extractDOCXText(data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("%w: %v", docpreview.ErrCorruptedArchive, err)
	}
	var primary, headers, footers, notes, comments []*zip.File
	for _, f := range zr.File {
		switch {
		case f.Name == "word/document.xml":
			primary = append(primary, f)
		case strings.HasPrefix(f.Name, "word/header") && strings.HasSuffix(f.Name, ".xml"):
			headers = append(headers, f)
		case strings.HasPrefix(f.Name, "word/footer") && strings.HasSuffix(f.Name, ".xml"):
			footers = append(footers, f)
		case f.Name == "word/footnotes.xml" || f.Name == "word/endnotes.xml":
			notes = append(notes, f)
		case f.Name == "word/comments.xml":
			comments = append(comments, f)
		}
	}
	sortZipFilesByNumericSuffix(headers)
	sortZipFilesByNumericSuffix(footers)
	ordered := make([]*zip.File, 0, len(headers)+len(primary)+len(footers)+len(notes)+len(comments))
	ordered = append(ordered, headers...)
	ordered = append(ordered, primary...)
	ordered = append(ordered, notes...)
	ordered = append(ordered, comments...)
	ordered = append(ordered, footers...)

	var sb strings.Builder
	for _, f := range ordered {
		if sb.Len() > 0 && !strings.HasSuffix(sb.String(), "\n") {
			sb.WriteByte('\n')
		}
		if err := extractWordprocessingXML(f, &sb); err != nil {
			return "", err
		}
	}
	return trimRunes(strings.TrimSpace(sb.String()), maxExtractedRunes), nil
}

func extractWordprocessingXML(f *zip.File, sb *strings.Builder) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer func() {
		// Release zip entry reader after XML parsing completes.
		_ = rc.Close()
	}()
	dec := xml.NewDecoder(io.LimitReader(rc, 32<<20))
	inText := false
	inTableCell := false
	cellParaCount := 0
	cellCol := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "tr":
				cellCol = 0
			case "tc":
				inTableCell = true
				cellParaCount = 0
				if cellCol > 0 {
					sb.WriteByte('\t')
				}
				cellCol++
			case "p":
				if inTableCell {
					if cellParaCount > 0 {
						sb.WriteByte(' ')
					}
					cellParaCount++
				}
			case "t", "delText":
				inText = true
			case "tab":
				sb.WriteByte('\t')
			case "br", "cr":
				sb.WriteByte('\n')
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t", "delText":
				inText = false
			case "tc":
				inTableCell = false
			case "tr":
				sb.WriteByte('\n')
			case "p":
				if !inTableCell {
					sb.WriteByte('\n')
				}
			}
		case xml.CharData:
			if inText {
				sb.Write(t)
				if sb.Len() >= maxExtractedRunes*4 {
					return nil
				}
			}
		}
	}
}

func extractPPTXText(data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("%w: %v", docpreview.ErrCorruptedArchive, err)
	}
	slides := make([]*zip.File, 0)
	notesByNum := make(map[int]*zip.File)
	extraNotes := make([]*zip.File, 0)
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "ppt/slides/slide") && strings.HasSuffix(f.Name, ".xml") {
			slides = append(slides, f)
		} else if strings.HasPrefix(f.Name, "ppt/notesSlides/notesSlide") && strings.HasSuffix(f.Name, ".xml") {
			if n, ok := extractNumericSuffix(f.Name); ok {
				notesByNum[n] = f
			} else {
				extraNotes = append(extraNotes, f)
			}
		}
	}
	sortZipFilesByNumericSuffix(slides)
	var sb strings.Builder
	for idx, f := range slides {
		if sb.Len() > 0 {
			sb.WriteString("\n\n")
		}
		slideNum := idx + 1
		if n, ok := extractNumericSuffix(f.Name); ok {
			slideNum = n
		}
		fmt.Fprintf(&sb, "## Slide %d\n", idx+1)
		if err := extractOOXMLTextFile(f, &sb, "t", "p"); err != nil {
			return "", err
		}
		if nf, ok := notesByNum[slideNum]; ok {
			var noteBuf strings.Builder
			if err := extractOOXMLTextFile(nf, &noteBuf, "t", "p"); err == nil {
				if trimmed := strings.TrimSpace(noteBuf.String()); trimmed != "" {
					sb.WriteString("\n[Notes] ")
					sb.WriteString(trimmed)
					sb.WriteByte('\n')
				}
			}
		}
	}
	for _, nf := range extraNotes {
		var noteBuf strings.Builder
		if err := extractOOXMLTextFile(nf, &noteBuf, "t", "p"); err == nil {
			if trimmed := strings.TrimSpace(noteBuf.String()); trimmed != "" {
				sb.WriteString("\n[Notes] ")
				sb.WriteString(trimmed)
				sb.WriteByte('\n')
			}
		}
	}
	return trimRunes(strings.TrimSpace(sb.String()), maxExtractedRunes), nil
}

func extractNumericSuffix(name string) (int, bool) {
	base := strings.TrimSuffix(path.Base(name), path.Ext(name))
	i := len(base)
	for i > 0 && base[i-1] >= '0' && base[i-1] <= '9' {
		i--
	}
	if i == len(base) {
		return 0, false
	}
	n, err := strconv.Atoi(base[i:])
	return n, err == nil
}

func sortZipFilesByNumericSuffix(files []*zip.File) {
	slices.SortFunc(files, func(a, b *zip.File) int {
		na, oka := extractNumericSuffix(a.Name)
		nb, okb := extractNumericSuffix(b.Name)
		if oka && okb && na != nb {
			if na < nb {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
}

func extractODTText(data []byte) (string, error) {
	return extractODFContentXML(data, false)
}

func extractODSText(data []byte) (string, error) {
	return extractODFContentXML(data, true)
}

func extractODPText(data []byte) (string, error) {
	sm, err := inspectODPSlidesMeta(data)
	if err == nil && len(sm.Slides) > 0 {
		rawText, _ := extractODFContentXML(data, false)
		if strings.TrimSpace(rawText) != "" {
			return rawText, nil
		}
	}
	return extractODFContentXML(data, false)
}

func extractODFContentXML(data []byte, tabular bool) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("%w: %v", docpreview.ErrCorruptedArchive, err)
	}
	var contentFile *zip.File
	for _, f := range zr.File {
		if f.Name == "content.xml" {
			contentFile = f
			break
		}
	}
	if contentFile == nil {
		return "", docpreview.ErrCorruptedArchive
	}
	rc, err := contentFile.Open()
	if err != nil {
		return "", err
	}
	defer func() {
		// Release zip entry reader after ODF content.xml extraction completes.
		_ = rc.Close()
	}()
	dec := xml.NewDecoder(io.LimitReader(rc, 32<<20))
	var sb strings.Builder
	inTextDepth := 0
	cellCol := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "table":
				if tabular {
					for _, a := range t.Attr {
						if a.Name.Local == "name" && strings.TrimSpace(a.Value) != "" {
							if sb.Len() > 0 {
								sb.WriteString("\n\n")
							}
							sb.WriteString("# ")
							sb.WriteString(strings.TrimSpace(a.Value))
							sb.WriteByte('\n')
						}
					}
				}
			case "table-row":
				cellCol = 0
			case "table-cell":
				if tabular && cellCol > 0 {
					sb.WriteByte('\t')
				}
				cellCol++
			case "p", "h", "span":
				inTextDepth++
			case "tab":
				sb.WriteByte('\t')
			case "line-break":
				sb.WriteByte('\n')
			case "s":
				sb.WriteByte(' ')
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "p", "h":
				if inTextDepth > 0 {
					inTextDepth--
				}
				if !tabular {
					sb.WriteByte('\n')
				}
			case "span":
				if inTextDepth > 0 {
					inTextDepth--
				}
			case "table-row":
				if tabular {
					sb.WriteByte('\n')
				}
			}
		case xml.CharData:
			if inTextDepth > 0 {
				sb.Write(t)
				if sb.Len() >= maxExtractedRunes*4 {
					return trimRunes(strings.TrimSpace(sb.String()), maxExtractedRunes), nil
				}
			}
		}
	}
	return trimRunes(strings.TrimSpace(sb.String()), maxExtractedRunes), nil
}

// extractRTFText decodes RTF text streams including Unicode (\uN), hex escapes (\'HH),
// paragraph breaks (\par/\line), and skips non-content header groups (\fonttbl, \colortbl, \pict, etc.).
func extractRTFText(data []byte) string {
	var sb strings.Builder
	skipDestinations := map[string]bool{
		"fonttbl": true, "colortbl": true, "stylesheet": true, "info": true,
		"pict": true, "object": true, "header": true, "footer": true,
		"listtable": true, "listoverridetable": true, "revtbl": true,
		"rsidtbl": true, "mmathpr": true, "themedata": true, "colorschememapping": true,
		"datastore": true, "latentstyles": true, "xmlnstbl": true,
	}
	type groupState struct {
		skip bool
		uc   int
	}
	stack := []groupState{{skip: false, uc: 1}}
	ignorableNext := false
	n := len(data)
	for i := 0; i < n && sb.Len() < maxExtractedRunes*4; {
		cur := &stack[len(stack)-1]
		ch := data[i]
		switch ch {
		case '{':
			stack = append(stack, *cur)
			ignorableNext = false
			i++
		case '}':
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
			ignorableNext = false
			i++
		case '\r', '\n':
			i++
		case '\\':
			i++
			if i >= n {
				break
			}
			next := data[i]
			switch next {
			case '\\', '{', '}':
				if !cur.skip {
					sb.WriteByte(next)
				}
				i++
			case '*':
				ignorableNext = true
				i++
			case '~':
				if !cur.skip {
					sb.WriteByte(' ')
				}
				i++
			case '-', '_':
				if !cur.skip {
					sb.WriteByte('-')
				}
				i++
			case '\'':
				// Hex escaped byte \'hh
				if i+2 < n {
					if v, err := strconv.ParseUint(string(data[i+1:i+3]), 16, 8); err == nil && !cur.skip {
						sb.WriteRune(rune(v))
					}
					i += 3
				} else {
					i++
				}
			default:
				if (next >= 'a' && next <= 'z') || (next >= 'A' && next <= 'Z') {
					start := i
					for i < n && ((data[i] >= 'a' && data[i] <= 'z') || (data[i] >= 'A' && data[i] <= 'Z')) {
						i++
					}
					word := strings.ToLower(string(data[start:i]))
					hasParam := false
					param := 0
					if i < n && (data[i] == '-' || (data[i] >= '0' && data[i] <= '9')) {
						pStart := i
						if data[i] == '-' {
							i++
						}
						for i < n && data[i] >= '0' && data[i] <= '9' {
							i++
						}
						if p, err := strconv.Atoi(string(data[pStart:i])); err == nil {
							hasParam = true
							param = p
						}
					}
					if i < n && data[i] == ' ' {
						i++
					}
					if ignorableNext || skipDestinations[word] {
						cur.skip = true
						ignorableNext = false
						continue
					}
					if cur.skip {
						continue
					}
					switch word {
					case "par", "line":
						sb.WriteByte('\n')
					case "tab":
						sb.WriteByte('\t')
					case "uc":
						if hasParam && param >= 0 && param <= 16 {
							cur.uc = param
						}
					case "u":
						if hasParam {
							code := param
							if code < 0 {
								code += 65536
							}
							if code >= 0 && code <= 0x10FFFF {
								sb.WriteRune(rune(code))
							}
							// Skip replacement chars following \uN.
							for skip := 0; skip < cur.uc && i < n; skip++ {
								if data[i] == '\\' && i+3 < n && data[i+1] == '\'' {
									i += 4
								} else if data[i] != '{' && data[i] != '}' {
									i++
								}
							}
						}
					}
				} else {
					i++
				}
			}
		default:
			if !cur.skip {
				sb.WriteByte(ch)
			}
			i++
		}
	}
	return trimRunes(strings.TrimSpace(sb.String()), maxExtractedRunes)
}

// extractLegacyOLEText parses legacy OLE2 .doc / .ppt streams via richardlehane/mscfb
// and extracts readable UTF-16LE and ASCII text runs.
func extractLegacyOLEText(data []byte, preferredStream string) (string, error) {
	if !bytes.HasPrefix(data, ole2Magic) {
		// Some .doc files are actually RTF or HTML saved with a .doc extension.
		trimmed := bytes.TrimSpace(data)
		if bytes.HasPrefix(trimmed, []byte("{\\rtf")) {
			return extractRTFText(data), nil
		}
		if utf8.Valid(data) && !bytes.ContainsRune(data[:min(len(data), 4096)], 0) {
			return trimRunes(strings.TrimSpace(string(data)), maxExtractedRunes), nil
		}
		return "", docpreview.ErrCorruptedArchive
	}
	r, err := mscfb.New(bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("%w: %v", docpreview.ErrCorruptedArchive, err)
	}
	var target []byte
	var fallback []byte
	for ent, err := r.Next(); err == nil; ent, err = r.Next() {
		name := strings.ToLower(strings.TrimSpace(ent.Name))
		if name == "encryptedpackage" || name == "encryptioninfo" {
			return "", docpreview.ErrPasswordProtected
		}
		if name == preferredStream {
			target, _ = io.ReadAll(io.LimitReader(ent, 16<<20))
			break
		}
		if len(fallback) == 0 && ent.Size > 0 && ent.Size < 16<<20 &&
			(name == "worddocument" || name == "powerpoint document" || name == "1table" || name == "0table") {
			fallback, _ = io.ReadAll(io.LimitReader(ent, 16<<20))
		}
	}
	raw := target
	if len(raw) == 0 {
		raw = fallback
	}
	if len(raw) == 0 {
		return "", nil
	}
	txt := extractReadableBinaryRuns(raw)
	return trimRunes(strings.TrimSpace(txt), maxExtractedRunes), nil
}

func extractReadableBinaryRuns(raw []byte) string {
	// Extract UTF-16LE runs (used by Word/PowerPoint Unicode text atoms) and fall back to ASCII runs.
	var u16Buf strings.Builder
	var run []uint16
	flushUTF16 := func() {
		if len(run) >= 4 {
			decoded := string(utf16.Decode(run))
			if isMostlyReadable(decoded) {
				if u16Buf.Len() > 0 {
					u16Buf.WriteByte('\n')
				}
				u16Buf.WriteString(strings.TrimSpace(decoded))
			}
		}
		run = run[:0]
	}
	for i := 0; i+1 < len(raw) && u16Buf.Len() < maxExtractedRunes*3; i += 2 {
		v := binary.LittleEndian.Uint16(raw[i : i+2])
		if isPrintableOLEChar(rune(v)) {
			run = append(run, v)
		} else {
			flushUTF16()
		}
	}
	flushUTF16()
	if utf8.RuneCountInString(u16Buf.String()) >= 16 {
		return u16Buf.String()
	}

	var ascBuf strings.Builder
	var cur []byte
	flushASCII := func() {
		if len(cur) >= 5 {
			s := strings.TrimSpace(string(cur))
			if len(s) >= 5 && isMostlyReadable(s) {
				if ascBuf.Len() > 0 {
					ascBuf.WriteByte('\n')
				}
				ascBuf.WriteString(s)
			}
		}
		cur = cur[:0]
	}
	for _, b := range raw {
		if (b >= 32 && b <= 126) || b == '\t' {
			cur = append(cur, b)
		} else {
			flushASCII()
		}
		if ascBuf.Len() >= maxExtractedRunes*3 {
			break
		}
	}
	flushASCII()
	if ascBuf.Len() > u16Buf.Len() {
		return ascBuf.String()
	}
	return u16Buf.String()
}

func isPrintableOLEChar(r rune) bool {
	if r == '\t' || r == '\n' || r == '\r' || r == ' ' {
		return true
	}
	if r < 0x20 || (r >= 0x7F && r < 0xA0) || (r >= 0xD800 && r <= 0xDFFF) || r == 0xFFFD || r == 0xFFFF {
		return false
	}
	return unicode.IsPrint(r)
}

func isMostlyReadable(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	good, total := 0, 0
	for _, r := range s {
		total++
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsSpace(r) || unicode.IsPunct(r) {
			good++
		}
	}
	return total > 0 && good*100/total >= 80
}

type emlSummary struct {
	Subject     string
	From        string
	To          string
	Date        string
	TextBody    string
	Attachments []string
}

func parseEMLSummary(data []byte) (emlSummary, error) {
	mr, err := mail.CreateReader(bytes.NewReader(data))
	if err != nil {
		return emlSummary{}, err
	}
	var out emlSummary
	h := mr.Header
	if subj, err := h.Subject(); err == nil {
		out.Subject = strings.TrimSpace(subj)
	}
	if from, err := h.AddressList("From"); err == nil && len(from) > 0 {
		parts := make([]string, 0, len(from))
		for _, a := range from {
			parts = append(parts, a.String())
		}
		out.From = strings.Join(parts, ", ")
	}
	if to, err := h.AddressList("To"); err == nil && len(to) > 0 {
		parts := make([]string, 0, len(to))
		for _, a := range to {
			parts = append(parts, a.String())
		}
		out.To = strings.Join(parts, ", ")
	}
	if dt, err := h.Date(); err == nil && !dt.IsZero() {
		out.Date = dt.UTC().Format("2006-01-02 15:04 UTC")
	}

	var plainText, htmlText strings.Builder
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			break
		}
		switch ph := p.Header.(type) {
		case *mail.InlineHeader:
			ct, _, _ := ph.ContentType()
			bodyBytes, rErr := io.ReadAll(io.LimitReader(p.Body, 4<<20))
			if rErr != nil {
				continue
			}
			switch strings.ToLower(ct) {
			case "text/plain", "":
				if plainText.Len() > 0 {
					plainText.WriteByte('\n')
				}
				plainText.Write(bodyBytes)
			case "text/html":
				if htmlText.Len() > 0 {
					htmlText.WriteByte('\n')
				}
				htmlText.WriteString(stripHTMLToText(bodyBytes))
			}
		case *mail.AttachmentHeader:
			if fn, err := ph.Filename(); err == nil && strings.TrimSpace(fn) != "" {
				out.Attachments = append(out.Attachments, strings.TrimSpace(fn))
			}
		}
	}
	if strings.TrimSpace(plainText.String()) != "" {
		out.TextBody = strings.TrimSpace(plainText.String())
	} else {
		out.TextBody = strings.TrimSpace(htmlText.String())
	}
	return out, nil
}

func extractEMLText(data []byte) (string, error) {
	em, err := parseEMLSummary(data)
	if err != nil {
		return "", fmt.Errorf("%w: %v", docpreview.ErrCorruptedArchive, err)
	}
	var sb strings.Builder
	if em.Subject != "" {
		sb.WriteString("Subject: ")
		sb.WriteString(em.Subject)
		sb.WriteByte('\n')
	}
	if em.From != "" {
		sb.WriteString("From: ")
		sb.WriteString(em.From)
		sb.WriteByte('\n')
	}
	if em.To != "" {
		sb.WriteString("To: ")
		sb.WriteString(em.To)
		sb.WriteByte('\n')
	}
	if em.Date != "" {
		sb.WriteString("Date: ")
		sb.WriteString(em.Date)
		sb.WriteByte('\n')
	}
	if em.TextBody != "" {
		if sb.Len() > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(em.TextBody)
	}
	if len(em.Attachments) > 0 {
		sb.WriteString("\n\nAttachments: ")
		sb.WriteString(strings.Join(em.Attachments, ", "))
	}
	return trimRunes(strings.TrimSpace(sb.String()), maxExtractedRunes), nil
}

// extractMSGText reads Microsoft Outlook .msg OLE2 MAPI streams via richardlehane/mscfb.
func extractMSGText(data []byte) (string, error) {
	if !bytes.HasPrefix(data, ole2Magic) {
		return "", docpreview.ErrCorruptedArchive
	}
	r, err := mscfb.New(bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("%w: %v", docpreview.ErrCorruptedArchive, err)
	}
	var subject, sender, body, htmlBody string
	for ent, err := r.Next(); err == nil; ent, err = r.Next() {
		name := strings.ToLower(strings.TrimSpace(ent.Name))
		if !strings.HasPrefix(name, "__substg1.0_") || ent.Size <= 0 || ent.Size > 8<<20 {
			continue
		}
		raw, rErr := io.ReadAll(io.LimitReader(ent, 8<<20))
		if rErr != nil || len(raw) == 0 {
			continue
		}
		decodeMAPI := func(prop string, b []byte) string {
			if strings.HasSuffix(prop, "001f") {
				return strings.TrimSpace(decodeUTF16LEBytes(b))
			}
			return strings.TrimSpace(strings.TrimRight(string(b), "\x00"))
		}
		switch {
		case strings.HasPrefix(name, "__substg1.0_0037"):
			subject = decodeMAPI(name, raw)
		case strings.HasPrefix(name, "__substg1.0_0c1a"), strings.HasPrefix(name, "__substg1.0_0c1f"):
			if sender == "" {
				sender = decodeMAPI(name, raw)
			}
		case strings.HasPrefix(name, "__substg1.0_1000"):
			body = decodeMAPI(name, raw)
		case strings.HasPrefix(name, "__substg1.0_1013"):
			htmlBody = stripHTMLToText(raw)
		}
	}
	var sb strings.Builder
	if subject != "" {
		sb.WriteString("Subject: ")
		sb.WriteString(subject)
		sb.WriteByte('\n')
	}
	if sender != "" {
		sb.WriteString("From: ")
		sb.WriteString(sender)
		sb.WriteByte('\n')
	}
	if body != "" {
		if sb.Len() > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(body)
	} else if htmlBody != "" {
		if sb.Len() > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(htmlBody)
	}
	return trimRunes(strings.TrimSpace(sb.String()), maxExtractedRunes), nil
}

func decodeUTF16LEBytes(b []byte) string {
	n := len(b) / 2
	u16 := make([]uint16, 0, n)
	for i := 0; i+1 < len(b); i += 2 {
		v := binary.LittleEndian.Uint16(b[i : i+2])
		if v == 0 {
			continue
		}
		u16 = append(u16, v)
	}
	return string(utf16.Decode(u16))
}

func extractEPUBText(data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("%w: %v", docpreview.ErrCorruptedArchive, err)
	}
	var htmlFiles []*zip.File
	for _, f := range zr.File {
		low := strings.ToLower(f.Name)
		if strings.HasSuffix(low, ".xhtml") || strings.HasSuffix(low, ".html") || strings.HasSuffix(low, ".htm") {
			htmlFiles = append(htmlFiles, f)
		}
	}
	slices.SortFunc(htmlFiles, func(a, b *zip.File) int {
		return strings.Compare(a.Name, b.Name)
	})
	var sb strings.Builder
	for _, f := range htmlFiles {
		rc, err := f.Open()
		if err != nil {
			continue
		}
		raw, rErr := io.ReadAll(io.LimitReader(rc, 4<<20))
		// Release zip entry reader after reading EPUB chapter bytes.
		_ = rc.Close()
		if rErr != nil || len(raw) == 0 {
			continue
		}
		txt := stripHTMLToText(raw)
		if txt != "" {
			if sb.Len() > 0 {
				sb.WriteString("\n\n")
			}
			sb.WriteString(txt)
			if sb.Len() >= maxExtractedRunes*4 {
				break
			}
		}
	}
	return trimRunes(strings.TrimSpace(sb.String()), maxExtractedRunes), nil
}

func stripHTMLToText(raw []byte) string {
	doc, err := xhtml.Parse(bytes.NewReader(raw))
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	var sb strings.Builder
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode {
			tag := strings.ToLower(n.Data)
			if tag == "script" || tag == "style" || tag == "head" {
				return
			}
			if tag == "p" || tag == "div" || tag == "br" || tag == "li" || tag == "tr" ||
				tag == "h1" || tag == "h2" || tag == "h3" || tag == "h4" || tag == "h5" || tag == "h6" {
				if sb.Len() > 0 && !strings.HasSuffix(sb.String(), "\n") {
					sb.WriteByte('\n')
				}
			}
		}
		if n.Type == xhtml.TextNode {
			txt := strings.TrimSpace(n.Data)
			if txt != "" {
				if sb.Len() > 0 && !strings.HasSuffix(sb.String(), "\n") && !strings.HasSuffix(sb.String(), " ") {
					sb.WriteByte(' ')
				}
				sb.WriteString(txt)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return strings.TrimSpace(sb.String())
}

func extractOOXMLTextFile(f *zip.File, sb *strings.Builder, textTag, paraTag string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer func() {
		// Release zip entry reader after XML parsing completes.
		_ = rc.Close()
	}()
	dec := xml.NewDecoder(io.LimitReader(rc, 32<<20))
	inText := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == textTag {
				inText = true
			} else if t.Name.Local == "tab" {
				sb.WriteByte('\t')
			} else if t.Name.Local == "br" {
				sb.WriteByte('\n')
			}
		case xml.EndElement:
			if t.Name.Local == textTag {
				inText = false
			} else if t.Name.Local == paraTag {
				sb.WriteByte('\n')
			}
		case xml.CharData:
			if inText {
				sb.Write(t)
				if sb.Len() >= maxExtractedRunes*4 {
					return nil
				}
			}
		}
	}
}

func trimRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	var i int
	for pos := range s {
		if i == maxRunes {
			return s[:pos]
		}
		i++
	}
	return s
}
