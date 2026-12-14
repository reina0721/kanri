package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"path"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
)

// SupportsSlides reports whether the engine can inspect read-only presentation
// slide outlines and speaker notes for the given format.
func (e *Engine) SupportsSlides(mimeType, filename string) bool {
	ext := cleanExt(filename)
	mt := cleanMIME(mimeType)
	switch ext {
	case ".pptx", ".pptm", ".ppsx", ".potx", ".odp":
		return true
	}
	return strings.Contains(mt, "presentationml") || mt == "application/vnd.oasis.opendocument.presentation"
}

// InspectSlidesMeta extracts presentation aspect ratio, slide titles, and speaker notes
// from PPTX/PPSX/PPTM/POTX or ODP archives without modifying or executing any macros.
func (e *Engine) InspectSlidesMeta(_ context.Context, req docpreview.SlidesMetaRequest) (meta docpreview.SlidesMeta, retErr error) {
	defer recoverEnginePanic("InspectSlidesMeta", &retErr)

	if len(req.Data) == 0 {
		return docpreview.SlidesMeta{}, docpreview.ErrCorruptedArchive
	}
	if detectPasswordProtected(req.Data, req.MIMEType, req.Filename) {
		return docpreview.SlidesMeta{}, docpreview.ErrPasswordProtected
	}
	ext := cleanExt(req.Filename)
	mt := cleanMIME(req.MIMEType)
	if ext == ".odp" || mt == "application/vnd.oasis.opendocument.presentation" {
		return inspectODPSlidesMeta(req.Data)
	}
	if ext == ".pptx" || ext == ".pptm" || ext == ".ppsx" || ext == ".potx" || strings.Contains(mt, "presentationml") {
		return inspectPPTXSlidesMeta(req.Data)
	}
	return docpreview.SlidesMeta{}, docpreview.ErrUnsupportedFormat
}

func inspectPPTXSlidesMeta(data []byte) (docpreview.SlidesMeta, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return docpreview.SlidesMeta{}, fmt.Errorf("%w: %v", docpreview.ErrCorruptedArchive, err)
	}
	fileMap := make(map[string]*zip.File, len(zr.File))
	slideFiles := make([]*zip.File, 0)
	notesByNum := make(map[int]*zip.File)
	for _, f := range zr.File {
		fileMap[f.Name] = f
		if strings.HasPrefix(f.Name, "ppt/slides/slide") && strings.HasSuffix(f.Name, ".xml") {
			slideFiles = append(slideFiles, f)
		} else if strings.HasPrefix(f.Name, "ppt/notesSlides/notesSlide") && strings.HasSuffix(f.Name, ".xml") {
			if n, ok := extractNumericSuffix(f.Name); ok {
				notesByNum[n] = f
			}
		}
	}
	sortZipFilesByNumericSuffix(slideFiles)

	widthPt, heightPt, aspect := parsePPTXSlideSize(fileMap["ppt/presentation.xml"])
	slides := make([]docpreview.SlideMeta, 0, len(slideFiles))
	for i, sf := range slideFiles {
		slideIdx := i + 1
		title := extractPPTXSlideTitle(sf)
		notes := ""
		// Resolve speaker notes via per-slide relationship file first for exact slide-to-notes mapping.
		relsPath := "ppt/slides/_rels/" + path.Base(sf.Name) + ".rels"
		var notesFile *zip.File
		if rf, ok := fileMap[relsPath]; ok {
			rels := parseOOXMLRels(rf, "ppt/slides/")
			for _, target := range rels {
				if strings.Contains(strings.ToLower(target), "notesslides/") {
					if nf, exists := fileMap[target]; exists {
						notesFile = nf
						break
					}
				}
			}
		}
		if notesFile == nil {
			if num, ok := extractNumericSuffix(sf.Name); ok {
				notesFile = notesByNum[num]
			}
		}
		if notesFile != nil {
			notes = extractPPTXNotesText(notesFile, slideIdx)
		}
		slides = append(slides, docpreview.SlideMeta{
			Index: slideIdx,
			Title: title,
			Notes: notes,
		})
	}
	return docpreview.SlidesMeta{
		Format:      "pptx",
		SlideCount:  len(slides),
		AspectRatio: aspect,
		WidthPt:     widthPt,
		HeightPt:    heightPt,
		Slides:      slides,
	}, nil
}

func parsePPTXSlideSize(f *zip.File) (widthPt, heightPt float64, aspect string) {
	// Default modern widescreen 16:9 presentation dimensions (960x540 pt).
	widthPt, heightPt, aspect = 960, 540, "16:9"
	if f == nil {
		return widthPt, heightPt, aspect
	}
	rc, err := f.Open()
	if err != nil {
		return widthPt, heightPt, aspect
	}
	defer func() {
		// Release zip entry reader after parsing presentation slide dimensions.
		_ = rc.Close()
	}()
	dec := xml.NewDecoder(io.LimitReader(rc, 2<<20))
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "sldSz" {
			continue
		}
		var cx, cy int64
		for _, a := range se.Attr {
			switch a.Name.Local {
			case "cx":
				cx, _ = strconv.ParseInt(a.Value, 10, 64)
			case "cy":
				cy, _ = strconv.ParseInt(a.Value, 10, 64)
			}
		}
		if cx > 0 && cy > 0 {
			// 1 pt = 12700 EMUs in OOXML DrawingML.
			widthPt = math.Round((float64(cx)/12700.0)*10) / 10
			heightPt = math.Round((float64(cy)/12700.0)*10) / 10
			aspect = classifyAspectRatio(widthPt, heightPt)
		}
		break
	}
	return widthPt, heightPt, aspect
}

