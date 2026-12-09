package settings

import (
	"sync"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/app/iconpng"
	"github.com/vivaui/viva/gfx"

	"murmur/assets"
	"murmur/internal/collector"
	"murmur/internal/model"
	"murmur/internal/tray"
	"murmur/internal/ui/theme"
)

const (
	settingsIconBitmapID      uint64 = 0x4D75726D75720001
	settingsTrayPreviewBaseID uint64 = 0x4D75726D75720100
)

var (
	settingsIconsOnce   sync.Once
	cachedWindowIcon    app.WindowIcon
	cachedTitlebarImage gfx.Bitmap

	trayPreviewsOnce         sync.Once
	cachedTrayPreviews       [len(trayStyleChoices)]gfx.Bitmap
	cachedTrayNetBitsPreview gfx.Bitmap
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
				bgra := theme.RGBAToPremultipliedBGRA(small.RGBA[:expectedBytes])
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
// each [model.TrayStyle] (plus the bit-rate variant of [model.StyleTextNet])
// once into premultiplied-BGRA Viva bitmaps for the Preferences tray-style
// gallery.
func loadTrayPreviewBitmaps() ([len(trayStyleChoices)]gfx.Bitmap, gfx.Bitmap) {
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
			bgra := theme.RGBAToPremultipliedBGRA(rgba[:expectedBytes])
			cachedTrayPreviews[i] = gfx.Bitmap{
				Pix:     bgra,
				Width:   tray.IconSize,
				Height:  tray.IconSize,
				Stride:  tray.IconSize * 4,
				ID:      settingsTrayPreviewBaseID + uint64(i),
				Version: 1,
			}
		}
		painter.SetNetUnit(model.NetUnitBits)
		if rgba, _, err := painter.RenderStraightRGBA(model.StyleTextNet, previewSnap); err == nil && len(rgba) >= expectedBytes {
			bgra := theme.RGBAToPremultipliedBGRA(rgba[:expectedBytes])
			cachedTrayNetBitsPreview = gfx.Bitmap{
				Pix:     bgra,
				Width:   tray.IconSize,
				Height:  tray.IconSize,
				Stride:  tray.IconSize * 4,
				ID:      settingsTrayPreviewBaseID + uint64(len(trayStyleChoices)),
				Version: 1,
			}
		}
	})
	return cachedTrayPreviews, cachedTrayNetBitsPreview
}
