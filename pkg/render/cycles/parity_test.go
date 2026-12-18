package cycles

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFramePNGBitIdenticalPixels(t *testing.T) {
	t.Parallel()

	const w, h = 64, 48
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x*7 + y*3) & 0xff),
				G: uint8((x*11 + y*5) & 0xff),
				B: uint8((x*13 + y*17) & 0xff),
				A: 255,
			})
		}
	}

	outPath := filepath.Join(t.TempDir(), "frame_0001.png")
	if err := writeFramePNG(outPath, img); err != nil {
		t.Fatalf("writeFramePNG: %v", err)
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read written png: %v", err)
	}
	decoded, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	if decoded.Bounds() != img.Bounds() {
		t.Fatalf("bounds mismatch: got %v want %v", decoded.Bounds(), img.Bounds())
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r1, g1, b1, a1 := decoded.At(x, y).RGBA()
			r2, g2, b2, a2 := img.At(x, y).RGBA()
			if r1 != r2 || g1 != g2 || b1 != b2 || a1 != a2 {
				t.Fatalf("pixel (%d,%d) mismatch: got (%d,%d,%d,%d) want (%d,%d,%d,%d)",
					x, y, r1, g1, b1, a1, r2, g2, b2, a2)
			}
		}
	}
}
