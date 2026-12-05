package widget

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/chart"

	"murmur/internal/collector"
	"murmur/internal/config"
	"murmur/internal/i18n"
	"murmur/internal/model"
	"murmur/internal/ui/theme"
)

// GPUCard renders Murmur's frameless GPU desktop widget: localized GPU title,
// utilization percentage, 60-second [chart.AreaChartView], and compact adapter
// name + VRAM/memory subtitle.
type GPUCard struct {
	cardBase

	available   bool
	percentText string
	nameText    string
	vramText    string
	loadLevel   theme.LoadLevel

	lastGPU collector.GPUMetrics
	hasGPU  bool

	chart      chart.AreaChartView
	series     [1]chart.Series
	zeroValues [collector.HistoryPoints]float32
	zeroSeries [1][]float32
	ringSync   chartRingSync

	scratch theme.Scratch
}

// NewGPUCard constructs a ready-to-paint [GPUCard] with pre-bound chart series
// and initial fallback display strings.
func NewGPUCard() *GPUCard {
	c := &GPUCard{
		percentText: "—",
		vramText:    "—",
		loadLevel:   theme.LoadNormal,
	}
	c.init()
	cat := c.catalog()
	c.nameText = cat.GPUUnavailable
	c.zeroSeries[0] = c.zeroValues[:]
	c.series[0] = chart.Series{
		Key:   "gpu",
		Label: cat.MetricGPU,
		Color: theme.AccentGPU,
	}
	c.chart.Chart = chart.AreaChart{
		Label:       cat.ChartGPUHistory,
		Series:      c.series[:],
		Values:      c.zeroSeries[:],
		Curve:       chart.CurveMonotone,
		Fill:        chart.FillGradient,
		StrokeWidth: chartStrokeThin,
		XAxis:       chart.Axis{Hidden: true},
		YAxis:       chart.Axis{Hidden: true, Fixed: true, Min: 0, Max: 100},
		Grid:        chart.GridNone,
		Legend:      chart.LegendNone,
		HideTooltip: true,
	}
	return c
}

// ID returns [model.WidgetGPU].
func (c *GPUCard) ID() model.WidgetID {
	return model.WidgetGPU
}

// Title returns [TitleGPU].
func (c *GPUCard) Title() string {
	return TitleGPU
}

// SetCatalog updates the card's localization catalog and refreshes chart labels
// and unavailable placeholder strings. A nil cat falls back to [i18n.EN]. It
// reports whether the active catalog changed.
func (c *GPUCard) SetCatalog(cat *i18n.Catalog) bool {
	next, changed := c.setCatalog(cat)
	if !changed {
		return false
	}
	c.series[0].Label = next.MetricGPU
	c.chart.Chart.Label = next.ChartGPUHistory
	if c.hasGPU {
		c.applyGPU(&c.lastGPU)
	} else {
		c.nameText = next.GPUUnavailable
	}
	return true
}

// PercentText returns the cached formatted GPU utilization percentage string.
func (c *GPUCard) PercentText() string {
	return c.percentText
}

// NameText returns the cached GPU adapter name (or localized unavailable text).
func (c *GPUCard) NameText() string {
	return c.nameText
}

// VRAMText returns the cached VRAM/memory subtitle string.
func (c *GPUCard) VRAMText() string {
	return c.vramText
}

// ChartVersion returns the current Viva [chart.AreaChart.Version] synchronized
// with the bound GPU [collector.RingBuffer].
func (c *GPUCard) ChartVersion() uint32 {
	return c.chart.Chart.Version
}

// Apply updates cached GPU strings, severity colors, and chart bindings from
// snap and history without heap allocations on steady-state ticks. It reports
// whether any visual state changed and requires a repaint.
func (c *GPUCard) Apply(snap *collector.Snapshot, history HistoryViews) bool {
	changed := c.syncChart(history.GPU)
	if snap == nil {
		return changed
	}
	c.lastGPU = snap.GPU
	c.hasGPU = true
	if c.applyGPU(&snap.GPU) {
		changed = true
	}
	return changed
}

