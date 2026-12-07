package settings

import (
	"sync"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/app/iconpng"
	"github.com/vivaui/viva/gfx"

	"murmur/assets"
)

const settingsIconBitmapID uint64 = 0x4D75726D75720001

var (
	settingsIconsOnce   sync.Once
	cachedWindowIcon    app.WindowIcon
	cachedTitlebarImage gfx.Bitmap
)

// loadSettingsIcons decodes the embedded Murmur PNG icon once into a 256px
// native window icon and a 64px premultiplied-BGRA bitmap for the custom
// titlebar badge.
func loadSettingsIcons() (app.WindowIcon, gfx.Bitmap) {
	settingsIconsOnce.Do(func() {
		if winIcon, err := iconpng.DecodeFit(assets.IconPNG, 256); err == nil {
			cachedWindowIcon = winIcon
		}
		if small, err := iconpng.DecodeFit(assets.IconPNG, 64); err == nil && small.Size > 0 {
			expectedBytes := small.Size * small.Size * 4
			if len(small.RGBA) >= expectedBytes {
				bgra := rgbaToPremultipliedBGRA(small.RGBA[:expectedBytes])
				cachedTitlebarImage = gfx.Bitmap{
					Pix:     bgra,
					Width:   small.Size,
					Height:  small.Size,
					Stride:  small.Size * 4,
					ID:      settingsIconBitmapID,
					Version: 1,
				}
			}
		}
	})
	return cachedWindowIcon, cachedTitlebarImage
}

// rgbaToPremultipliedBGRA converts straight 8-bit RGBA pixels into Viva's
// premultiplied 8-bit BGRA pixel format.
func rgbaToPremultipliedBGRA(rgba []byte) []byte {
	n := len(rgba) &^ 3
	if n == 0 {
		return nil
	}
	out := make([]byte, n)
	for i := 0; i < n; i += 4 {
		r := uint32(rgba[i])
		g := uint32(rgba[i+1])
		b := uint32(rgba[i+2])
		a := uint32(rgba[i+3])
		out[i] = byte((b*a + 127) / 255)
		out[i+1] = byte((g*a + 127) / 255)
		out[i+2] = byte((r*a + 127) / 255)
		out[i+3] = byte(a)
	}
	return out
}
