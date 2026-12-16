package httpapi

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
)

// generateDemoPNG synthesizes a crisp, original editorial-palette PNG image (960x640)
// in memory so the "Run a demo job" action always works reliably without external downloads.
func generateDemoPNG() ([]byte, error) {
	const w, h = 960, 640
	img := image.NewRGBA(image.Rect(0, 0, w, h))

	// Warm paper background (#F7F5EF) with organic terracotta (#EA572C) and sage (#455B42) arcs.
	bgR, bgG, bgB := 247.0, 245.0, 239.0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			fx := float64(x) / float64(w)
			fy := float64(y) / float64(h)

			// Subtle paper gradient
			r := bgR - fy*10
			g := bgG - fy*12
			b := bgB - fy*15

			// Organic terracotta disc (upper right)
			d1 := math.Hypot((fx-0.72)*1.5, fy-0.36)
			if d1 < 0.28 {
				r, g, b = 234, 87, 44
			}

			// Sage arch (lower left)
			d2 := math.Hypot((fx-0.28)*1.4, fy-0.78)
			if d2 < 0.34 {
				r, g, b = 69, 91, 66
			}

			// Ink conduit ring (center)
			d3 := math.Hypot((fx-0.5)*1.5, fy-0.5)
			if d3 > 0.17 && d3 < 0.21 {
				r, g, b = 25, 25, 21
			}

			// Subtle horizontal grid lines
			if y%80 == 0 || x%80 == 0 {
				r = r*0.95 + 25*0.05
				g = g*0.95 + 25*0.05
				b = b*0.95 + 21*0.05
			}

			img.SetRGBA(x, y, color.RGBA{
				R: uint8(clampByte(r)),
				G: uint8(clampByte(g)),
				B: uint8(clampByte(b)),
				A: 255,
			})
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func clampByte(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}
