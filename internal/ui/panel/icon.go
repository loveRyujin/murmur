package panel

import (
	"sync"

	"github.com/vivaui/viva/app/iconpng"
	"github.com/vivaui/viva/gfx"

	"murmur/assets"
	"murmur/internal/ui/theme"
)

const panelIconBitmapID uint64 = 0x4D75726D75720010

var (
	panelIconOnce   sync.Once
	cachedPanelIcon gfx.Bitmap
)

// loadPanelIcon decodes the embedded Murmur PNG icon once into a 64px
// premultiplied-BGRA bitmap for the Control Center panel header.
func loadPanelIcon() gfx.Bitmap {
	panelIconOnce.Do(func() {
		small, err := iconpng.DecodeFit(assets.IconPNG, 64)
		if err != nil || small.Size <= 0 {
			return
		}
		expectedBytes := small.Size * small.Size * 4
		if len(small.RGBA) < expectedBytes {
			return
		}
		bgra := theme.RGBAToPremultipliedBGRA(small.RGBA[:expectedBytes])
		cachedPanelIcon = gfx.Bitmap{
			Pix:     bgra,
			Width:   small.Size,
			Height:  small.Size,
			Stride:  small.Size * 4,
			ID:      panelIconBitmapID,
			Version: 1,
		}
	})
	return cachedPanelIcon
}
