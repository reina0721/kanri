package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/pdfcpu/pdfcpu/pkg/font"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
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

	pdfcpuFontMu       sync.Mutex
	pdfcpuFontHash     string
	pdfcpuConfigRoot   string
	pdfcpuFontBaseName string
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

func candidateCJKFontPaths(configured string) []string {
	var out []string
	if trimmed := strings.TrimSpace(configured); trimmed != "" {
		out = append(out, trimmed)
	}
	switch runtime.GOOS {
	case "windows":
		fontsDir := `C:\Windows\Fonts`
		out = append(out,
			filepath.Join(fontsDir, "simhei.ttf"),
			filepath.Join(fontsDir, "Deng.ttf"),
			filepath.Join(fontsDir, "simkai.ttf"),
			filepath.Join(fontsDir, "simfang.ttf"),
			filepath.Join(fontsDir, "malgun.ttf"),
			filepath.Join(fontsDir, "NotoSansSC-VF.ttf"),
		)
	case "darwin":
		out = append(out,
			"/System/Library/Fonts/Supplemental/Arial Unicode.ttf",
			"/Library/Fonts/Arial Unicode.ttf",
			"/System/Library/Fonts/Supplemental/Songti.ttf",
		)
	default:
		out = append(out,
			"/usr/share/fonts/truetype/noto/NotoSansSC-Regular.ttf",
			"/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttf",
			"/usr/share/fonts/truetype/wqy/wqy-zenhei.ttf",
			"/usr/share/fonts/truetype/wqy/wqy-microhei.ttf",
			"/usr/share/fonts/truetype/droid/DroidSansFallbackFull.ttf",
			"/usr/share/fonts/truetype/arphic/uming.ttf",
			"/usr/share/fonts/opentype/noto/NotoSansSC-Regular.ttf",
			"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
		)
	}
	return out
}

// resolveCJKFont loads and caches TrueType CJK font bytes from either the operator-configured
// path or standard OS font locations. Returns nil when no usable TTF font is installed.
func resolveCJKFont(configuredPath string) ([]byte, string) {
	key := strings.TrimSpace(configuredPath)
	fontCacheMu.Lock()
	defer fontCacheMu.Unlock()

	if fontCache.key == key && len(fontCache.data) > 0 {
		return fontCache.data, fontCache.path
	}
	for _, p := range candidateCJKFontPaths(key) {
		info, err := os.Stat(p)
		if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > 64<<20 {
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil || !isTrueTypeSFNT(data) {
			continue
		}
		fontCache = cachedFont{key: key, path: p, data: data}
		return data, p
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

// preparePDFCPUConfigWithCJKFont configures an isolated pdfcpu user-font configuration with
// the resolved CJK TrueType font installed so non-ASCII watermarks render real CJK glyphs.
func preparePDFCPUConfigWithCJKFont(ctx context.Context, configuredPath string) (*model.Configuration, string, bool) {
	ttfBytes, _ := resolveCJKFont(configuredPath)
	if len(ttfBytes) == 0 {
		return nil, "", false
	}
	sum := sha256.Sum256(ttfBytes)
	hashHex := hex.EncodeToString(sum[:8])

	pdfcpuFontMu.Lock()
	defer pdfcpuFontMu.Unlock()

	if pdfcpuConfigRoot == "" || pdfcpuFontHash != hashHex {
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
		pdfcpuConfigRoot = root
		pdfcpuFontHash = hashHex
		pdfcpuFontBaseName = installedName
	}

	conf, err := model.LoadConfiguration(pdfcpuConfigRoot)
	if err != nil {
		return nil, "", false
	}
	conf.ValidationMode = model.ValidationRelaxed
	// Validate the installed font repository can serve the font cleanly.
	if fontDir, ok := conf.UserFontStore(); ok && fontDir != "" {
		repo := font.RepositoryForDir(fontDir)
		if supported, sErr := repo.SupportedFont(ctx, pdfcpuFontBaseName); sErr != nil || !supported {
			return nil, "", false
		}
	}
	return conf, pdfcpuFontBaseName, true
}
