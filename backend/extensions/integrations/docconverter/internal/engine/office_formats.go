package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"path"
	"slices"
	"strings"

	pdfapi "github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/richardlehane/mscfb"
	"github.com/xuri/excelize/v2"
)

const (
	FormatGroupWord         = "word"
	FormatGroupSpreadsheet  = "spreadsheet"
	FormatGroupPresentation = "presentation"
	FormatGroupPDF          = "pdf"
	FormatGroupEmail        = "email"
	FormatGroupEbook        = "ebook"
	FormatGroupOther        = "other"
)

var ole2Magic = []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}

func cleanExt(filename string) string {
	return strings.ToLower(path.Ext(strings.TrimSpace(filename)))
}

func cleanMIME(mimeType string) string {
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if idx := strings.IndexByte(mt, ';'); idx >= 0 {
		mt = strings.TrimSpace(mt[:idx])
	}
	return mt
}

// ClassifyFormatGroup categorizes a document filename/MIME into a canonical viewing group.
func ClassifyFormatGroup(mimeType, filename string) string {
	ext := cleanExt(filename)
	mt := cleanMIME(mimeType)
	switch ext {
	case ".pdf":
		return FormatGroupPDF
	case ".docx", ".docm", ".dotx", ".doc", ".odt", ".rtf", ".wps":
		return FormatGroupWord
	case ".xlsx", ".xlsm", ".xltx", ".xls", ".ods", ".et":
		return FormatGroupSpreadsheet
	case ".pptx", ".pptm", ".ppsx", ".potx", ".ppt", ".odp", ".dps":
		return FormatGroupPresentation
	case ".eml", ".msg":
		return FormatGroupEmail
	case ".epub":
		return FormatGroupEbook
	}
	switch {
	case mt == "application/pdf":
		return FormatGroupPDF
	case strings.Contains(mt, "wordprocessingml"), mt == "application/msword",
		mt == "application/vnd.oasis.opendocument.text", mt == "application/rtf", mt == "text/rtf",
		mt == "application/vnd.ms-works", mt == "application/kswps":
		return FormatGroupWord
	case strings.Contains(mt, "spreadsheetml"), mt == "application/vnd.ms-excel",
		mt == "application/vnd.oasis.opendocument.spreadsheet", mt == "application/kset":
		return FormatGroupSpreadsheet
	case strings.Contains(mt, "presentationml"), mt == "application/vnd.ms-powerpoint",
		mt == "application/vnd.oasis.opendocument.presentation", mt == "application/ksdps":
		return FormatGroupPresentation
	case mt == "message/rfc822", mt == "application/vnd.ms-outlook":
		return FormatGroupEmail
	case mt == "application/epub+zip":
		return FormatGroupEbook
	default:
		return FormatGroupOther
	}
}

func isOOXMLExt(ext string) bool {
	switch ext {
	case ".docx", ".docm", ".dotx", ".xlsx", ".xlsm", ".xltx", ".pptx", ".pptm", ".ppsx", ".potx":
		return true
	default:
		return false
	}
}

func isODFExt(ext string) bool {
	switch ext {
	case ".odt", ".ods", ".odp":
		return true
	default:
		return false
	}
}

// detectPasswordProtected detects encrypted OOXML packages (OLE2 EncryptedPackage),
// encrypted ZIP entries, and password-protected PDF files before conversion fails opaquely.
func detectPasswordProtected(data []byte, mimeType, filename string) bool {
	if len(data) < 8 {
		return false
	}
	ext := cleanExt(filename)
	mt := cleanMIME(mimeType)

	// Encrypted OOXML (.docx/.xlsx/.pptx) is wrapped in an OLE2 CFB container containing EncryptedPackage.
	if bytes.HasPrefix(data, ole2Magic) && (isOOXMLExt(ext) ||
		strings.Contains(mt, "officedocument") ||
		ext == ".xls" || ext == ".doc" || ext == ".ppt") {
		if r, err := mscfb.New(bytes.NewReader(data)); err == nil {
			for ent, err := r.Next(); err == nil; ent, err = r.Next() {
				name := strings.ToLower(strings.TrimSpace(ent.Name))
				if name == "encryptedpackage" || name == "encryptioninfo" {
					return true
				}
			}
		}
	}

	// ZIP-based formats with encrypted entries (general purpose bit 0 set).
	if bytes.HasPrefix(data, []byte("PK\x03\x04")) && (isOOXMLExt(ext) || isODFExt(ext) || ext == ".epub") {
		if zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data))); err == nil {
			for _, f := range zr.File {
				if f.Flags&0x1 != 0 {
					return true
				}
			}
		}
	}

	// Encrypted PDF detection.
	if ext == ".pdf" || mt == "application/pdf" || bytes.HasPrefix(data, []byte("%PDF-")) {
		conf := model.NewDefaultConfiguration()
		conf.ValidationMode = model.ValidationRelaxed
		if _, err := pdfapi.PageCount(context.Background(), bytes.NewReader(data), conf); err != nil {
			lower := strings.ToLower(err.Error())
			if strings.Contains(lower, "encrypt") || strings.Contains(lower, "password") {
				return true
			}
		}
	}
	return false
}

