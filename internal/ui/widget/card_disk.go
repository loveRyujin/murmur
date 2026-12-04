package widget

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"

	"murmur/internal/collector"
	"murmur/internal/config"
	"murmur/internal/model"
	"murmur/internal/ui/theme"
)

// DiskCard renders Murmur's frameless Disk desktop widget: primary volume
// capacity percentage and progress bar, Used/Total byte ratio, and live
// physical disk Read/Write throughput rates.
type DiskCard struct {
	cardBase

	percentText  string
	ratioText    string
	readText     string
	writeText    string
	usedFraction float32
	usedLevel    theme.LoadLevel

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
	// Tint this card's default Progress fill with Apple System Indigo (#5E5CE6)
	// while keeping native gfx.RoleProgressBar accessibility and Warning/Danger
	// escalation intact.
	c.theme.Primary = theme.AccentDisk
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

// PercentText returns the cached formatted primary volume percentage string.
func (c *DiskCard) PercentText() string {
	return c.percentText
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

	readBuf := append(c.scratch[:0], "R "...)
	readBuf = theme.AppendRate(readBuf, disk.ReadBytesPerSec)
	nextRead := theme.StringIfChanged(c.readText, readBuf)
	if nextRead != c.readText {
		c.readText = nextRead
		changed = true
	}

	writeBuf := append(c.scratch[:0], "W "...)
	writeBuf = theme.AppendRate(writeBuf, disk.WriteBytesPerSec)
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
	c.rootContainer(ctx).Justify(ui.Between).Children(func() {
		// Header row: sentence-case label + crisp white hero percentage.
		ui.Row(ctx).FillWidth().Items(ui.Baseline).Justify(ui.Between).Children(func() {
			ui.Text(ctx, "Disk").
				FontSize(widgetTitleSize).
				Bold().
				Color(theme.TextPrimary)
			ui.Text(ctx, c.percentText).
				FontSize(theme.MetricFontSize).
				Bold().
				Mono().
				Color(heroColorForLevel(c.usedLevel))
		})

		// Middle section: Used/Total ratio + Apple System Indigo capacity bar.
		ui.Column(ctx).FillWidth().Gap(theme.ItemGap).Children(func() {
			ui.Text(ctx, c.ratioText).
				FontSize(theme.BodyFontSize).
				Mono().
				Color(theme.TextSecondary).
				Ellipsis()

			diskCapacityBar(ctx, c.usedFraction, c.usedLevel)
		})

		// Footer row: live physical read / write throughput rates.
		ui.Row(ctx).FillWidth().Items(ui.Center).Justify(ui.Between).Gap(theme.ItemGap).Children(func() {
			ui.Text(ctx, c.readText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(theme.TextSecondary).
				Ellipsis()
			ui.Text(ctx, c.writeText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(theme.TextMuted).
				Ellipsis()
		})
	})
}

func diskCapacityBar(ctx ui.C, fraction float32, level theme.LoadLevel) ui.Box {
	bar := ui.Progress(ctx, fraction).
		Label("Disk capacity").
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
