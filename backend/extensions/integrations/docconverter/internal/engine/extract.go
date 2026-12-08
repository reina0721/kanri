package engine

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	dpdf "github.com/dslipak/pdf"
	"github.com/xuri/excelize/v2"
)

const maxExtractedRunes = 256 * 1024

// ExtractText extracts searchable UTF-8 plain text from PDF, DOCX, XLSX, PPTX,
// Markdown, code, and plain text files using pure-Go libraries.
func ExtractText(data []byte, mimeType, filename string) (string, error) {
	ext := strings.ToLower(path.Ext(filename))
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if idx := strings.IndexByte(mt, ';'); idx >= 0 {
		mt = strings.TrimSpace(mt[:idx])
	}

	switch {
	case ext == ".pdf" || mt == "application/pdf":
		return extractPDFText(data)
	case ext == ".xlsx" || ext == ".xlsm" || ext == ".xltx" || strings.Contains(mt, "spreadsheetml"):
		return extractXLSXText(data)
	case ext == ".docx" || strings.Contains(mt, "wordprocessingml"):
		return extractDOCXText(data)
	case ext == ".pptx" || strings.Contains(mt, "presentationml"):
		return extractPPTXText(data)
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
		return "", err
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

func extractDOCXText(data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	for _, f := range zr.File {
		if f.Name != "word/document.xml" && !strings.HasPrefix(f.Name, "word/header") && !strings.HasPrefix(f.Name, "word/footer") {
			continue
		}
		if err := extractOOXMLTextFile(f, &sb, "t", "p"); err != nil {
			return "", err
		}
	}
	return trimRunes(strings.TrimSpace(sb.String()), maxExtractedRunes), nil
}

func extractPPTXText(data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", err
	}
	slides := make([]*zip.File, 0)
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "ppt/slides/slide") && strings.HasSuffix(f.Name, ".xml") {
			slides = append(slides, f)
		}
	}
	slices.SortFunc(slides, func(a, b *zip.File) int {
		return strings.Compare(a.Name, b.Name)
	})
	var sb strings.Builder
	for _, f := range slides {
		if sb.Len() > 0 {
			sb.WriteByte('\n')
		}
		if err := extractOOXMLTextFile(f, &sb, "t", "p"); err != nil {
			return "", err
		}
	}
	return trimRunes(strings.TrimSpace(sb.String()), maxExtractedRunes), nil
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
