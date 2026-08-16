package brand

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"testing"
)

// TestWritePreview renders the mark at several sizes onto a dark strip so the
// result can actually be looked at. A shape that reads well at 128 px can be an
// unrecognisable smudge at 16, and only the image shows which.
//
// Run with: go test ./internal/brand -run WritePreview -preview <path>
var previewPath = os.Getenv("VELA_ICON_PREVIEW")

func TestWritePreview(t *testing.T) {
	if previewPath == "" {
		t.Skip("set VELA_ICON_PREVIEW to write the strip")
	}
	sizes := []int{16, 24, 32, 48, 128}
	pad, w := 24, 0
	for _, s := range sizes {
		w += s + pad
	}
	h := 128 + pad*2

	canvas := image.NewNRGBA(image.Rect(0, 0, w+pad, h))
	draw.Draw(canvas, canvas.Bounds(),
		&image.Uniform{color.NRGBA{0x1a, 0x1a, 0x1f, 0xff}}, image.Point{}, draw.Src)

	x := pad
	for _, s := range sizes {
		at := image.Rect(x, (h-s)/2, x+s, (h-s)/2+s)
		draw.Draw(canvas, at, Mark(s), image.Point{}, draw.Over)
		x += s + pad
	}

	f, err := os.Create(previewPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, canvas); err != nil {
		t.Fatal(err)
	}
}
