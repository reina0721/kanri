package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/pdfcpu/pdfcpu/pkg/font"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"golang.org/x/image/font/opentype"
)

const cjkFontAlias = "KanriCJK"

type cachedFont struct {
	key  string
	path string
	data []byte
}

var (
	fontCacheMu sync.Mutex
	fontCache   cachedFont

	parsedFontMu   sync.Mutex
	parsedFontHash string
	parsedFont     *opentype.Font

	pdfcpuFontMu       sync.Mutex
	pdfcpuFontHash     string
	pdfcpuConfigRoot   string
	pdfcpuFontBaseName string
	pdfcpuBaseConf     *model.Configuration
)

// isTrueTypeSFNT checks whether data begins with a standalone TrueType (.ttf) sfnt header
// (required by both fpdf.AddUTF8FontFromBytes and pdfcpu.InstallFontFromBytesQuiet).
func isTrueTypeSFNT(data []byte) bool {
	if len(data) < 12 {
		return false
	}
	// Standard TrueType: 0x00010000 or "true"
	return (data[0] == 0x00 && data[1] == 0x01 && data[2] == 0x00 && data[3] == 0x00) ||
		bytes.Equal(data[:4], []byte("true"))
}

// extractTrueTypeFromBytes returns standalone TrueType (.ttf) SFNT bytes.
// If data is already a standalone TrueType font it is returned as-is.
// If data is a TrueType Collection (.ttc, magic "ttcf"), the first TrueType face
// is extracted into a self-contained SFNT buffer with rewritten table offsets.
func extractTrueTypeFromBytes(data []byte) ([]byte, bool) {
	if isTrueTypeSFNT(data) {
		return data, true
	}
	if len(data) < 16 || !bytes.Equal(data[:4], []byte("ttcf")) {
		return nil, false
	}
	numFonts := binary.BigEndian.Uint32(data[8:12])
	if numFonts == 0 || numFonts > 256 {
		return nil, false
	}
	headerEnd := uint64(12) + uint64(numFonts)*4
	if headerEnd > uint64(len(data)) {
		return nil, false
	}
	for i := uint32(0); i < numFonts; i++ {
		faceOffset := uint64(binary.BigEndian.Uint32(data[12+i*4 : 16+i*4]))
		if faceOffset+12 > uint64(len(data)) {
			continue
		}
		sfntHdr := data[faceOffset : faceOffset+12]
		if !isTrueTypeSFNT(sfntHdr) {
			continue
		}
		numTables := uint64(binary.BigEndian.Uint16(sfntHdr[4:6]))
		if numTables == 0 || numTables > 512 {
			continue
		}
		recordsEnd := faceOffset + 12 + numTables*16
		if recordsEnd > uint64(len(data)) {
			continue
		}
		outHeaderSize := 12 + numTables*16
		totalSize := outHeaderSize
		valid := true
		for t := uint64(0); t < numTables; t++ {
			recOff := faceOffset + 12 + t*16
			tblOff := uint64(binary.BigEndian.Uint32(data[recOff+8 : recOff+12]))
			tblLen := uint64(binary.BigEndian.Uint32(data[recOff+12 : recOff+16]))
			if tblOff+tblLen > uint64(len(data)) || tblLen > 64<<20 {
				valid = false
				break
			}
			padded := (tblLen + 3) &^ 3
			totalSize += padded
		}
		if !valid || totalSize > 64<<20 {
			continue
		}
		out := make([]byte, totalSize)
		copy(out[:12], sfntHdr)
		curOff := outHeaderSize
		for t := uint64(0); t < numTables; t++ {
			srcRec := faceOffset + 12 + t*16
			dstRec := 12 + t*16
			tblOff := uint64(binary.BigEndian.Uint32(data[srcRec+8 : srcRec+12]))
			tblLen := uint64(binary.BigEndian.Uint32(data[srcRec+12 : srcRec+16]))
			copy(out[dstRec:dstRec+8], data[srcRec:srcRec+8]) // tag + checksum
			binary.BigEndian.PutUint32(out[dstRec+8:dstRec+12], uint32(curOff))
			binary.BigEndian.PutUint32(out[dstRec+12:dstRec+16], uint32(tblLen))
			copy(out[curOff:curOff+tblLen], data[tblOff:tblOff+tblLen])
			curOff += (tblLen + 3) &^ 3
		}
		if isTrueTypeSFNT(out) {
			return out, true
		}
	}
	return nil, false
}

