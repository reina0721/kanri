package app

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"

	"github.com/reina0721/kanri/desktop-win/internal/engine"
)

// TrayIcons holds crisp 32x32 PNG icons for every Kanri Desktop tray state,
// including 4 rotated animation frames for TrayStateSyncing.
type TrayIcons struct {
	SignedOut     []byte
	Synced        []byte
	Pending       []byte
	Attention     []byte
	SyncingFrames [4][]byte
}

func BuildTrayIcons() TrayIcons {
	var out TrayIcons
	out.SignedOut = renderCircleBadge(color.RGBA{R: 100, G: 116, B: 139, A: 255}, "dot", 0)
	out.Synced = renderCircleBadge(color.RGBA{R: 16, G: 185, B: 129, A: 255}, "check", 0)
	out.Pending = renderCircleBadge(color.RGBA{R: 37, G: 99, B: 235, A: 255}, "up", 0)
	out.Attention = renderCircleBadge(color.RGBA{R: 245, G: 158, B: 11, A: 255}, "bang", 0)
	for i := 0; i < 4; i++ {
		out.SyncingFrames[i] = renderCircleBadge(color.RGBA{R: 14, G: 165, B: 233, A: 255}, "spin", float64(i)*math.Pi/2)
	}
	return out
}

func (t *TrayIcons) ForState(st engine.TrayState, frame int) []byte {
	switch st {
	case engine.TrayStateSynced:
		return t.Synced
	case engine.TrayStateSyncing:
		return t.SyncingFrames[frame%len(t.SyncingFrames)]
	case engine.TrayStatePending:
		return t.Pending
	case engine.TrayStateAttention:
		return t.Attention
	default:
		return t.SignedOut
	}
}

func renderCircleBadge(bg color.RGBA, glyph string, angle float64) []byte {
	const size = 32
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	cx, cy := 15.5, 15.5
	radius := 14.0
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx := float64(x) - cx
			dy := float64(y) - cy
			dist := math.Hypot(dx, dy)
			if dist <= radius {
				alpha := bg.A
				if dist > radius-1.0 {
					alpha = uint8(float64(bg.A) * (radius - dist))
				}
				img.SetNRGBA(x, y, color.NRGBA{R: bg.R, G: bg.G, B: bg.B, A: alpha})
			}
		}
	}

	drawThickLine := func(x0, y0, x1, y1 float64) {
		steps := 32
		for i := 0; i <= steps; i++ {
			u := float64(i) / float64(steps)
			px := x0 + (x1-x0)*u
			py := y0 + (y1-y0)*u
			for oy := -1; oy <= 1; oy++ {
				for ox := -1; ox <= 1; ox++ {
					ix := int(math.Round(px)) + ox
					iy := int(math.Round(py)) + oy
					if ix >= 0 && ix < size && iy >= 0 && iy < size {
						img.SetNRGBA(ix, iy, color.NRGBA{R: white.R, G: white.G, B: white.B, A: 255})
					}
				}
			}
		}
	}

	switch glyph {
	case "check":
		drawThickLine(9, 16, 14, 21)
		drawThickLine(14, 21, 23, 11)
	case "up":
		drawThickLine(16, 23, 16, 9)
		drawThickLine(16, 9, 10, 15)
		drawThickLine(16, 9, 22, 15)
	case "bang":
		drawThickLine(16, 8, 16, 18)
		drawThickLine(16, 22, 16, 23)
	case "spin":
		// Draw a 240-degree arc rotated by angle
		for deg := 0; deg < 240; deg += 5 {
			rad := angle + float64(deg)*math.Pi/180.0
			px := cx + 8.0*math.Cos(rad)
			py := cy + 8.0*math.Sin(rad)
			for oy := -1; oy <= 1; oy++ {
				for ox := -1; ox <= 1; ox++ {
					ix := int(math.Round(px)) + ox
					iy := int(math.Round(py)) + oy
					if ix >= 0 && ix < size && iy >= 0 && iy < size {
						img.SetNRGBA(ix, iy, color.NRGBA{R: white.R, G: white.G, B: white.B, A: 255})
					}
				}
			}
		}
	default:
		drawThickLine(12, 16, 20, 16)
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
