package widget

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"

	"murmur/internal/collector"
	"murmur/internal/config"
	"murmur/internal/i18n"
	"murmur/internal/model"
	"murmur/internal/ui/theme"
)

// DiskCard renders Murmur's frameless Disk desktop widget: primary volume
// capacity percentage and progress bar, Used/Total byte ratio, and live
// physical disk Read/Write throughput rates.
type DiskCard struct {
	cardBase

	mountText     string
	percentText   string
	ratioText     string
	readText      string
	writeText     string
	lastReadRate  float64
	lastWriteRate float64
	usedFraction  float32
	usedLevel     theme.LoadLevel

	scratch theme.Scratch
}

// NewDiskCard constructs a ready-to-paint [DiskCard] with initial zero-state
// display strings.
func NewDiskCard() *DiskCard {
	c := &DiskCard{
		percentText: "0%",
		ratioText:   "0 / 0 B",
		readText:    "R 0 B/s",
		writeText:   "W 0 B/s",
		usedLevel:   theme.LoadNormal,
	}
	c.init()
	// Tint this card's default Progress fill with the active palette's Indigo
	// accent while keeping native gfx.RoleProgressBar accessibility and
	// Warning/Danger escalation intact.
	c.theme.Primary = c.pal.AccentDisk
	return c
}

// ID returns [model.WidgetDisk].
func (c *DiskCard) ID() model.WidgetID {
	return model.WidgetDisk
}

// Title returns [TitleDisk].
func (c *DiskCard) Title() string {
	return TitleDisk
}

// SetDark switches the card between dark and light palettes and preserves the
// Indigo progress-bar accent on its Viva theme without allocating. It reports
// whether the polarity changed.
func (c *DiskCard) SetDark(dark bool) bool {
	if !c.setDark(dark) {
		return false
	}
	c.theme.Primary = c.pal.AccentDisk
	return true
}

// SetCatalog updates the card's localization catalog and re-formats cached
// read/write throughput prefixes. A nil cat falls back to [i18n.EN]. It
// reports whether the active catalog changed.
func (c *DiskCard) SetCatalog(cat *i18n.Catalog) bool {
	next, changed := c.setCatalog(cat)
	if !changed {
		return false
	}
	c.formatRates(next, c.lastReadRate, c.lastWriteRate)
	return true
}

// PercentText returns the cached formatted primary volume percentage string.
func (c *DiskCard) PercentText() string {
	return c.percentText
}

// MountText returns the cached active primary volume mount path, or "" when
// unset.
func (c *DiskCard) MountText() string {
	return c.mountText
}

// RatioText returns the cached formatted Used / Total byte ratio string.
func (c *DiskCard) RatioText() string {
	return c.ratioText
}

// ReadText returns the cached formatted disk read throughput string.
func (c *DiskCard) ReadText() string {
	return c.readText
}

// WriteText returns the cached formatted disk write throughput string.
func (c *DiskCard) WriteText() string {
	return c.writeText
}

// UsedFraction returns the clamped primary volume capacity fraction in [0, 1].
func (c *DiskCard) UsedFraction() float32 {
	return c.usedFraction
}

// Apply updates cached disk capacity and I/O rate strings without heap
// allocations on steady-state ticks. It reports whether any visual state
// changed and requires a repaint.
func (c *DiskCard) Apply(snap *collector.Snapshot, _ HistoryViews) bool {
	if snap == nil {
		return false
	}

	changed := false
	disk := snap.Disk

	if c.mountText != disk.PrimaryMount {
		c.mountText = disk.PrimaryMount
		changed = true
	}

	usedPct := collector.ClampPercent(disk.UsedPercent)
	usedFraction := usedPct / 100
	usedLevel := theme.LevelForDisplayed(usedPct, 0)
	nextPercent := theme.StringIfChanged(c.percentText, c.scratch.Percent(usedPct, 0))
	if nextPercent != c.percentText {
		c.percentText = nextPercent
		changed = true
	}
	if c.usedFraction != usedFraction {
		c.usedFraction = usedFraction
		changed = true
	}
	if c.usedLevel != usedLevel {
		c.usedLevel = usedLevel
		changed = true
	}

	nextRatio := theme.StringIfChanged(c.ratioText, c.scratch.ByteRatio(disk.UsedBytes, disk.TotalBytes))
	if nextRatio != c.ratioText {
		c.ratioText = nextRatio
		changed = true
	}

	c.lastReadRate = disk.ReadBytesPerSec
	c.lastWriteRate = disk.WriteBytesPerSec
	if c.formatRates(c.catalog(), disk.ReadBytesPerSec, disk.WriteBytesPerSec) {
		changed = true
	}

	return changed
}

