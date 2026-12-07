package assets_test

import (
	"bytes"
	"image/png"
	"testing"

	"murmur/assets"
)

func TestIconPNGDecodesAs512Square(t *testing.T) {
	t.Parallel()

	if len(assets.IconPNG) == 0 {
		t.Fatal("assets.IconPNG is empty")
	}
	img, err := png.Decode(bytes.NewReader(assets.IconPNG))
	if err != nil {
		t.Fatalf("png.Decode(assets.IconPNG) failed: %v", err)
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w != 512 || h != 512 {
		t.Fatalf("IconPNG dimensions = %dx%d, want 512x512", w, h)
	}
}