// InspectDocumentMeta extracts read-only structural properties (title, author, sheet/slide counts,
// heading outline, and encryption state) from Office, ODF, PDF, email, and EPUB files.
func (e *Engine) InspectDocumentMeta(ctx context.Context, data []byte, mimeType, filename string) (docpreview.DocumentMeta, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	group := ClassifyFormatGroup(mimeType, filename)
	meta := docpreview.DocumentMeta{FormatGroup: group}
	if len(data) == 0 {
		return meta, nil
	}
	if detectPasswordProtected(data, mimeType, filename) {
		meta.PasswordProtected = true
		return meta, nil
	}
	ext := cleanExt(filename)
	mt := cleanMIME(mimeType)

	switch {
	case ext == ".pdf" || mt == "application/pdf":
		if n, err := PageCount(ctx, data); err == nil {
			meta.PageCount = n
		}
		conf := model.NewDefaultConfiguration()
		conf.ValidationMode = model.ValidationRelaxed
		if info, err := pdfapi.PDFInfo(ctx, bytes.NewReader(data), filename, nil, false, conf); err == nil && info != nil {
			meta.Title = strings.TrimSpace(info.Title)
			meta.Author = strings.TrimSpace(info.Author)
			meta.Subject = strings.TrimSpace(info.Subject)
		}
	case isOOXMLExt(ext) || strings.Contains(mt, "officedocument"):
		populateOOXMLCoreProps(data, &meta)
		switch group {
		case FormatGroupWord:
			meta.Outline = extractDOCXOutline(data)
		case FormatGroupSpreadsheet:
			if f, err := excelize.OpenReader(bytes.NewReader(data)); err == nil {
				sheets := f.GetSheetList()
				meta.SheetCount = len(sheets)
				meta.SheetNames = sheets
				for i, s := range sheets {
					meta.Outline = append(meta.Outline, docpreview.OutlineItem{Title: s, Level: 1, Page: i + 1})
				}
				// Release in-memory spreadsheet resources after reading sheet names.
				_ = f.Close()
			}
		case FormatGroupPresentation:
			if sm, err := inspectPPTXSlidesMeta(data); err == nil {
				meta.SlideCount = sm.SlideCount
				for _, sl := range sm.Slides {
					title := sl.Title
					if title == "" {
						title = "Slide"
					}
					meta.Outline = append(meta.Outline, docpreview.OutlineItem{Title: title, Level: 1, Page: sl.Index})
				}
			}
		}
	case isODFExt(ext):
		populateODFMeta(data, &meta)
		if group == FormatGroupSpreadsheet {
			if sm, err := inspectODSSpreadsheetMeta(data, false, 1000, 100); err == nil {
				meta.SheetCount = sm.TotalSheets
				for _, sh := range sm.Sheets {
					meta.SheetNames = append(meta.SheetNames, sh.Name)
					meta.Outline = append(meta.Outline, docpreview.OutlineItem{Title: sh.Name, Level: 1, Page: sh.Index + 1})
				}
			}
		} else if group == FormatGroupPresentation {
			if sm, err := inspectODPSlidesMeta(data); err == nil {
				meta.SlideCount = sm.SlideCount
				for _, sl := range sm.Slides {
					meta.Outline = append(meta.Outline, docpreview.OutlineItem{Title: sl.Title, Level: 1, Page: sl.Index})
				}
			}
		}
	case ext == ".xls" || mt == "application/vnd.ms-excel":
		if sm, err := inspectXLSSpreadsheetMeta(data, 1000, 100); err == nil {
			meta.SheetCount = sm.TotalSheets
			for _, sh := range sm.Sheets {
				meta.SheetNames = append(meta.SheetNames, sh.Name)
				meta.Outline = append(meta.Outline, docpreview.OutlineItem{Title: sh.Name, Level: 1, Page: sh.Index + 1})
			}
		}
	case ext == ".eml" || mt == "message/rfc822":
		if em, err := parseEMLSummary(data); err == nil {
			meta.Title = em.Subject
			meta.Author = em.From
		}
	case ext == ".epub" || mt == "application/epub+zip":
		populateEPUBMeta(data, &meta)
	}
	return meta, nil
}

