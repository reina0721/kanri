package winresgen

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

// SysoOptions controls Windows PE resource generation (.syso) for a Go executable.
type SysoOptions struct {
	OutputPath       string
	Arch             string // "amd64" | "arm64" | "386"
	Version          string
	FileDescription  string
	ProductName      string
	InternalName     string
	OriginalFilename string
	CompanyName      string
	LegalCopyright   string
	IncludeIcon      bool
}

// RenderAppIcon256 draws a crisp 256x256 Kanri Desktop emblem (modern rounded sapphire squircle
// with geometric document + sync emblem) suitable for multi-size ICO and PE icon embedding.
func RenderAppIcon256() image.Image {
	const size = 256
	img := image.NewRGBA(image.Rect(0, 0, size, size))

	// Rounded squircle background with subtle sapphire gradient (#3B82F6 -> #1D4ED8)
	const pad = 14.0
	const rad = 52.0
	for y := 0; y < size; y++ {
		t := float64(y) / float64(size-1)
		bgR := uint8(math.Round(59*(1-t) + 29*t))
		bgG := uint8(math.Round(130*(1-t) + 78*t))
		bgB := uint8(math.Round(246*(1-t) + 216*t))

		for x := 0; x < size; x++ {
			fx, fy := float64(x)+0.5, float64(y)+0.5
			d := roundedRectSDF(fx-size/2.0, fy-size/2.0, size/2.0-pad, size/2.0-pad, rad)
			if d > 1.0 {
				continue
			}
			alpha := clamp01(0.5 - d)
			// Subtle top bevel highlight
			r, g, b := float64(bgR), float64(bgG), float64(bgB)
			if d > -3.5 && d < 0 && fy < size*0.5 {
				r = min(255, r+22)
				g = min(255, g+22)
				b = min(255, b+22)
			}
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(r),
				G: uint8(g),
				B: uint8(b),
				A: uint8(math.Round(alpha * 255)),
			})
		}
	}

	// Crisp white geometric "K" + open-book/sync accent centered inside the badge
	drawFilledRoundedRect(img, 64, 58, 30, 140, 12, color.RGBA{255, 255, 255, 255})
	// Upper diagonal arm of K
	drawThickSegment(img, 92, 128, 174, 68, 28, color.RGBA{255, 255, 255, 255})
	// Lower diagonal arm of K
	drawThickSegment(img, 108, 120, 178, 186, 28, color.RGBA{224, 242, 254, 255})
	// Sync accent dot at top-right
	drawFilledCircle(img, 184, 128, 15, color.RGBA{147, 197, 253, 255})

	return img
}

// BuildIcon builds a multi-resolution Windows ICO structure (16..256px).
func BuildIcon() (*winres.Icon, error) {
	return winres.NewIconFromResizedImage(RenderAppIcon256(), []int{16, 24, 32, 48, 64, 128, 256})
}

// WriteICO writes a multi-resolution kanri.ico file for NSIS and WiX installers.
func WriteICO(outputPath string) error {
	icon, err := BuildIcon()
	if err != nil {
		return err
	}
	f, err := os.Create(outputPath)
	if err != nil {
		return err
	}
	defer f.Close()
	return icon.SaveICO(f)
}

// WriteSyso compiles a Windows COFF resource (.syso) file containing Icon, VersionInfo,
// and a modern PerMonitorV2 DPI + LongPathAware + AsInvoker manifest.
func WriteSyso(opts SysoOptions) error {
	rs := winres.ResourceSet{}

	if opts.IncludeIcon {
		icon, err := BuildIcon()
		if err != nil {
			return fmt.Errorf("build icon: %w", err)
		}
		if err := rs.SetIcon(winres.ID(1), icon); err != nil {
			return fmt.Errorf("set icon: %w", err)
		}
	}

	verTuple := parseVersionTuple(opts.Version)
	vi := version.Info{
		FileVersion:    verTuple,
		ProductVersion: verTuple,
	}
	company := opts.CompanyName
	if company == "" {
		company = "Kanri"
	}
	product := opts.ProductName
	if product == "" {
		product = "Kanri Desktop"
	}
	desc := opts.FileDescription
	if desc == "" {
		desc = "Kanri Enterprise Knowledge Base Desktop Sync Client"
	}
	copyRight := opts.LegalCopyright
	if copyRight == "" {
		copyRight = "Copyright (c) Kanri Contributors"
	}
	verStr := strings.TrimPrefix(strings.TrimSpace(opts.Version), "v")
	if verStr == "" {
		verStr = "0.1.0"
	}

	_ = vi.Set(winres.LCIDDefault, version.CompanyName, company)
	_ = vi.Set(winres.LCIDDefault, version.FileDescription, desc)
	_ = vi.Set(winres.LCIDDefault, version.FileVersion, verStr)
	_ = vi.Set(winres.LCIDDefault, version.InternalName, opts.InternalName)
	_ = vi.Set(winres.LCIDDefault, version.LegalCopyright, copyRight)
	_ = vi.Set(winres.LCIDDefault, version.OriginalFilename, opts.OriginalFilename)
	_ = vi.Set(winres.LCIDDefault, version.ProductName, product)
	_ = vi.Set(winres.LCIDDefault, version.ProductVersion, verStr)
	rs.SetVersionInfo(vi)

	rs.SetManifest(winres.AppManifest{
		Identity: winres.AssemblyIdentity{
			Name:    "Kanri.Desktop",
			Version: verTuple,
		},
		Description:                  desc,
		Compatibility:                winres.Win10AndAbove,
		ExecutionLevel:               winres.AsInvoker,
		DPIAwareness:                 winres.DPIPerMonitorV2,
		HighResolutionScrollingAware: true,
		LongPathAware:                true,
		UseCommonControlsV6:          true,
	})

	arch := winres.ArchAMD64
	switch strings.ToLower(strings.TrimSpace(opts.Arch)) {
	case "arm64":
		arch = winres.ArchARM64
	case "386":
		arch = winres.ArchI386
	}

	f, err := os.Create(opts.OutputPath)
	if err != nil {
		return err
	}
	defer f.Close()
	return rs.WriteObject(f, arch)
}

