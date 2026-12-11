package config

import (
	"context"
	"slices"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

type mapReader map[string]string

func (m mapReader) GetRaw(_ context.Context, ns string) ([]byte, int64, bool, error) {
	v, ok := m[ns]
	if !ok {
		return nil, 0, false, nil
	}
	return []byte(v), 1, true, nil
}

func TestRendererSchemaAndNewFields(t *testing.T) {
	spec := Schema()
	if spec.Namespace != Namespace || spec.Owner != "domains.preview" {
		t.Fatalf("unexpected schema header: %+v", spec)
	}
	byKey := make(map[string]runtimecfg.FieldSpec, len(spec.Fields))
	for _, f := range spec.Fields {
		byKey[f.Key] = f
	}
	for _, tc := range []struct {
		key      string
		def      int
		min, max float64
	}{
		{"pollTimeoutSeconds", 120, 10, 600},
		{"zipPreviewMaxMb", 50, 1, 500},
		{"csvPreviewMaxRows", 500, 50, 5000},
	} {
		f, ok := byKey[tc.key]
		if !ok {
			t.Fatalf("missing field %q in preview.renderer schema", tc.key)
		}
		if f.Type != runtimecfg.TypeInt || f.Default != tc.def || f.Min == nil || *f.Min != tc.min || f.Max == nil || *f.Max != tc.max || !f.HotReload {
			t.Fatalf("field %q spec mismatch: %+v", tc.key, f)
		}
	}

	// Defaults load cleanly.
	def := Load(context.Background(), nil)
	if def.PollTimeoutSeconds != 120 || def.ZipPreviewMaxMB != 50 || def.CSVPreviewMaxRows != 500 {
		t.Fatalf("unexpected defaults: %+v", def)
	}

	// Valid boundary overrides load cleanly.
	valid := Load(context.Background(), mapReader{
		Namespace: `{"pollTimeoutSeconds":10,"zipPreviewMaxMb":500,"csvPreviewMaxRows":5000}`,
	})
	if valid.PollTimeoutSeconds != 10 || valid.ZipPreviewMaxMB != 500 || valid.CSVPreviewMaxRows != 5000 {
		t.Fatalf("valid overrides not applied: %+v", valid)
	}

	// Out-of-range overrides fall back to defaults.
	oob := Load(context.Background(), mapReader{
		Namespace: `{"pollTimeoutSeconds":9,"zipPreviewMaxMb":501,"csvPreviewMaxRows":49}`,
	})
	if oob.PollTimeoutSeconds != 120 || oob.ZipPreviewMaxMB != 50 || oob.CSVPreviewMaxRows != 500 {
		t.Fatalf("out-of-range overrides should fall back to defaults, got %+v", oob)
	}
}

func TestOCRSchemaAndLoader(t *testing.T) {
	spec := OCRSchema()
	if spec.Namespace != OCRNamespace || spec.Owner != "domains.preview" {
		t.Fatalf("unexpected ocr schema header: %+v", spec)
	}
	if len(spec.Fields) != 15 {
		t.Fatalf("expected 15 ocr schema fields, got %d", len(spec.Fields))
	}
	byKey := make(map[string]runtimecfg.FieldSpec, len(spec.Fields))
	for _, f := range spec.Fields {
		byKey[f.Key] = f
	}
	if !byKey["apiToken"].Sensitive {
		t.Fatal("apiToken must be marked sensitive")
	}
	if !slices.Equal(byKey["driver"].Enum, []string{"disabled", "http", "tesseract_cli"}) {
		t.Fatalf("unexpected driver enum: %v", byKey["driver"].Enum)
	}
	if !slices.Equal(byKey["httpFormat"].Enum, []string{"multipart", "json_base64"}) {
		t.Fatalf("unexpected httpFormat enum: %v", byKey["httpFormat"].Enum)
	}
	if byKey["allowedInternalCidrs"].Type != runtimecfg.TypeStringList {
		t.Fatalf("expected allowedInternalCidrs to be string_list, got %s", byKey["allowedInternalCidrs"].Type)
	}

	// Defaults.
	def := LoadOCR(context.Background(), nil)
	if def.Enabled || def.Driver != "disabled" || def.HTTPFormat != "multipart" || def.TesseractBin != "tesseract" ||
		def.Languages != "chi_sim+eng" || def.TimeoutSeconds != 30 || def.MaxFileSizeMB != 25 || def.MaxPages != 20 ||
		def.MinTextCharsForFallback != 20 || !def.AutoIndexImages || !def.AutoFallbackScannedPDF {
		t.Fatalf("unexpected OCR defaults: %+v", def)
	}

	// Overrides including minTextCharsForFallback=0 and trimmed fields.
	loaded := LoadOCR(context.Background(), mapReader{
		OCRNamespace: `{
			"enabled": true,
			"driver": "HTTP",
			"endpoint": " https://ocr.internal/v1/ ",
			"apiToken": " secret-tok ",
			"httpFormat": "json_base64",
			"acceptsPdf": true,
			"tesseractBin": "/usr/bin/tesseract",
			"languages": "eng+jpn",
			"timeoutSeconds": 60,
			"maxFileSizeMb": 50,
			"maxPages": 40,
			"minTextCharsForFallback": 0,
			"allowedInternalCidrs": [" 10.0.0.0/8 ", "", "127.0.0.1/32"],
			"autoIndexImages": false,
			"autoFallbackScannedPdf": true
		}`,
	})
	if !loaded.Enabled || loaded.Driver != "http" || loaded.Endpoint != "https://ocr.internal/v1" ||
		loaded.APIToken != "secret-tok" || loaded.HTTPFormat != "json_base64" || !loaded.AcceptsPDF ||
		loaded.TesseractBin != "/usr/bin/tesseract" || loaded.Languages != "eng+jpn" ||
		loaded.TimeoutSeconds != 60 || loaded.MaxFileSizeMB != 50 || loaded.MaxPages != 40 ||
		loaded.MinTextCharsForFallback != 0 || !slices.Equal(loaded.AllowedInternalCIDRs, []string{"10.0.0.0/8", "127.0.0.1/32"}) ||
		loaded.AutoIndexImages || !loaded.AutoFallbackScannedPDF {
		t.Fatalf("unexpected loaded OCR settings: %+v", loaded)
	}

	conv := ToConverterOCRSettings(loaded)
	if conv.Driver != "http" || conv.Endpoint != "https://ocr.internal/v1" || conv.APIToken != "secret-tok" || !conv.AcceptsPDF {
		t.Fatalf("unexpected converted OCR settings: %+v", conv)
	}

	// Invalid enum and out-of-range numeric values fall back to defaults.
	bad := LoadOCR(context.Background(), mapReader{
		OCRNamespace: `{"driver":"unknown","httpFormat":"xml","timeoutSeconds":2,"maxFileSizeMb":999,"maxPages":0,"minTextCharsForFallback":-1}`,
	})
	if bad.Driver != "disabled" || bad.HTTPFormat != "multipart" || bad.TimeoutSeconds != 30 ||
		bad.MaxFileSizeMB != 25 || bad.MaxPages != 20 || bad.MinTextCharsForFallback != 20 {
		t.Fatalf("invalid OCR values should fall back to defaults, got %+v", bad)
	}
}
