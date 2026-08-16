package brand

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"testing"
)

func TestMarkIsDrawnWithTransparentCorners(t *testing.T) {
	img := Mark(64)
	if img.Bounds().Dx() != 64 || img.Bounds().Dy() != 64 {
		t.Fatalf("Mark(64) produced %v", img.Bounds())
	}
	// A four-point star must leave its corners empty; a filled corner means the
	// shape collapsed into a square.
	if a := img.NRGBAAt(1, 1).A; a != 0 {
		t.Errorf("corner pixel has alpha %d, want 0", a)
	}
	if a := img.NRGBAAt(32, 32).A; a != 255 {
		t.Errorf("centre pixel has alpha %d, want opaque", a)
	}
}

func TestMarkAntialiasesItsEdges(t *testing.T) {
	img := Mark(64)
	partial := 0
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			if a := img.NRGBAAt(x, y).A; a > 0 && a < 255 {
				partial++
			}
		}
	}
	if partial < 20 {
		t.Errorf("only %d partially covered pixels; the edges are not antialiased", partial)
	}
}

func TestICOHeaderDescribesEverySize(t *testing.T) {
	data, err := ICO()
	if err != nil {
		t.Fatalf("ICO: %v", err)
	}
	if len(data) < 6+16*len(IconSizes) {
		t.Fatal("the icon is shorter than its own directory")
	}
	if binary.LittleEndian.Uint16(data[0:2]) != 0 {
		t.Error("reserved field is not zero")
	}
	if binary.LittleEndian.Uint16(data[2:4]) != 1 {
		t.Error("type field should be 1 (icon)")
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if count != len(IconSizes) {
		t.Fatalf("directory lists %d images, want %d", count, len(IconSizes))
	}

	for i := 0; i < count; i++ {
		entry := data[6+16*i : 6+16*(i+1)]
		size := int(entry[0])
		if size == 0 {
			size = 256
		}
		if size != IconSizes[i] {
			t.Errorf("entry %d declares size %d, want %d", i, size, IconSizes[i])
		}
		length := binary.LittleEndian.Uint32(entry[8:12])
		offset := binary.LittleEndian.Uint32(entry[12:16])
		if int(offset)+int(length) > len(data) {
			t.Fatalf("entry %d points past the end of the file", i)
		}
		payload := data[offset : uint32(offset)+length]
		img, err := png.Decode(bytes.NewReader(payload))
		if err != nil {
			t.Fatalf("entry %d is not a decodable PNG: %v", i, err)
		}
		if img.Bounds().Dx() != IconSizes[i] {
			t.Errorf("entry %d image is %d px, directory says %d", i, img.Bounds().Dx(), IconSizes[i])
		}
	}
}
