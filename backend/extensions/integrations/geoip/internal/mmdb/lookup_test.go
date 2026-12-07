package mmdb

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	configport "github.com/reina0721/kanri/backend/contracts/infra/config"
	"github.com/reina0721/kanri/backend/contracts/infra/geoip"
)

func TestGracefulUnconfiguredAndInvalidIP(t *testing.T) {
	cfg, err := Load(t.Context(), configport.Values{})
	if err != nil {
		t.Fatalf("Load empty: %v", err)
	}
	r := New(cfg.MMDBPath)
	if err := r.Open(t.Context()); err != nil {
		t.Fatalf("Open empty path must succeed: %v", err)
	}
	defer func() {
		if err := r.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()

	loc, found, err := r.LookupIP(t.Context(), netip.MustParseAddr("203.0.113.10"), []string{"zh-Hans", "en"})
	if err != nil || found || loc != (geoip.Location{}) {
		t.Fatalf("unconfigured LookupIP = (%+v, %v, %v), want empty/false/nil", loc, found, err)
	}

	loc, found, err = r.LookupIP(t.Context(), netip.Addr{}, []string{"en"})
	if err != nil || found || loc != (geoip.Location{}) {
		t.Fatalf("invalid IP LookupIP = (%+v, %v, %v), want empty/false/nil", loc, found, err)
	}
}

func TestOpenMissingExplicitPathReturnsError(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.mmdb")
	r := New(missing)
	if err := r.Open(t.Context()); err == nil {
		t.Fatalf("expected error opening missing explicit MMDB path %s", missing)
	}
}

func TestSelectLocalizedNameNegotiation(t *testing.T) {
	names := map[string]string{
		"en":    "Guangdong",
		"zh-CN": "广东",
		"ja":    "広東省",
		"pt-BR": "Cantão",
	}
	for _, tc := range []struct {
		name    string
		locales []string
		want    string
	}{
		{"zh-Hans maps to zh-CN", []string{"zh-Hans"}, "广东"},
		{"zh-Hans-CN maps to zh-CN", []string{"zh-Hans-CN"}, "广东"},
		{"zh_CN underscore maps to zh-CN", []string{"zh_CN"}, "广东"},
		{"zh-Hant falls back to zh-CN when zh-TW absent", []string{"zh-Hant"}, "广东"},
		{"en-US falls back to en", []string{"en-US"}, "Guangdong"},
		{"exact pt-BR", []string{"pt-BR", "en"}, "Cantão"},
		{"priority order prefers first matching locale", []string{"fr-FR", "ja-JP", "en"}, "広東省"},
		{"unknown locale falls back to en", []string{"de-DE"}, "Guangdong"},
		{"empty locales falls back to en", nil, "Guangdong"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := SelectLocalizedName(names, tc.locales); got != tc.want {
				t.Fatalf("SelectLocalizedName(%v) = %q, want %q", tc.locales, got, tc.want)
			}
		})
	}

	// Deterministic fallback when English is absent.
	noEn := map[string]string{"ja": "東京", "fr": "Tokyo"}
	if got := SelectLocalizedName(noEn, []string{"es"}); got != "Tokyo" {
		t.Fatalf("deterministic fallback without en = %q, want Tokyo", got)
	}
}

