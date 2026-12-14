package engine

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
)

func buildSyntheticTTC(tableTag [4]byte, tableData []byte) []byte {
	// Minimal valid TTC v1.0 with 1 TrueType face and 1 table.
	var buf bytes.Buffer
	buf.WriteString("ttcf")
	_ = binary.Write(&buf, binary.BigEndian, uint32(0x00010000)) // version 1.0
	_ = binary.Write(&buf, binary.BigEndian, uint32(1))          // numFonts
	faceOffset := uint32(16)
	_ = binary.Write(&buf, binary.BigEndian, faceOffset)

	// SFNT offset table at offset 16 (12 bytes) + 1 table record (16 bytes) = table starts at offset 44.
	_ = binary.Write(&buf, binary.BigEndian, uint32(0x00010000)) // TrueType sfntVersion
	_ = binary.Write(&buf, binary.BigEndian, uint16(1))          // numTables
	_ = binary.Write(&buf, binary.BigEndian, uint16(16))         // searchRange
	_ = binary.Write(&buf, binary.BigEndian, uint16(0))          // entrySelector
	_ = binary.Write(&buf, binary.BigEndian, uint16(0))          // rangeShift

	tableOffset := uint32(44)
	buf.Write(tableTag[:])
	_ = binary.Write(&buf, binary.BigEndian, uint32(0x12345678))        // checksum
	_ = binary.Write(&buf, binary.BigEndian, tableOffset)               // offset in TTC
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(tableData)))    // length
	buf.Write(tableData)
	return buf.Bytes()
}

func TestExtractTrueTypeFromTTCRewritesOffsets(t *testing.T) {
	payload := []byte("HEAD-TABLE-PAYLOAD")
	ttc := buildSyntheticTTC([4]byte{'h', 'e', 'a', 'd'}, payload)

	ttf, ok := extractTrueTypeFromBytes(ttc)
	if !ok {
		t.Fatal("expected extractTrueTypeFromBytes to succeed on valid TTC")
	}
	if !isTrueTypeSFNT(ttf) {
		t.Fatal("extracted bytes do not start with TrueType SFNT header")
	}
	gotOff := binary.BigEndian.Uint32(ttf[20:24])
	gotLen := binary.BigEndian.Uint32(ttf[24:28])
	if gotOff != 28 || int(gotLen) != len(payload) {
		t.Fatalf("unexpected rewritten table record: offset=%d len=%d", gotOff, gotLen)
	}
	if !bytes.Equal(ttf[gotOff:gotOff+gotLen], payload) {
		t.Fatalf("table payload mismatch: got %q want %q", ttf[gotOff:gotOff+gotLen], payload)
	}

	if _, ok := extractTrueTypeFromBytes([]byte("not-a-font")); ok {
		t.Fatal("malformed font bytes must be rejected")
	}
}

func TestTIFFTranscodeAndGIFBMPWatermarkSupport(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 64, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 64; x++ {
			src.Set(x, y, color.NRGBA{R: 30, G: 120, B: 210, A: 255})
		}
	}

	// 1. TIFF without watermark transcodes cleanly to PNG for browser preview.
	var tiffBuf bytes.Buffer
	if err := tiff.Encode(&tiffBuf, src, nil); err != nil {
		t.Fatalf("tiff.Encode: %v", err)
	}
	res, err := WatermarkImageWithFont(t.Context(), docpreview.ImageWatermarkRequest{
		Data:     tiffBuf.Bytes(),
		MIMEType: "image/tiff",
		Filename: "scan.tiff",
		Text:     "",
	}, "")
	if err != nil {
		t.Fatalf("TIFF transcode failed: %v", err)
	}
	if res.MIMEType != "image/png" {
		t.Fatalf("TIFF transcode MIME = %q, want image/png", res.MIMEType)
	}
	if _, err := png.Decode(bytes.NewReader(res.Data)); err != nil {
		t.Fatalf("TIFF transcoded output is not valid PNG: %v", err)
	}

	// 2. BMP with ASCII watermark decodes and outputs PNG.
	var bmpBuf bytes.Buffer
	if err := bmp.Encode(&bmpBuf, src); err != nil {
		t.Fatalf("bmp.Encode: %v", err)
	}
	bmpRes, err := WatermarkImageWithFont(t.Context(), docpreview.ImageWatermarkRequest{
		Data:     bmpBuf.Bytes(),
		MIMEType: "image/bmp",
		Filename: "diagram.bmp",
		Text:     "CONFIDENTIAL",
	}, "")
	if err != nil || bmpRes.MIMEType != "image/png" {
		t.Fatalf("BMP watermark failed: res=%+v err=%v", bmpRes.MIMEType, err)
	}

	// 3. GIF with ASCII watermark decodes and outputs PNG.
	var gifBuf bytes.Buffer
	if err := gif.Encode(&gifBuf, src, nil); err != nil {
		t.Fatalf("gif.Encode: %v", err)
	}
	gifRes, err := WatermarkImageWithFont(t.Context(), docpreview.ImageWatermarkRequest{
		Data:     gifBuf.Bytes(),
		MIMEType: "image/gif",
		Filename: "anim.gif",
		Text:     "INTERNAL",
	}, "")
	if err != nil || gifRes.MIMEType != "image/png" {
		t.Fatalf("GIF watermark failed: res=%+v err=%v", gifRes.MIMEType, err)
	}

	// 4. ErrCJKFontUnavailable wraps docpreview.ErrFontUnavailable so cross-leaf handlers classify it accurately.
	if !errors.Is(ErrCJKFontUnavailable, docpreview.ErrFontUnavailable) {
		t.Fatal("ErrCJKFontUnavailable must wrap docpreview.ErrFontUnavailable")
	}
}