func (c *GPUCard) applyGPU(gpu *collector.GPUMetrics) bool {
	changed := false
	cat := c.catalog()

	active, ok := gpu.Active()
	if !ok {
		if c.available {
			c.available = false
			changed = true
		}
		if c.percentText != "—" {
			c.percentText = "—"
			changed = true
		}
		if c.nameText != cat.GPUUnavailable {
			c.nameText = cat.GPUUnavailable
			changed = true
		}
		if c.vramText != "—" {
			c.vramText = "—"
			changed = true
		}
		if c.loadLevel != theme.LoadNormal {
			c.loadLevel = theme.LoadNormal
			c.series[0].Color = theme.AccentGPU
			changed = true
		}
		return changed
	}

	if !c.available {
		c.available = true
		changed = true
	}

	pct := collector.ClampPercent(active.UtilPercent)
	level := theme.LevelForDisplayed(pct, 0)
	nextPercent := theme.StringIfChanged(c.percentText, c.scratch.Percent(pct, 0))
	if nextPercent != c.percentText {
		c.percentText = nextPercent
		changed = true
	}
	if c.loadLevel != level {
		c.loadLevel = level
		c.series[0].Color = theme.AccentColorForPercent(pct, theme.AccentGPU)
		changed = true
	}

	nextName := active.Name
	if nextName == "" {
		nextName = active.ID
	}
	if nextName != c.nameText {
		c.nameText = nextName
		changed = true
	}

	var nextVRAM string
	switch {
	case active.VRAMTotalBytes > 0:
		nextVRAM = theme.StringIfChanged(c.vramText, c.scratch.ByteRatio(active.VRAMUsedBytes, active.VRAMTotalBytes))
	case active.VRAMUsedBytes > 0:
		nextVRAM = theme.StringIfChanged(c.vramText, c.scratch.Bytes(active.VRAMUsedBytes))
	default:
		nextVRAM = "—"
	}
	if nextVRAM != c.vramText {
		c.vramText = nextVRAM
		changed = true
	}

	return changed
}

func (c *GPUCard) syncChart(rb *collector.RingBuffer) bool {
	if rb == nil {
		c.chart.Chart.Values = c.zeroSeries[:]
	} else {
		c.chart.Chart.Values = rb.Series()
	}
	return c.ringSync.sync(rb, nil, &c.chart.Chart.Version)
}

// PageConfig returns the Viva [ui.PageConfig] bound to this card's view and
// pre-built dark glass theme.
func (c *GPUCard) PageConfig() ui.PageConfig {
	return ui.PageConfig{
		View:       c.View,
		Theme:      &c.theme,
		Background: &c.pageBg,
	}
}

// WindowConfig returns the frameless translucent [app.Config] configured for
// this card at placement.
func (c *GPUCard) WindowConfig(placement config.WidgetPlacement) app.Config {
	return c.baseWindowConfig(c.Title(), placement)
}

// View declares the GPU widget card layout for the current Viva paint frame.
func (c *GPUCard) View(ctx ui.C) {
	cat := c.catalog()
	c.rootContainer(ctx).Gap(4).Children(func() {
		// Header row: GPU label + large utilization percentage.
		ui.Row(ctx).FillWidth().Items(ui.Baseline).Justify(ui.Between).Children(func() {
			ui.Text(ctx, cat.MetricGPU).
				FontSize(widgetTitleSize).
				Bold().
				Color(theme.TextPrimary)

			valColor := theme.TextMuted
			if c.available {
				valColor = heroColorForLevel(c.loadLevel)
			}
			ui.Text(ctx, c.percentText).
				FontSize(theme.MetricFontSize).
				Bold().
				Mono().
				Color(valColor)
		})

		// Compact 60-second GPU utilization area sparkline.
		chart.View(ctx, cat.ChartGPUHistory, &c.chart).
			FillWidth().
			Height(theme.WidgetChartHeight)

		// Footer row: truncated adapter name + VRAM/memory usage.
		ui.Row(ctx).FillWidth().Items(ui.Center).Justify(ui.Between).Gap(theme.ItemGap).Children(func() {
			ui.Text(ctx, c.nameText).
				FontSize(theme.CaptionFontSize).
				Color(theme.TextSecondary).
				Grow(1).
				Shrink(1).
				Ellipsis()

			ui.Text(ctx, c.vramText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(theme.TextMuted).
				Shrink(0)
		})
	})
}
