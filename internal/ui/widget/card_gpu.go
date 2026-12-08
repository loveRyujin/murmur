package widget

import (
	"strconv"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/chart"

	"murmur/internal/collector"
	"murmur/internal/config"
	"murmur/internal/i18n"
	"murmur/internal/model"
	"murmur/internal/ui/theme"
)

const gpuWidgetCompactChartH float32 = 34

// GPUCard renders Murmur's frameless GPU desktop widget: localized GPU title,
// optional core count badge, utilization percentage, 60-second
// [chart.AreaChartView], and compact adapter name + VRAM/unified memory footer.
type GPUCard struct {
	cardBase

	available      bool
	percentText    string
	coresText      string
	nameText       string
	vramBadgeText  string
	vramLevel      theme.LoadLevel
	vramBadgeColor gfx.Color
	vramText       string
	loadLevel      theme.LoadLevel

	lastGPU collector.GPUMetrics
	hasGPU  bool

	chart      chart.AreaChartView
	series     [1]chart.Series
	zeroValues [collector.HistoryPoints]float32
	zeroSeries [1][]float32
	ringSync   chartRingSync

	scratch   theme.Scratch
	detailBuf [48]byte
}

// NewGPUCard constructs a ready-to-paint [GPUCard] with pre-bound chart series
// and initial fallback display strings.
func NewGPUCard() *GPUCard {
	c := &GPUCard{
		percentText: "—",
		vramText:    "—",
		vramLevel:   theme.LoadNormal,
		loadLevel:   theme.LoadNormal,
	}
	c.init()
	c.vramBadgeColor = c.pal.AccentVRAM
	cat := c.catalog()
	c.nameText = cat.GPUUnavailable
	c.zeroSeries[0] = c.zeroValues[:]
	c.series[0] = chart.Series{
		Key:   "gpu",
		Label: cat.MetricGPU,
		Color: c.pal.AccentGPU,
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

// SetDark switches the card between dark and light palettes and refreshes its
// cached chart series and VRAM badge colors without allocating. It reports
// whether the polarity changed.
func (c *GPUCard) SetDark(dark bool) bool {
	if !c.setDark(dark) {
		return false
	}
	c.series[0].Color = c.gpuSeriesColor(c.loadLevel)
	c.vramBadgeColor = c.pal.VRAMBarColor(c.vramLevel)
	return true
}

func (c *GPUCard) gpuSeriesColor(level theme.LoadLevel) gfx.Color {
	switch level {
	case theme.LoadWarning:
		return c.pal.LoadWarning
	case theme.LoadCritical:
		return c.pal.LoadCritical
	default:
		return c.pal.AccentGPU
	}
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

// CoresText returns the cached compact GPU core count label (e.g. "9728C",
// "20核"), or "" when core count is unavailable.
func (c *GPUCard) CoresText() string {
	return c.coresText
}

// NameText returns the cached GPU adapter name (or localized unavailable text).
func (c *GPUCard) NameText() string {
	return c.nameText
}

// VRAMBadgeText returns the cached dedicated VRAM percentage badge (e.g.
// "VRAM 31%" or "显存 31%"), or "" on unified-memory or unavailable GPUs.
func (c *GPUCard) VRAMBadgeText() string {
	return c.vramBadgeText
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
		if c.coresText != "" {
			c.coresText = ""
			changed = true
		}
		if c.nameText != cat.GPUUnavailable {
			c.nameText = cat.GPUUnavailable
			changed = true
		}
		if c.vramBadgeText != "" {
			c.vramBadgeText = ""
			changed = true
		}
		c.vramLevel = theme.LoadNormal
		if c.vramBadgeColor != c.pal.AccentVRAM {
			c.vramBadgeColor = c.pal.AccentVRAM
			changed = true
		}
		if c.vramText != "—" {
			c.vramText = "—"
			changed = true
		}
		if c.loadLevel != theme.LoadNormal {
			c.loadLevel = theme.LoadNormal
			c.series[0].Color = c.pal.AccentGPU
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
		c.series[0].Color = c.gpuSeriesColor(level)
		changed = true
	}

	var nextCores string
	if active.CoreCount > 0 {
		buf := strconv.AppendUint(c.detailBuf[:0], uint64(active.CoreCount), 10)
		buf = append(buf, cat.WidgetCoreUnit...)
		nextCores = theme.StringIfChanged(c.coresText, buf)
	}
	if nextCores != c.coresText {
		c.coresText = nextCores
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

	var (
		nextVRAM       string
		nextBadge      string
		nextVRAMLevel  = theme.LoadNormal
		nextBadgeColor = c.pal.AccentVRAM
	)
	switch {
	case active.VRAMTotalBytes > 0:
		vramPct := collector.ClampPercent(float32((float64(active.VRAMUsedBytes) * 100.0) / float64(active.VRAMTotalBytes)))
		nextVRAMLevel = theme.LevelForDisplayed(vramPct, 0)
		nextBadgeColor = c.pal.VRAMBarColor(nextVRAMLevel)
		buf := append(c.detailBuf[:0], cat.VRAMShortLabel...)
		buf = append(buf, ' ')
		buf = theme.AppendPercent(buf, vramPct, 0)
		nextBadge = theme.StringIfChanged(c.vramBadgeText, buf)
		nextVRAM = theme.StringIfChanged(c.vramText, c.scratch.ByteRatio(active.VRAMUsedBytes, active.VRAMTotalBytes))
	case active.VRAMUsedBytes > 0:
		buf := theme.AppendBytes(c.detailBuf[:0], active.VRAMUsedBytes)
		buf = append(buf, ' ')
		buf = append(buf, cat.GPUUnifiedShort...)
		nextVRAM = theme.StringIfChanged(c.vramText, buf)
	default:
		nextVRAM = "—"
	}
	c.vramLevel = nextVRAMLevel
	if nextBadge != c.vramBadgeText {
		c.vramBadgeText = nextBadge
		changed = true
	}
	if nextBadgeColor != c.vramBadgeColor {
		c.vramBadgeColor = nextBadgeColor
		changed = true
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
	hasBadge := c.vramBadgeText != ""
	gap := float32(4)
	chartH := theme.WidgetChartHeight
	if hasBadge {
		gap = 2
		chartH = gpuWidgetCompactChartH
	}

	c.rootContainer(ctx).Gap(gap).Children(func() {
		// Header row: GPU label + optional core count + large utilization percentage.
		ui.Row(ctx).FillWidth().Items(ui.Baseline).Gap(4).Children(func() {
			ui.Text(ctx, cat.MetricGPU).
				FontSize(widgetTitleSize).
				Bold().
				Color(c.pal.TextPrimary).
				Shrink(0)

			if c.coresText != "" {
				ui.Text(ctx, c.coresText).
					FontSize(theme.CaptionFontSize).
					Mono().
					Color(c.pal.TextMuted).
					Shrink(0)
			}

			ui.Spacer(ctx)

			valColor := c.pal.TextMuted
			if c.available {
				valColor = c.pal.HeroColorForLevel(c.loadLevel)
			}
			ui.Text(ctx, c.percentText).
				FontSize(theme.MetricFontSize).
				Bold().
				Mono().
				Color(valColor).
				Shrink(0)
		})

		// Compact 60-second GPU utilization area sparkline.
		chart.View(ctx, cat.ChartGPUHistory, &c.chart).
			FillWidth().
			Height(chartH)

		if hasBadge {
			// Two-line footer for dedicated VRAM GPUs: full adapter name + cyan VRAM badge & capacity.
			ui.Column(ctx).FillWidth().Gap(2).Children(func() {
				ui.Text(ctx, c.nameText).
					FontSize(theme.CaptionFontSize).
					Color(c.pal.TextSecondary).
					Ellipsis()

				ui.Row(ctx).FillWidth().Items(ui.Center).Gap(4).Children(func() {
					ui.Text(ctx, c.vramBadgeText).
						FontSize(theme.CaptionFontSize).
						Bold().
						Mono().
						Color(c.vramBadgeColor).
						Shrink(0)

					ui.Spacer(ctx)

					ui.Text(ctx, c.vramText).
						FontSize(theme.CaptionFontSize).
						Mono().
						Color(c.pal.TextMuted).
						Shrink(1).
						Ellipsis()
				})
			})
		} else {
			// Single-line footer for unified memory or unavailable GPU.
			ui.Row(ctx).FillWidth().Items(ui.Center).Justify(ui.Between).Gap(theme.ItemGap).Children(func() {
				ui.Text(ctx, c.nameText).
					FontSize(theme.CaptionFontSize).
					Color(c.pal.TextSecondary).
					Grow(1).
					Shrink(1).
					Ellipsis()

				ui.Text(ctx, c.vramText).
					FontSize(theme.CaptionFontSize).
					Mono().
					Color(c.pal.TextMuted).
					Shrink(0)
			})
		}
	})
}
