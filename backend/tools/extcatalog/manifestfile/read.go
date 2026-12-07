// Package manifestfile reads on-disk profile and extension declarations into normalized SPI values.
package manifestfile

import (
	"bytes"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/spi"
)

type ExtensionFile struct {
	spi.Manifest
	Build string `json:"build,omitempty"`
}

// The standard decoder is deliberately permissive about duplicate and
// case-insensitive fields. Declarations are an interchange protocol: a typo
// must not silently weaken a requirement or change which unit is selected.
func Read(path string, dest any) error {
	switch dest.(type) {
	case *spi.Manifest, *spi.Profile, *ExtensionFile:
	default:
		return fmt.Errorf("%s: unsupported declaration destination %T", path, dest)
	}
	if reflect.ValueOf(dest).IsNil() {
		return fmt.Errorf("%s: nil declaration destination", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	typ := reflect.TypeOf(dest).Elem()
	reader := declarationReader{Decoder: json.NewDecoder(bytes.NewReader(data)), data: data}
	switch dest.(type) {
	case *ExtensionFile, *spi.Manifest:
		var envelope struct{ Format int }
		if err = json.Unmarshal(data, &envelope); err != nil {
			return declarationError(path, data, 0, err)
		}
		if !spi.SupportedManifestFormat(envelope.Format) {
			return fmt.Errorf("%s: unsupported manifest format %d", path, envelope.Format)
		}
		reader.format = envelope.Format
	}
	if err = reader.shape(typ, false); err != nil {
		return declarationError(path, data, reader.InputOffset(), err)
	}
	if _, err = reader.Token(); err != io.EOF {
		return fmt.Errorf("%s: trailing input", path)
	}
	parsed := reflect.New(typ)
	if err = json.Unmarshal(reader.expandedJSON(), parsed.Interface()); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if profile, ok := parsed.Interface().(*spi.Profile); ok && profile.Format != spi.Format {
		return fmt.Errorf("%s: unsupported profile format %d", path, profile.Format)
	}
	reflect.ValueOf(dest).Elem().Set(parsed.Elem())
	return nil
}

func declarationError(path string, data []byte, offset int64, err error) error {
	if syntax, ok := errors.AsType[*json.SyntaxError](err); ok {
		offset = syntax.Offset
	}
	before := data[:min(int64(len(data)), max(0, offset-1))]
	line := 1 + bytes.Count(before, []byte{'\n'})
	column := len(before) - bytes.LastIndexByte(before, '\n')
	return fmt.Errorf("%s:%d:%d: %w", path, line, column, err)
}

type spanEdit struct {
	start, end int64
	object     []byte
}

type declarationReader struct {
	*json.Decoder
	data   []byte
	format int
	spans  []spanEdit
}

// Only a v2 requires.range can use the short major.minor spelling. Expand its
// token before ordinary typed decoding, leaving spi.Span and v1 readers strict.
func (dec *declarationReader) expandedJSON() []byte {
	if len(dec.spans) == 0 {
		return dec.data
	}
	var out bytes.Buffer
	var offset int64
	for _, edit := range dec.spans {
		out.Write(dec.data[offset:edit.start])
		out.Write(edit.object)
		offset = edit.end
	}
	out.Write(dec.data[offset:])
	return out.Bytes()
}

func (dec *declarationReader) shape(typ reflect.Type, compactRange bool) error {
	before := dec.InputOffset()
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if tok == nil {
		return fmt.Errorf("null is not a declaration value")
	}
	if short, ok := tok.(string); compactRange && ok {
		var version spi.Version
		if err := version.UnmarshalText([]byte(short + ".0")); err != nil || version.Major == 0 {
			return fmt.Errorf("invalid compact capability range %q (want major.minor)", short)
		}
		object, err := json.Marshal(spi.Span{Major: version.Major, MinMinor: version.Minor, MaxMinor: version.Minor})
		if err != nil {
			return err
		}
		end := dec.InputOffset()
		// InputOffset before Token also covers the colon and surrounding whitespace.
		start := before + int64(bytes.IndexByte(dec.data[before:end], '"'))
		dec.spans = append(dec.spans, spanEdit{start, end, object})
		return nil
	}
	if reflect.PointerTo(typ).Implements(reflect.TypeFor[encoding.TextUnmarshaler]()) {
		if _, ok := tok.(string); !ok {
			return fmt.Errorf("expected a version string")
		}
		return nil
	}
	switch typ.Kind() {
	case reflect.Struct, reflect.Map:
		if tok != json.Delim('{') {
			return fmt.Errorf("expected object for %s", typ)
		}
		fields := map[string]reflect.StructField{}
		if typ.Kind() == reflect.Struct {
			for _, field := range reflect.VisibleFields(typ) {
				if field.IsExported() && !field.Anonymous && (field.Tag.Get("manifestMin") != "2" || dec.format == spi.NamedFormat) {
					fields[strings.Split(field.Tag.Get("json"), ",")[0]] = field
				}
			}
		}
		seen := map[string]bool{}
		for dec.More() {
			t, e := dec.Token()
			if e != nil {
				return e
			}
			key := t.(string)
			if seen[key] {
				return fmt.Errorf("duplicate field %q", key)
			}
			seen[key] = true
			var next reflect.Type
			if typ.Kind() == reflect.Map {
				next = typ.Elem()
			} else {
				f, ok := fields[key]
				if !ok {
					return fmt.Errorf("unknown field %q", key)
				}
				next = f.Type
			}
			short := dec.format == spi.NamedFormat && typ == reflect.TypeFor[spi.Need]() && key == "range"
			if err := dec.shape(next, short); err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
		}
		for key, f := range fields {
			if !strings.Contains(f.Tag.Get("json"), ",omitempty") && !seen[key] {
				return fmt.Errorf("missing field %q", key)
			}
		}
		_, err = dec.Token()
		return err
	case reflect.Slice:
		if tok != json.Delim('[') {
			return fmt.Errorf("expected array for %s", typ)
		}
		for dec.More() {
			if err := dec.shape(typ.Elem(), false); err != nil {
				return err
			}
		}
		_, err = dec.Token()
		return err
	default:
		if _, ok := tok.(json.Delim); ok {
			return fmt.Errorf("unexpected nested value for %s", typ)
		}
		return nil
	}
}