func parseVersionTuple(raw string) [4]uint16 {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	var build uint16
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre := s[idx+1:]
		s = s[:idx]
		// Extract trailing numeric pre-release component (e.g. rc.19 -> 19) for the 4th Windows version slot
		fields := strings.FieldsFunc(pre, func(r rune) bool { return r < '0' || r > '9' })
		if len(fields) > 0 {
			if n, err := strconv.Atoi(fields[len(fields)-1]); err == nil && n >= 0 && n <= 65535 {
				build = uint16(n)
			}
		}
	}
	parts := strings.Split(s, ".")
	var out [4]uint16
	for i := 0; i < 3 && i < len(parts); i++ {
		if n, err := strconv.Atoi(parts[i]); err == nil && n >= 0 && n <= 65535 {
			out[i] = uint16(n)
		}
	}
	out[3] = build
	return out
}

func roundedRectSDF(px, py, bx, by, r float64) float64 {
	qx := math.Abs(px) - bx + r
	qy := math.Abs(py) - by + r
	return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func blendPixel(img *image.RGBA, x, y int, c color.RGBA, alpha float64) {
	if x < 0 || y < 0 || x >= img.Bounds().Dx() || y >= img.Bounds().Dy() || alpha <= 0 {
		return
	}
	dst := img.RGBAAt(x, y)
	a := clamp01(alpha * (float64(c.A) / 255.0))
	inv := 1.0 - a
	img.SetRGBA(x, y, color.RGBA{
		R: uint8(math.Round(float64(c.R)*a + float64(dst.R)*inv)),
		G: uint8(math.Round(float64(c.G)*a + float64(dst.G)*inv)),
		B: uint8(math.Round(float64(c.B)*a + float64(dst.B)*inv)),
		A: uint8(math.Min(255, math.Round(float64(dst.A)+255*a*(1-float64(dst.A)/255.0)))),
	})
}

func drawFilledRoundedRect(img *image.RGBA, x0, y0, w, h, r float64, c color.RGBA) {
	cx, cy := x0+w/2, y0+h/2
	for y := int(y0) - 2; y <= int(y0+h)+2; y++ {
		for x := int(x0) - 2; x <= int(x0+w)+2; x++ {
			d := roundedRectSDF(float64(x)+0.5-cx, float64(y)+0.5-cy, w/2, h/2, r)
			if d < 1.0 {
				blendPixel(img, x, y, c, clamp01(0.5-d))
			}
		}
	}
}

func drawFilledCircle(img *image.RGBA, cx, cy, r float64, c color.RGBA) {
	for y := int(cy-r) - 2; y <= int(cy+r)+2; y++ {
		for x := int(cx-r) - 2; x <= int(cx+r)+2; x++ {
			d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy) - r
			if d < 1.0 {
				blendPixel(img, x, y, c, clamp01(0.5-d))
			}
		}
	}
}

func drawThickSegment(img *image.RGBA, x1, y1, x2, y2, thickness float64, c color.RGBA) {
	r := thickness / 2.0
	dx, dy := x2-x1, y2-y1
	lenSq := dx*dx + dy*dy
	minX := int(math.Min(x1, x2)-r) - 2
	maxX := int(math.Max(x1, x2)+r) + 2
	minY := int(math.Min(y1, y2)-r) - 2
	maxY := int(math.Max(y1, y2)+r) + 2
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			t := 0.0
			if lenSq > 0 {
				t = clamp01(((px-x1)*dx + (py-y1)*dy) / lenSq)
			}
			projX, projY := x1+t*dx, y1+t*dy
			d := math.Hypot(px-projX, py-projY) - r
			if d < 1.0 {
				blendPixel(img, x, y, c, clamp01(0.5-d))
			}
		}
	}
}