func isLikelyCJKFontName(name string) bool {
	lower := strings.ToLower(name)
	for _, token := range []string{
		"droidsansfallback", "noto", "cjk", "wqy", "wenquanyi", "sourcehan",
		"uming", "ukai", "simhei", "simsun", "simkai", "simfang", "msyh",
		"deng", "malgun", "pingfang", "heiti", "songti", "ipa", "nanum", "unifont",
	} {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

func scanSystemCJKFonts(roots []string) []string {
	var cjk []string
	seen := map[string]struct{}{}
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(d.Name()))
			if ext != ".ttf" && ext != ".ttc" {
				return nil
			}
			if !isLikelyCJKFontName(d.Name()) {
				return nil
			}
			if _, ok := seen[p]; ok {
				return nil
			}
			seen[p] = struct{}{}
			cjk = append(cjk, p)
			return nil
		})
	}
	return cjk
}

func candidateCJKFontPaths(configured string) []string {
	var out []string
	if trimmed := strings.TrimSpace(configured); trimmed != "" {
		out = append(out, trimmed)
	}
	switch runtime.GOOS {
	case "windows":
		fontsDir := `C:\Windows\Fonts`
		out = append(out,
			filepath.Join(fontsDir, "msyh.ttc"),
			filepath.Join(fontsDir, "simhei.ttf"),
			filepath.Join(fontsDir, "Deng.ttf"),
			filepath.Join(fontsDir, "simsun.ttc"),
			filepath.Join(fontsDir, "simkai.ttf"),
			filepath.Join(fontsDir, "simfang.ttf"),
			filepath.Join(fontsDir, "malgun.ttf"),
			filepath.Join(fontsDir, "NotoSansSC-VF.ttf"),
		)
	case "darwin":
		out = append(out,
			"/System/Library/Fonts/PingFang.ttc",
			"/System/Library/Fonts/STHeiti Medium.ttc",
			"/System/Library/Fonts/Supplemental/Arial Unicode.ttf",
			"/Library/Fonts/Arial Unicode.ttf",
			"/System/Library/Fonts/Supplemental/Songti.ttc",
			"/System/Library/Fonts/Supplemental/Songti.ttf",
		)
	default:
		out = append(out,
			"/usr/share/fonts/droid/DroidSansFallbackFull.ttf",
			"/usr/share/fonts/truetype/droid/DroidSansFallbackFull.ttf",
			"/usr/share/fonts/truetype/noto/NotoSansSC-Regular.ttf",
			"/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttf",
			"/usr/share/fonts/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/opentype/noto/NotoSansSC-Regular.ttf",
			"/usr/share/fonts/font-wqy-zenhei/wqy-zenhei.ttc",
			"/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
			"/usr/share/fonts/truetype/wqy/wqy-zenhei.ttf",
			"/usr/share/fonts/truetype/wqy/wqy-microhei.ttc",
			"/usr/share/fonts/truetype/wqy/wqy-microhei.ttf",
			"/usr/share/fonts/truetype/arphic/uming.ttc",
			"/usr/share/fonts/truetype/arphic/uming.ttf",
		)
		out = append(out, scanSystemCJKFonts([]string{"/usr/share/fonts", "/usr/local/share/fonts"})...)
	}
	return out
}

