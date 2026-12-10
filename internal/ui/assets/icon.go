// Package assets embeds static UI assets such as the official AeroSym icon.
package assets

import (
	"bytes"
	_ "embed"
	"image"
	_ "image/png"
	"sync"
)

//go:embed aerosym_64.png
var appIconPNG []byte

var (
	iconOnce sync.Once
	iconImg  image.Image
)

// AppIconImage returns the decoded 64x64 AeroSym monochrome icon.
// It decodes the embedded PNG once via sync.Once and is safe for concurrent use.
func AppIconImage() image.Image {
	iconOnce.Do(func() {
		img, _, err := image.Decode(bytes.NewReader(appIconPNG))
		if err == nil {
			iconImg = img
		}
	})
	return iconImg
}