func populateOOXMLCoreProps(data []byte, meta *docpreview.DocumentMeta) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return
	}
	for _, f := range zr.File {
		if !strings.EqualFold(f.Name, "docProps/core.xml") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return
		}
		dec := xml.NewDecoder(io.LimitReader(rc, 1<<20))
		var curTag string
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			switch t := tok.(type) {
			case xml.StartElement:
				curTag = strings.ToLower(t.Name.Local)
			case xml.EndElement:
				curTag = ""
			case xml.CharData:
				val := strings.TrimSpace(string(t))
				if val == "" {
					continue
				}
				switch curTag {
				case "title":
					if meta.Title == "" {
						meta.Title = val
					}
				case "creator":
					if meta.Author == "" {
						meta.Author = val
					}
				case "subject":
					if meta.Subject == "" {
						meta.Subject = val
					}
				}
			}
		}
		// Release zip entry reader after reading core properties.
		_ = rc.Close()
		return
	}
}

func populateODFMeta(data []byte, meta *docpreview.DocumentMeta) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return
	}
	for _, f := range zr.File {
		if !strings.EqualFold(f.Name, "meta.xml") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return
		}
		dec := xml.NewDecoder(io.LimitReader(rc, 1<<20))
		var curTag string
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			switch t := tok.(type) {
			case xml.StartElement:
				curTag = strings.ToLower(t.Name.Local)
			case xml.EndElement:
				curTag = ""
			case xml.CharData:
				val := strings.TrimSpace(string(t))
				if val == "" {
					continue
				}
				switch curTag {
				case "title":
					if meta.Title == "" {
						meta.Title = val
					}
				case "creator", "initial-creator":
					if meta.Author == "" {
						meta.Author = val
					}
				case "subject":
					if meta.Subject == "" {
						meta.Subject = val
					}
				}
			}
		}
		// Release zip entry reader after parsing ODF metadata.
		_ = rc.Close()
		return
	}
}

func extractDOCXOutline(data []byte) []docpreview.OutlineItem {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil
	}
	var docFile *zip.File
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			docFile = f
			break
		}
	}
	if docFile == nil {
		return nil
	}
	rc, err := docFile.Open()
	if err != nil {
		return nil
	}
	defer func() {
		// Release zip entry reader after extracting heading outline.
		_ = rc.Close()
	}()
	dec := xml.NewDecoder(io.LimitReader(rc, 16<<20))
	var outline []docpreview.OutlineItem
	inP := false
	inT := false
	headingLevel := 0
	var textBuf strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p":
				inP = true
				headingLevel = 0
				textBuf.Reset()
			case "pStyle":
				if inP {
					for _, a := range t.Attr {
						if a.Name.Local == "val" {
							headingLevel = parseHeadingStyleLevel(a.Value)
						}
					}
				}
			case "t":
				if inP {
					inT = true
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inT = false
			case "p":
				if inP && headingLevel > 0 {
					title := strings.TrimSpace(textBuf.String())
					if title != "" && len(outline) < 200 {
						outline = append(outline, docpreview.OutlineItem{Title: title, Level: headingLevel})
					}
				}
				inP = false
				headingLevel = 0
				textBuf.Reset()
			}
		case xml.CharData:
			if inP && inT {
				textBuf.Write(t)
			}
		}
	}
	return outline
}

func parseHeadingStyleLevel(val string) int {
	low := strings.ToLower(strings.TrimSpace(val))
	if low == "title" {
		return 1
	}
	for _, prefix := range []string{"heading", "heading ", "标题", "标题 "} {
		if rest, ok := strings.CutPrefix(low, prefix); ok {
			rest = strings.TrimSpace(rest)
			if len(rest) == 1 && rest[0] >= '1' && rest[0] <= '6' {
				return int(rest[0] - '0')
			}
		}
	}
	if len(low) == 2 && low[0] == 'h' && low[1] >= '1' && low[1] <= '6' {
		return int(low[1] - '0')
	}
	return 0
}

