//go:build windows

package main

import (
	"encoding/binary"
	"math"
)

// The two tray icons are drawn in code so the program ships as one .exe with
// no image files. Each is a 32x32 32-bit ICO: a coloured disc with a white
// power symbol. Green means Running, amber means Paused.
var (
	runningIcon = drawIcon([3]float64{46, 204, 113})
	pausedIcon  = drawIcon([3]float64{243, 156, 18})
)

const iconSize = 32

func drawIcon(base [3]float64) []byte {
	const (
		samples = 3
		cx, cy  = 16.0, 16.0
	)

	pixels := make([]byte, iconSize*iconSize*4)
	for y := 0; y < iconSize; y++ {
		for x := 0; x < iconSize; x++ {
			var disc, glyph float64
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					px := float64(x) + (float64(sx)+0.5)/samples
					py := float64(y) + (float64(sy)+0.5)/samples
					dx, dy := px-cx, py-cy
					if dx*dx+dy*dy <= 13.5*13.5 {
						disc++
					}
					if powerGlyph(dx, dy) {
						glyph++
					}
				}
			}
			total := float64(samples * samples)
			a := disc / total
			g := 0.0
			if disc > 0 {
				g = glyph / disc
			}
			r := base[0]*(1-g) + 255*g
			gr := base[1]*(1-g) + 255*g
			b := base[2]*(1-g) + 255*g

			// ICO XOR bitmap rows run bottom-up and store BGRA.
			row := iconSize - 1 - y
			off := (row*iconSize + x) * 4
			pixels[off+0] = byte(b + 0.5)
			pixels[off+1] = byte(gr + 0.5)
			pixels[off+2] = byte(r + 0.5)
			pixels[off+3] = byte(a*255 + 0.5)
		}
	}

	andMask := make([]byte, iconSize*4) // 32 rows, 4 bytes each, all zero (use alpha)
	xorSize := len(pixels)
	imageSize := 40 + xorSize + len(andMask)

	out := make([]byte, 0, 22+imageSize)
	// ICONDIR
	out = binary.LittleEndian.AppendUint16(out, 0)
	out = binary.LittleEndian.AppendUint16(out, 1)
	out = binary.LittleEndian.AppendUint16(out, 1)
	// ICONDIRENTRY
	out = append(out, iconSize, iconSize, 0, 0)
	out = binary.LittleEndian.AppendUint16(out, 1)
	out = binary.LittleEndian.AppendUint16(out, 32)
	out = binary.LittleEndian.AppendUint32(out, uint32(imageSize))
	out = binary.LittleEndian.AppendUint32(out, 22)
	// BITMAPINFOHEADER: height is doubled to cover XOR and AND bitmaps.
	out = binary.LittleEndian.AppendUint32(out, 40)
	out = binary.LittleEndian.AppendUint32(out, iconSize)
	out = binary.LittleEndian.AppendUint32(out, iconSize*2)
	out = binary.LittleEndian.AppendUint16(out, 1)
	out = binary.LittleEndian.AppendUint16(out, 32)
	out = binary.LittleEndian.AppendUint32(out, 0)
	out = binary.LittleEndian.AppendUint32(out, uint32(xorSize+len(andMask)))
	out = binary.LittleEndian.AppendUint32(out, 0)
	out = binary.LittleEndian.AppendUint32(out, 0)
	out = binary.LittleEndian.AppendUint32(out, 0)
	out = binary.LittleEndian.AppendUint32(out, 0)
	out = append(out, pixels...)
	out = append(out, andMask...)
	return out
}

// powerGlyph reports whether a point relative to the icon centre is part of
// the white power symbol: a top bar and an open ring.
func powerGlyph(dx, dy float64) bool {
	// Vertical bar from the top of the ring down to the centre.
	if dx >= -1.3 && dx <= 1.3 && dy >= -10.5 && dy <= -0.8 {
		return true
	}
	// Ring with a gap at the top.
	r := math.Hypot(dx, dy)
	if r < 6.6 || r > 9.2 {
		return false
	}
	angle := math.Atan2(dy, dx) * 180 / math.Pi // -90 is straight up
	return math.Abs(angle+90) > 38
}