// resolveCJKFont loads and caches TrueType CJK font bytes from either the operator-configured
// path or standard OS font locations (supporting both .ttf and .ttc collections).
// Returns nil when no usable TrueType font is installed.
func resolveCJKFont(configuredPath string) ([]byte, string) {
	key := strings.TrimSpace(configuredPath)
	fontCacheMu.Lock()
	defer fontCacheMu.Unlock()

	if fontCache.key == key && len(fontCache.data) > 0 {
		return fontCache.data, fontCache.path
	}
	for _, p := range candidateCJKFontPaths(key) {
		info, err := os.Stat(p)
		if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > 128<<20 {
			continue
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		ttf, ok := extractTrueTypeFromBytes(raw)
		if !ok {
			continue
		}
		fontCache = cachedFont{key: key, path: p, data: ttf}
		return ttf, p
	}
	return nil, ""
}

func containsNonASCII(s string) bool {
	for _, r := range s {
		if r > 127 {
			return true
		}
	}
	return false
}

// resolveParsedCJKFont parses and caches the OpenType font singleton for fast image/raster watermarking.
func resolveParsedCJKFont(configuredPath string) (*opentype.Font, string) {
	ttfBytes, _ := resolveCJKFont(configuredPath)
	if len(ttfBytes) == 0 {
		return nil, ""
	}
	sum := sha256.Sum256(ttfBytes)
	hashHex := hex.EncodeToString(sum[:8])

	parsedFontMu.Lock()
	defer parsedFontMu.Unlock()
	if parsedFont != nil && parsedFontHash == hashHex {
		return parsedFont, hashHex
	}
	parsed, err := opentype.Parse(ttfBytes)
	if err != nil {
		return nil, ""
	}
	parsedFont = parsed
	parsedFontHash = hashHex
	return parsed, hashHex
}

// preparePDFCPUConfigWithCJKFont configures an isolated pdfcpu user-font configuration with
// the resolved CJK TrueType font installed so non-ASCII watermarks render real CJK glyphs.
// The loaded configuration is cached in memory to avoid disk configuration reloads per call.
func preparePDFCPUConfigWithCJKFont(ctx context.Context, configuredPath string) (*model.Configuration, string, bool) {
	ttfBytes, _ := resolveCJKFont(configuredPath)
	if len(ttfBytes) == 0 {
		return nil, "", false
	}
	sum := sha256.Sum256(ttfBytes)
	hashHex := hex.EncodeToString(sum[:8])

	pdfcpuFontMu.Lock()
	defer pdfcpuFontMu.Unlock()

	if pdfcpuConfigRoot == "" || pdfcpuFontHash != hashHex || pdfcpuBaseConf == nil {
		root := filepath.Join(os.TempDir(), "kanri-pdfcpu-fonts-"+hashHex)
		if err := os.MkdirAll(root, 0o700); err != nil {
			return nil, "", false
		}
		conf, err := model.LoadConfiguration(root)
		if err != nil {
			return nil, "", false
		}
		fontDir, ok := conf.UserFontStore()
		if !ok || fontDir == "" {
			return nil, "", false
		}
		if err := os.MkdirAll(fontDir, 0o700); err != nil {
			return nil, "", false
		}
		// Install into the isolated font directory; pdfcpu registers the font under its embedded PostScript name.
		if err := font.InstallFontFromBytesQuiet(fontDir, cjkFontAlias, ttfBytes); err != nil {
			return nil, "", false
		}
		installedName := ""
		if entries, rErr := os.ReadDir(fontDir); rErr == nil {
			for _, ent := range entries {
				if ent.IsDir() {
					continue
				}
				if base, ok := strings.CutSuffix(ent.Name(), ".gob"); ok && base != "" {
					installedName = base
					break
				}
			}
		}
		if installedName == "" {
			return nil, "", false
		}
		conf.ValidationMode = model.ValidationRelaxed
		repo := font.RepositoryForDir(fontDir)
		if supported, sErr := repo.SupportedFont(ctx, installedName); sErr != nil || !supported {
			return nil, "", false
		}
		pdfcpuConfigRoot = root
		pdfcpuFontHash = hashHex
		pdfcpuFontBaseName = installedName
		pdfcpuBaseConf = conf
	}

	cloned := *pdfcpuBaseConf
	cloned.ValidationMode = model.ValidationRelaxed
	return &cloned, pdfcpuFontBaseName, true
}