func classifyAspectRatio(w, h float64) string {
	if w <= 0 || h <= 0 {
		return "16:9"
	}
	ratio := w / h
	switch {
	case math.Abs(ratio-16.0/9.0) <= 0.12:
		return "16:9"
	case math.Abs(ratio-16.0/10.0) <= 0.08:
		return "16:10"
	case math.Abs(ratio-4.0/3.0) <= 0.12:
		return "4:3"
	default:
		return fmt.Sprintf("%.2f:1", ratio)
	}
}

func extractPPTXSlideTitle(f *zip.File) string {
	rc, err := f.Open()
	if err != nil {
		return ""
	}
	defer func() {
		// Release zip entry reader after extracting slide title.
		_ = rc.Close()
	}()
	dec := xml.NewDecoder(io.LimitReader(rc, 8<<20))
	inShape := false
	isTitleShape := false
	inText := false
	var shapeBuf strings.Builder
	var firstText string

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "sp":
				inShape = true
				isTitleShape = false
				shapeBuf.Reset()
			case "ph":
				if inShape {
					for _, a := range t.Attr {
						if a.Name.Local == "type" {
							v := strings.ToLower(strings.TrimSpace(a.Value))
							if v == "title" || v == "ctrtitle" {
								isTitleShape = true
							}
						}
					}
				}
			case "t":
				if inShape {
					inText = true
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "p":
				if inShape && shapeBuf.Len() > 0 {
					shapeBuf.WriteByte(' ')
				}
			case "sp":
				if inShape {
					txt := strings.TrimSpace(shapeBuf.String())
					if txt != "" {
						if isTitleShape {
							return trimRunes(txt, 240)
						}
						if firstText == "" {
							firstText = txt
						}
					}
				}
				inShape = false
				isTitleShape = false
			}
		case xml.CharData:
			if inShape && inText {
				shapeBuf.Write(t)
			}
		}
	}
	return trimRunes(firstText, 240)
}

func extractPPTXNotesText(f *zip.File, slideIdx int) string {
	var sb strings.Builder
	if err := extractOOXMLTextFile(f, &sb, "t", "p"); err != nil {
		return ""
	}
	rawLines := strings.Split(strings.TrimSpace(sb.String()), "\n")
	slideNumStr := strconv.Itoa(slideIdx)
	filtered := make([]string, 0, len(rawLines))
	for _, ln := range rawLines {
		trimmed := strings.TrimSpace(ln)
		if trimmed == "" {
			continue
		}
		// Skip PowerPoint's automatic trailing slide-number placeholder inside notes slides.
		if trimmed == slideNumStr && len(rawLines) > 1 {
			continue
		}
		filtered = append(filtered, trimmed)
	}
	if len(filtered) == 1 && filtered[0] == slideNumStr {
		return ""
	}
	return trimRunes(strings.Join(filtered, "\n"), 8192)
}

func inspectODPSlidesMeta(data []byte) (docpreview.SlidesMeta, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return docpreview.SlidesMeta{}, fmt.Errorf("%w: %v", docpreview.ErrCorruptedArchive, err)
	}
	var contentFile *zip.File
	for _, f := range zr.File {
		if f.Name == "content.xml" {
			contentFile = f
			break
		}
	}
	if contentFile == nil {
		return docpreview.SlidesMeta{}, docpreview.ErrCorruptedArchive
	}
	rc, err := contentFile.Open()
	if err != nil {
		return docpreview.SlidesMeta{}, err
	}
	defer func() {
		// Release zip entry reader after parsing ODP slide metadata.
		_ = rc.Close()
	}()
	dec := xml.NewDecoder(io.LimitReader(rc, 24<<20))
	slides := make([]docpreview.SlideMeta, 0)
	inPage := false
	inNotes := false
	inPara := false
	var pageName string
	var pageTitle string
	var paraBuf strings.Builder
	var notesBuf strings.Builder

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return docpreview.SlidesMeta{}, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "page":
				inPage = true
				inNotes = false
				pageName = ""
				pageTitle = ""
				notesBuf.Reset()
				for _, a := range t.Attr {
					if a.Name.Local == "name" {
						pageName = strings.TrimSpace(a.Value)
					}
				}
			case "notes":
				if inPage {
					inNotes = true
				}
			case "p", "h":
				if inPage {
					inPara = true
					paraBuf.Reset()
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "p", "h":
				if inPage && inPara {
					txt := strings.TrimSpace(paraBuf.String())
					if txt != "" {
						if inNotes {
							if notesBuf.Len() > 0 {
								notesBuf.WriteByte('\n')
							}
							notesBuf.WriteString(txt)
						} else if pageTitle == "" {
							pageTitle = txt
						}
					}
				}
				inPara = false
			case "notes":
				inNotes = false
			case "page":
				if inPage {
					title := pageTitle
					if title == "" {
						title = pageName
					}
					slides = append(slides, docpreview.SlideMeta{
						Index: len(slides) + 1,
						Title: trimRunes(title, 240),
						Notes: trimRunes(strings.TrimSpace(notesBuf.String()), 8192),
					})
				}
				inPage = false
				inNotes = false
			}
		case xml.CharData:
			if inPage && inPara {
				paraBuf.Write(t)
			}
		}
	}
	return docpreview.SlidesMeta{
		Format:      "odp",
		SlideCount:  len(slides),
		AspectRatio: "16:9",
		WidthPt:     960,
		HeightPt:    540,
		Slides:      slides,
	}, nil
}
