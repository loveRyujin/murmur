package settings

import (
	"sync"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/app/iconpng"
	"github.com/vivaui/viva/gfx"

	"murmur/assets"
	"murmur/internal/collector"
	"murmur/internal/tray"
)

const (
	settingsIconBitmapID      uint64 = 0x4D75726D75720001
	settingsTrayPreviewBaseID uint64 = 0x4D75726D75720100
)

var (
	settingsIconsOnce   sync.Once
	cachedWindowIcon    app.WindowIcon
	cachedTitlebarImage gfx.Bitmap

	trayPreviewsOnce   sync.Once
	cachedTrayPreviews [len(trayStyleChoices)]gfx.Bitmap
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

// loadTrayPreviewBitmaps renders representative 32x32 taskbar icon previews for
// each [model.TrayStyle] once into premultiplied-BGRA Viva bitmaps for the
// Preferences tray-style gallery.
func loadTrayPreviewBitmaps() [len(trayStyleChoices)]gfx.Bitmap {
	trayPreviewsOnce.Do(func() {
		previewSnap := collector.Snapshot{
			CPU:    collector.CPUMetrics{TotalPercent: 42},
			Memory: collector.MemoryMetrics{UsedPercent: 58},
			Network: collector.NetworkMetrics{
				DownloadBytesPerSec: 12.4 * 1024 * 1024,
				UploadBytesPerSec:   1.5 * 1024 * 1024,
			},
		}
		painter := tray.NewPainter()
		const expectedBytes = tray.IconSize * tray.IconSize * 4
		for i, style := range trayStyleChoices {
			rgba, _, err := painter.RenderStraightRGBA(style, previewSnap)
			if err != nil || len(rgba) < expectedBytes {
				continue
			}
			bgra := rgbaToPremultipliedBGRA(rgba[:expectedBytes])
			cachedTrayPreviews[i] = gfx.Bitmap{
				Pix:     bgra,
				Width:   tray.IconSize,
				Height:  tray.IconSize,
				Stride:  tray.IconSize * 4,
				ID:      settingsTrayPreviewBaseID + uint64(i),
				Version: 1,
			}
		}
	})
	return cachedTrayPreviews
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