func populateEPUBMeta(data []byte, meta *docpreview.DocumentMeta) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return
	}
	for _, f := range zr.File {
		if !strings.HasSuffix(strings.ToLower(f.Name), ".opf") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return
		}
		dec := xml.NewDecoder(io.LimitReader(rc, 2<<20))
		var cur string
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			switch t := tok.(type) {
			case xml.StartElement:
				cur = strings.ToLower(t.Name.Local)
			case xml.EndElement:
				cur = ""
			case xml.CharData:
				val := strings.TrimSpace(string(t))
				if val == "" {
					continue
				}
				switch cur {
				case "title":
					if meta.Title == "" {
						meta.Title = val
					}
				case "creator":
					if meta.Author == "" {
						meta.Author = val
					}
				case "subject":
					if meta.Subject == "" {
						meta.Subject = val
					}
				}
			}
		}
		// Release zip entry reader after parsing EPUB OPF metadata.
		_ = rc.Close()
		return
	}
}

// FormatSupportMatrix returns the live format capability matrix reflecting active engines
// and console-configured enabled/disabled extension filters.
func (e *Engine) FormatSupportMatrix(ctx context.Context) []docpreview.FormatSupportEntry {
	cfg := e.effectiveSettings(ctx)
	clientOnly := cfg.ConversionStrategy == docpreview.StrategyClientOnly
	hasGotenberg := !clientOnly && cfg.ExternalServiceURL != "" && (cfg.ConversionStrategy == docpreview.StrategyExternalPreferred ||
		cfg.ConversionStrategy == docpreview.StrategyExternalRequired || cfg.EnableExternalFallback)
	hasLO := !clientOnly && (strings.TrimSpace(cfg.LibreOfficeBinPath) != "" || cfg.ConversionStrategy == docpreview.StrategyLibreOfficeCLI)

	isAllowed := func(ext string) bool {
		if len(cfg.DisabledFormats) > 0 && slices.Contains(cfg.DisabledFormats, ext) {
			return false
		}
		if len(cfg.EnabledFormats) > 0 && !slices.Contains(cfg.EnabledFormats, ext) {
			return false
		}
		return true
	}

	type spec struct {
		ext, group                             string
		extract, builtin, extPDF, structV, cli bool
	}
	specs := []spec{
		{"docx", FormatGroupWord, true, true, true, false, true},
		{"docm", FormatGroupWord, true, true, true, false, true},
		{"dotx", FormatGroupWord, true, true, true, false, true},
		{"doc", FormatGroupWord, true, true, true, false, true},
		{"odt", FormatGroupWord, true, true, true, false, true},
		{"rtf", FormatGroupWord, true, true, true, false, true},
		{"wps", FormatGroupWord, false, false, true, false, false},
		{"xlsx", FormatGroupSpreadsheet, true, true, true, true, true},
		{"xlsm", FormatGroupSpreadsheet, true, true, true, true, true},
		{"xltx", FormatGroupSpreadsheet, true, true, true, true, true},
		{"xls", FormatGroupSpreadsheet, true, true, true, true, true},
		{"ods", FormatGroupSpreadsheet, true, true, true, true, true},
		{"et", FormatGroupSpreadsheet, false, false, true, false, false},
		{"pptx", FormatGroupPresentation, true, true, true, true, true},
		{"pptm", FormatGroupPresentation, true, true, true, true, true},
		{"ppsx", FormatGroupPresentation, true, true, true, true, true},
		{"potx", FormatGroupPresentation, true, true, true, true, true},
		{"ppt", FormatGroupPresentation, true, true, true, false, true},
		{"odp", FormatGroupPresentation, true, true, true, true, true},
		{"dps", FormatGroupPresentation, false, false, true, false, false},
		{"pdf", FormatGroupPDF, true, true, false, false, true},
		{"eml", FormatGroupEmail, true, true, false, false, true},
		{"msg", FormatGroupEmail, true, true, false, false, true},
		{"epub", FormatGroupEbook, true, true, false, false, true},
	}

	out := make([]docpreview.FormatSupportEntry, 0, len(specs))
	for _, s := range specs {
		engines := make([]string, 0, 3)
		if s.builtin && (!clientOnly || s.group == FormatGroupPDF) {
			engines = append(engines, docpreview.EngineBuiltin)
		}
		if s.extPDF && hasGotenberg {
			engines = append(engines, docpreview.EngineGotenberg)
		}
		if s.extPDF && hasLO {
			engines = append(engines, docpreview.EngineLibreOfficeCLI)
		}
		out = append(out, docpreview.FormatSupportEntry{
			Extension:        s.ext,
			Group:            s.group,
			Enabled:          isAllowed(s.ext),
			ExtractText:      s.extract,
			BuiltinPDF:       s.builtin && (!clientOnly || s.group == FormatGroupPDF),
			ExternalPDF:      s.extPDF && (hasGotenberg || hasLO),
			StructuredViewer: s.structV,
			ClientNative:     s.cli,
			Engines:          engines,
		})
	}
	return out
}
