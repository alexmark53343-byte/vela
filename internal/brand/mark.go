// Package brand draws Vela's identity mark.
//
// The mark is a sail, which is what the name means. It is generated rather than
// shipped as a binary asset so every size the shell asks for is rasterised
// natively crisp, and the single-file build keeps no external art dependencies.
package brand

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
)

// IconSizes are the pixel sizes packed into the .ico, covering every DPI the
// shell asks for.
var IconSizes = []int{16, 20, 24, 32, 40, 48, 64, 128, 256}

// Geometry of the sail, in normalised [-1,1] space.
//
// The name means "sail", so the mark is one: a mast, and a single sail whose
// leech curves away from it. Everything is expressed as an inside/outside test
// rather than a path, because the icon is rasterised directly at every size the
// shell asks for.
const (
	mastX      = -0.54 // the luff, where the sail meets the mast
	mastLeft   = -0.72
	mastTop    = -0.94
	mastBottom = 0.80

	sailTop    = -0.82 // the head
	sailBottom = 0.62  // the foot
	clewX      = 0.80  // how far the sail reaches at its widest
)

// leechAt returns the sail's right edge at a given height.
//
// The exponent below one is what gives a sail its belly. Close to one it reads
// as a flat triangle; too far below and the shape collapses into a quarter
// circle with all its weight in one corner.
func leechAt(y float64) float64 {
	t := (y - sailTop) / (sailBottom - sailTop)
	if t < 0 || t > 1 {
		return mastX
	}
	return mastX + (clewX-mastX)*math.Pow(t, 0.78)
}

// sailAlpha returns coverage in [0,1] for a point.
func sailAlpha(x, y float64) float64 {
	// The mast: a thin spar running the full height.
	if x >= mastLeft && x <= mastX && y >= mastTop && y <= mastBottom {
		return 1
	}
	// The sail itself.
	if y >= sailTop && y <= sailBottom && x >= mastX && x <= leechAt(y) {
		return 1
	}
	return 0
}

// Mark renders the sail at the given pixel size on a transparent background.
func Mark(size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const ss = 4 // supersampling factor per axis
	// The mark spans most of the box. At 16 pixels there is no room for polite
	// margins: what is left after the padding is the whole icon.
	scale := 1.0 / 0.96

	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var cov float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					fx := (float64(px) + (float64(sx)+0.5)/ss) / float64(size)
					fy := (float64(py) + (float64(sy)+0.5)/ss) / float64(size)
					nx := (fx*2 - 1) * scale
					ny := (fy*2 - 1) * scale
					cov += sailAlpha(nx, ny)
				}
			}
			cov /= ss * ss
			if cov <= 0 {
				continue
			}
			// A sail catches the light at its head and falls into shadow at the
			// foot, so the gradient runs with the shape rather than across it.
			t := float64(py) / float64(size-1)
			c := color.NRGBA{
				R: lerp(0xF4, 0xBF, t),
				G: lerp(0xF7, 0xCC, t),
				B: lerp(0xFF, 0xFF, t),
				A: uint8(math.Round(cov * 255)),
			}
			img.SetNRGBA(px, py, c)
		}
	}
	return img
}

func lerp(a, b uint8, t float64) uint8 {
	return uint8(math.Round(float64(a) + (float64(b)-float64(a))*t))
}

// PNG encodes the mark at one size.
func PNG(size int) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, Mark(size)); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ICO packs every size in IconSizes into a single Windows icon file. Entries
// carry PNG payloads, which Windows has accepted since Vista.
func ICO() ([]byte, error) {
	type entry struct {
		size int
		data []byte
	}
	entries := make([]entry, 0, len(IconSizes))
	for _, s := range IconSizes {
		data, err := PNG(s)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry{size: s, data: data})
	}

	var buf bytes.Buffer
	// ICONDIR: reserved, type=1 (icon), image count.
	binary.Write(&buf, binary.LittleEndian, uint16(0))
	binary.Write(&buf, binary.LittleEndian, uint16(1))
	binary.Write(&buf, binary.LittleEndian, uint16(len(entries)))

	offset := 6 + 16*len(entries)
	for _, e := range entries {
		dim := byte(e.size)
		if e.size >= 256 {
			dim = 0 // 0 means 256 in the ICO directory
		}
		buf.WriteByte(dim)                                           // width
		buf.WriteByte(dim)                                           // height
		buf.WriteByte(0)                                             // palette size
		buf.WriteByte(0)                                             // reserved
		binary.Write(&buf, binary.LittleEndian, uint16(1))           // colour planes
		binary.Write(&buf, binary.LittleEndian, uint16(32))          // bits per pixel
		binary.Write(&buf, binary.LittleEndian, uint32(len(e.data))) // bytes in resource
		binary.Write(&buf, binary.LittleEndian, uint32(offset))      // offset
		offset += len(e.data)
	}
	for _, e := range entries {
		buf.Write(e.data)
	}
	return buf.Bytes(), nil
}
