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

// MemoryCard renders Murmur's frameless Memory desktop widget: RAM utilization
// percentage, Used/Total byte ratio, compact load-colored usage bar, and Swap
// utilization percentage.
type MemoryCard struct {
	cardBase

	percentText  string
	ratioText    string
	swapText     string
	usedFraction float32
	usedLevel    theme.LoadLevel
	swapLevel    theme.LoadLevel

	scratch theme.Scratch
}

// NewMemoryCard constructs a ready-to-paint [MemoryCard] with initial zero-state
// display strings.
func NewMemoryCard() *MemoryCard {
	c := &MemoryCard{
		percentText: "0%",
		ratioText:   "0 / 0 B",
		swapText:    "0%",
		usedLevel:   theme.LoadNormal,
		swapLevel:   theme.LoadNormal,
	}
	c.init()
	return c
}

// ID returns [model.WidgetMemory].
func (c *MemoryCard) ID() model.WidgetID {
	return model.WidgetMemory
}

// Title returns [TitleMemory].
func (c *MemoryCard) Title() string {
	return TitleMemory
}

// SetCatalog updates the card's localization catalog. A nil cat falls back to
// [i18n.EN]. It reports whether the active catalog changed.
func (c *MemoryCard) SetCatalog(cat *i18n.Catalog) bool {
	_, changed := c.setCatalog(cat)
	return changed
}

// PercentText returns the cached formatted physical memory percentage string.
func (c *MemoryCard) PercentText() string {
	return c.percentText
}

// RatioText returns the cached formatted Used / Total byte ratio string.
func (c *MemoryCard) RatioText() string {
	return c.ratioText
}

// SwapText returns the cached formatted Swap utilization percentage string.
func (c *MemoryCard) SwapText() string {
	return c.swapText
}

// UsedFraction returns the clamped physical memory fraction in [0, 1].
func (c *MemoryCard) UsedFraction() float32 {
	return c.usedFraction
}

// Apply updates cached memory strings, progress fraction, and load tiers from
// snap without heap allocations on steady-state ticks. It reports whether any
// visual state changed and requires a repaint.
func (c *MemoryCard) Apply(snap *collector.Snapshot, _ HistoryViews) bool {
	if snap == nil {
		return false
	}

	changed := false
	mem := snap.Memory

	usedPct := collector.ClampPercent(mem.UsedPercent)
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

	nextRatio := theme.StringIfChanged(c.ratioText, c.scratch.ByteRatio(mem.UsedBytes, mem.TotalBytes))
	if nextRatio != c.ratioText {
		c.ratioText = nextRatio
		changed = true
	}

	swapPct := collector.ClampPercent(mem.SwapPercent)
	swapLevel := theme.LevelForDisplayed(swapPct, 0)
	nextSwap := theme.StringIfChanged(c.swapText, c.scratch.Percent(swapPct, 0))
	if nextSwap != c.swapText {
		c.swapText = nextSwap
		changed = true
	}
	if c.swapLevel != swapLevel {
		c.swapLevel = swapLevel
		changed = true
	}

	return changed
}

// PageConfig returns the Viva [ui.PageConfig] bound to this card's view and
// pre-built dark glass theme.
func (c *MemoryCard) PageConfig() ui.PageConfig {
	return ui.PageConfig{
		View:       c.View,
		Theme:      &c.theme,
		Background: &c.pageBg,
	}
}

// WindowConfig returns the frameless translucent [app.Config] configured for
// this card at placement.
func (c *MemoryCard) WindowConfig(placement config.WidgetPlacement) app.Config {
	return c.baseWindowConfig(c.Title(), placement)
}

// View declares the Memory widget card layout for the current Viva paint frame.
func (c *MemoryCard) View(ctx ui.C) {
	cat := c.catalog()
	c.rootContainer(ctx).Justify(ui.Between).Children(func() {
		// Header row: sentence-case label + crisp white hero percentage.
		ui.Row(ctx).FillWidth().Items(ui.Baseline).Justify(ui.Between).Children(func() {
			ui.Text(ctx, cat.MetricMemory).
				FontSize(widgetTitleSize).
				Bold().
				Color(theme.TextPrimary)
			ui.Text(ctx, c.percentText).
				FontSize(theme.MetricFontSize).
				Bold().
				Mono().
				Color(heroColorForLevel(c.usedLevel))
		})

		// Middle section: Used/Total byte ratio + Apple System Green usage bar.
		ui.Column(ctx).FillWidth().Gap(theme.ItemGap).Children(func() {
			ui.Text(ctx, c.ratioText).
				FontSize(theme.BodyFontSize).
				Mono().
				Color(theme.TextSecondary).
				Ellipsis()

			memoryProgressBar(ctx, cat.ProgressMemoryUsage, c.usedFraction, c.usedLevel)
		})

		// Footer row: Swap utilization percentage.
		ui.Row(ctx).FillWidth().Items(ui.Center).Justify(ui.Between).Children(func() {
			ui.Text(ctx, cat.MetricSwap).
				FontSize(theme.CaptionFontSize).
				Color(theme.TextMuted)
			swapColor := theme.TextSecondary
			if c.swapLevel != theme.LoadNormal {
				swapColor = c.swapLevel.Color()
			}
			ui.Text(ctx, c.swapText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(swapColor)
		})
	})
}

func heroColorForLevel(level theme.LoadLevel) ui.Color {
	switch level {
	case theme.LoadWarning:
		return theme.LoadWarningColor
	case theme.LoadCritical:
		return theme.LoadCriticalColor
	default:
		return theme.TextPrimary
	}
}

func memoryProgressBar(ctx ui.C, label string, fraction float32, level theme.LoadLevel) ui.Box {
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
		return bar.Status(ui.StatusSuccess)
	}
}