func (c *DiskCard) formatRates(cat *i18n.Catalog, readRate, writeRate float64) bool {
	changed := false

	readBuf := append(c.scratch[:0], cat.DiskReadPrefix...)
	readBuf = theme.AppendRate(readBuf, readRate)
	nextRead := theme.StringIfChanged(c.readText, readBuf)
	if nextRead != c.readText {
		c.readText = nextRead
		changed = true
	}

	writeBuf := append(c.scratch[:0], cat.DiskWritePrefix...)
	writeBuf = theme.AppendRate(writeBuf, writeRate)
	nextWrite := theme.StringIfChanged(c.writeText, writeBuf)
	if nextWrite != c.writeText {
		c.writeText = nextWrite
		changed = true
	}

	return changed
}

// PageConfig returns the Viva [ui.PageConfig] bound to this card's view and
// pre-built dark glass theme.
func (c *DiskCard) PageConfig() ui.PageConfig {
	return ui.PageConfig{
		View:       c.View,
		Theme:      &c.theme,
		Background: &c.pageBg,
	}
}

// WindowConfig returns the frameless translucent [app.Config] configured for
// this card at placement.
func (c *DiskCard) WindowConfig(placement config.WidgetPlacement) app.Config {
	return c.baseWindowConfig(c.Title(), placement)
}

// View declares the Disk widget card layout for the current Viva paint frame.
func (c *DiskCard) View(ctx ui.C) {
	cat := c.catalog()
	c.rootContainer(ctx).Justify(ui.Between).Children(func() {
		// Header row: sentence-case label + optional primary volume mount + crisp white hero percentage.
		ui.Row(ctx).FillWidth().Items(ui.Baseline).Justify(ui.Between).Gap(theme.ItemGap).Children(func() {
			ui.Row(ctx).Grow(1).Items(ui.Baseline).Gap(4).Clip().Children(func() {
				ui.Text(ctx, cat.MetricDisk).
					FontSize(widgetTitleSize).
					Bold().
					Color(c.pal.TextPrimary).
					Shrink(0)
				if c.mountText != "" {
					ui.Text(ctx, c.mountText).
						FontSize(theme.CaptionFontSize).
						Mono().
						Color(c.pal.TextMuted).
						Shrink(1).
						Ellipsis()
				}
			})
			ui.Text(ctx, c.percentText).
				FontSize(theme.MetricFontSize).
				Bold().
				Mono().
				Color(c.pal.HeroColorForLevel(c.usedLevel)).
				Shrink(0)
		})

		// Middle section: Used/Total ratio + Apple System Indigo capacity bar.
		ui.Column(ctx).FillWidth().Gap(theme.ItemGap).Children(func() {
			ui.Text(ctx, c.ratioText).
				FontSize(theme.BodyFontSize).
				Mono().
				Color(c.pal.TextSecondary).
				Ellipsis()

			diskCapacityBar(ctx, cat.ProgressDiskCapacity, c.usedFraction, c.usedLevel)
		})

		// Footer row: live physical read / write throughput rates.
		ui.Row(ctx).FillWidth().Items(ui.Center).Justify(ui.Between).Gap(theme.ItemGap).Children(func() {
			ui.Text(ctx, c.readText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(c.pal.TextSecondary).
				Ellipsis()
			ui.Text(ctx, c.writeText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(c.pal.TextMuted).
				Ellipsis()
		})
	})
}

func diskCapacityBar(ctx ui.C, label string, fraction float32, level theme.LoadLevel) ui.Box {
	bar := ui.Progress(ctx, fraction).
		Label(label).
		FillWidth().
		Height(theme.ProgressTrackHeight)
	switch level {
	case theme.LoadWarning:
		return bar.Status(ui.StatusWarning)
	case theme.LoadCritical:
		return bar.Status(ui.StatusDanger)
	default:
		return bar.Status(ui.StatusDefault)
	}
}