func TestLookupRealMMDBFile(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test-city.mmdb")
	if err := os.WriteFile(dbPath, buildTestCityMMDB(), 0o600); err != nil {
		t.Fatalf("write test mmdb: %v", err)
	}

	r := New(dbPath)
	if err := r.Open(t.Context()); err != nil {
		t.Fatalf("Open test mmdb: %v", err)
	}
	defer func() {
		if err := r.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()

	// Match IPv4 in 203.0.113.0/24
	loc, found, err := r.LookupIP(t.Context(), netip.MustParseAddr("203.0.113.42"), []string{"zh-Hans", "en"})
	if err != nil || !found {
		t.Fatalf("LookupIP zh-Hans = (%+v, %v, %v)", loc, found, err)
	}
	if loc.CountryCode != "CN" || loc.CountryName != "中国" || loc.RegionCode != "SH" || loc.RegionName != "上海" || loc.CityName != "上海" {
		t.Fatalf("unexpected zh-Hans location: %+v", loc)
	}

	// Match IPv4-mapped IPv6 address in English
	mapped := netip.MustParseAddr("::ffff:203.0.113.99")
	locEn, found, err := r.LookupIP(t.Context(), mapped, []string{"en-US"})
	if err != nil || !found {
		t.Fatalf("LookupIP mapped en-US = (%+v, %v, %v)", locEn, found, err)
	}
	if locEn.CountryName != "China" || locEn.RegionName != "Shanghai" || locEn.CityName != "Shanghai" {
		t.Fatalf("unexpected en-US location: %+v", locEn)
	}

	// Unmatched IP returns not found
	_, found, err = r.LookupIP(t.Context(), netip.MustParseAddr("198.51.100.1"), []string{"en"})
	if err != nil || found {
		t.Fatalf("expected unmatched IP not found, got found=%v err=%v", found, err)
	}
}

// buildTestCityMMDB synthesizes a minimal valid MaxMind DB v2 file mapping 203.0.113.0/24.
func buildTestCityMMDB() []byte {
	// IPv4 address 203.0.113.0 in an IPv6 MMDB tree sits at ::/96 + 203.0.113.0/24 = 120 prefix bits.
	prefixBits := make([]byte, 120)
	v4 := [4]byte{203, 0, 113, 0}
	for i := 0; i < 24; i++ {
		byteIdx := i / 8
		bitIdx := 7 - (i % 8)
		prefixBits[96+i] = (v4[byteIdx] >> bitIdx) & 1
	}

	nodeCount := uint32(len(prefixBits))
	dataOffsetRecord := nodeCount + 16 // points to offset 0 in data section

	// Build 24-bit record search tree: each node is 6 bytes (3-byte left, 3-byte right).
	var tree bytes.Buffer
	for i, bit := range prefixBits {
		left, right := nodeCount, nodeCount // nodeCount == not found
		next := uint32(i + 1)
		if i == len(prefixBits)-1 {
			next = dataOffsetRecord
		}
		if bit == 0 {
			left = next
		} else {
			right = next
		}
		tree.Write([]byte{byte(left >> 16), byte(left >> 8), byte(left)})
		tree.Write([]byte{byte(right >> 16), byte(right >> 8), byte(right)})
	}

	// Build city record map at offset 0 of data section.
	var data bytes.Buffer
	writeMapHeader(&data, 3)
	writeUTF8(&data, "country")
	writeMapHeader(&data, 2)
	writeUTF8(&data, "iso_code")
	writeUTF8(&data, "CN")
	writeUTF8(&data, "names")
	writeMapHeader(&data, 2)
	writeUTF8(&data, "en")
	writeUTF8(&data, "China")
	writeUTF8(&data, "zh-CN")
	writeUTF8(&data, "中国")

	writeUTF8(&data, "subdivisions")
	writeArrayHeader(&data, 1)
	writeMapHeader(&data, 2)
	writeUTF8(&data, "iso_code")
	writeUTF8(&data, "SH")
	writeUTF8(&data, "names")
	writeMapHeader(&data, 2)
	writeUTF8(&data, "en")
	writeUTF8(&data, "Shanghai")
	writeUTF8(&data, "zh-CN")
	writeUTF8(&data, "上海")

	writeUTF8(&data, "city")
	writeMapHeader(&data, 1)
	writeUTF8(&data, "names")
	writeMapHeader(&data, 2)
	writeUTF8(&data, "en")
	writeUTF8(&data, "Shanghai")
	writeUTF8(&data, "zh-CN")
	writeUTF8(&data, "上海")

	// Build metadata map.
	var meta bytes.Buffer
	writeMapHeader(&meta, 7)
	writeUTF8(&meta, "binary_format_major_version")
	writeUint16(&meta, 2)
	writeUTF8(&meta, "binary_format_minor_version")
	writeUint16(&meta, 0)
	writeUTF8(&meta, "build_epoch")
	writeUint64(&meta, 1700000000)
	writeUTF8(&meta, "database_type")
	writeUTF8(&meta, "GeoLite2-City")
	writeUTF8(&meta, "ip_version")
	writeUint16(&meta, 6)
	writeUTF8(&meta, "node_count")
	writeUint32(&meta, nodeCount)
	writeUTF8(&meta, "record_size")
	writeUint16(&meta, 24)

	var out bytes.Buffer
	out.Write(tree.Bytes())
	out.Write(make([]byte, 16))
	out.Write(data.Bytes())
	out.WriteString("\xab\xcd\xefMaxMind.com")
	out.Write(meta.Bytes())
	return out.Bytes()
}

func writeUTF8(buf *bytes.Buffer, s string) {
	buf.WriteByte(byte((2 << 5) | len(s)))
	buf.WriteString(s)
}

func writeMapHeader(buf *bytes.Buffer, count int) {
	buf.WriteByte(byte((7 << 5) | count))
}

func writeArrayHeader(buf *bytes.Buffer, count int) {
	buf.WriteByte(byte(count)) // extended type control byte (top 3 bits = 0)
	buf.WriteByte(4)           // extended type 11 (array) - 7 = 4
}

func writeUint16(buf *bytes.Buffer, v uint16) {
	var b [2]byte
	binary.BigEndian.PutUint16(b[:], v)
	buf.WriteByte(byte((5 << 5) | 2))
	buf.Write(b[:])
}

func writeUint32(buf *bytes.Buffer, v uint32) {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], v)
	buf.WriteByte(byte((6 << 5) | 4))
	buf.Write(b[:])
}

func writeUint64(buf *bytes.Buffer, v uint64) {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], v)
	buf.WriteByte(8) // extended type control byte, 8 bytes payload
	buf.WriteByte(2) // extended type 9 (uint64) - 7 = 2
	buf.Write(b[:])
}
