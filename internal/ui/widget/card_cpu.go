// Package widget implements Murmur's frameless translucent desktop floating
// widgets (CPU, Memory, Network, Disk) and their UI-thread lifecycle manager.
//
// All card state, Viva pages, and [Manager] methods belong strictly to the Viva
// UI main thread. Steady-state 1 Hz metric updates avoid heap allocations by
// caching formatted strings via [theme.Scratch] + [theme.StringIfChanged] and
// binding pre-allocated [collector.RingBuffer] slices directly into Viva's
// [chart.AreaChartView].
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

// Unique top-level Viva/Win32 window titles for each desktop widget.
//
// Viva v0.6.10 registers a single shared Win32 class ("VivaNativeWindow") for
// all windows in the process, so [platform.WidgetWindowManager.FindWidgetWindow]
// matches each widget window by its exact unique title and process ID.
const (
	TitleCPU     = "MurmurWidget_CPU"
	TitleMemory  = "MurmurWidget_Memory"
	TitleNetwork = "MurmurWidget_Network"
	TitleDisk    = "MurmurWidget_Disk"
	TitleGPU     = "MurmurWidget_GPU"
)

const (
	widgetPadX      float32 = 14
	widgetPadY      float32 = 12
	widgetTitleSize float32 = 13
	maxCoreBars             = 8
	coreBarHeight   float32 = 11
	coreBarGap      float32 = 3
	coreBarRadius   float32 = 3
	chartStrokeThin float32 = 1.6
)

// WindowTitle returns the canonical Viva/Win32 window title for id, or ("", false)
// if id is not a supported desktop widget identifier.
func WindowTitle(id model.WidgetID) (string, bool) {
	switch id {
	case model.WidgetCPU:
		return TitleCPU, true
	case model.WidgetMemory:
		return TitleMemory, true
	case model.WidgetNetwork:
		return TitleNetwork, true
	case model.WidgetDisk:
		return TitleDisk, true
	case model.WidgetGPU:
		return TitleGPU, true
	default:
		return "", false
	}
}

// HistoryViews bundles the UI-thread-owned rolling metric ring buffers consumed
// by desktop widget sparklines. Nil fields are tolerated cleanly and render a
// flat zero series until a buffer is attached.
type HistoryViews struct {
	CPU      *collector.RingBuffer
	GPU      *collector.RingBuffer
	Download *collector.RingBuffer
	Upload   *collector.RingBuffer
}

// cardBase owns the shared Viva theme, window transparency / solid-fill
// accessibility fallback state, and lock-mode drag affordance state common to
// all four widget cards.
type cardBase struct {
	pal              theme.Palette
	theme            gfx.Theme
	cat              *i18n.Catalog
	pageBg           gfx.Color
	locked           bool
	transparent      bool
	preferOpaqueFill bool
}

func (b *cardBase) init() {
	b.pal = theme.DarkPalette()
	b.theme = theme.ThemeFor(b.pal)
	b.cat = i18n.EN
	b.transparent = true
	b.preferOpaqueFill = false
	b.syncSurface()
}

// Dark reports whether the widget card is currently using Murmur's dark
// appearance palette.
func (b *cardBase) Dark() bool {
	return b.pal.IsDark
}

func (b *cardBase) setDark(dark bool) bool {
	if b.pal.IsDark == dark {
		return false
	}
	b.pal = theme.PaletteFor(dark)
	b.theme = theme.ThemeFor(b.pal)
	b.syncSurface()
	return true
}

// Catalog returns the active localization catalog, defaulting to [i18n.EN].
func (b *cardBase) Catalog() *i18n.Catalog {
	return b.catalog()
}

func (b *cardBase) catalog() *i18n.Catalog {
	if b.cat == nil {
		return i18n.EN
	}
	return b.cat
}

func (b *cardBase) setCatalog(cat *i18n.Catalog) (*i18n.Catalog, bool) {
	if cat == nil {
		cat = i18n.EN
	}
	if b.catalog() == cat {
		return cat, false
	}
	b.cat = cat
	return cat, true
}

// Locked reports whether click-through lock mode is currently enabled on the
// card (disabling interactive window drag regions).
func (b *cardBase) Locked() bool {
	return b.locked
}

// SetLocked updates the card's lock state and reports whether visual/hit-test
// state changed.
func (b *cardBase) SetLocked(locked bool) bool {
	if b.locked == locked {
		return false
	}
	b.locked = locked
	return true
}

// SetTransparent records Viva's OnTransparentChange callback status and updates
// window compositing transparency (outer corner radius and page clear fill).
// It returns true when window transparency changed.
func (b *cardBase) SetTransparent(active bool) bool {
	if b.transparent == active {
		return false
	}
	b.transparent = active
	b.syncSurface()
	return true
}

// SetPreferOpaqueFill records OS accessibility or personalization preferences
// (such as Windows High Contrast or disabled transparency) requesting a solid
// opaque card fill while keeping frameless rounded corners when window
// compositing transparency is active. It returns true when the effective
// [cardBase.OpaqueFallback] surface state changed.
func (b *cardBase) SetPreferOpaqueFill(prefer bool) bool {
	if b.preferOpaqueFill == prefer {
		return false
	}
	wasOpaque := b.OpaqueFallback()
	b.preferOpaqueFill = prefer
	b.syncSurface()
	return b.OpaqueFallback() != wasOpaque
}

// OpaqueFallback reports whether the card is currently painting an opaque solid
// dark fill because either window transparency is unavailable or OS
// accessibility/personalization settings prefer opaque surfaces.
func (b *cardBase) OpaqueFallback() bool {
	return !b.transparent || b.preferOpaqueFill
}

// CornerRadius returns the active outer corner radius for the card root:
// 0 only when window compositing transparency is unavailable (preventing a
// rounded inner border inside an opaque square window), and
// [theme.WidgetRadius] whenever window transparency is active — including when
// OS accessibility/personalization requests an opaque card fill.
func (b *cardBase) CornerRadius() float32 {
	if !b.transparent {
		return 0
	}
	return theme.WidgetRadius
}

func (b *cardBase) syncSurface() {
	if !b.transparent {
		b.pageBg = b.pal.PanelBackgroundSolid
		b.theme.Background = b.pal.PanelBackgroundSolid
	} else {
		// Transparent page fill paired with a zero-alpha ClearColor keeps the 4
		// outer corners outside Radius(WidgetRadius) 100% transparent on macOS
		// Metal and Windows DirectComposition, even when the card root paints
		// an opaque PanelBackgroundSolid fill for accessibility.
		b.pageBg = gfx.Color{}
		b.theme.Background = gfx.Color{}
	}
	if b.OpaqueFallback() {
		b.theme.Card = b.pal.CardBackgroundSolid
	} else {
		b.theme.Card = b.pal.CardBackground
	}
}

func (b *cardBase) surfaceColor() gfx.Color {
	if b.OpaqueFallback() {
		return b.pal.PanelBackgroundSolid
	}
	return b.pal.WidgetBackground
}

func (b *cardBase) borderColor() gfx.Color {
	if b.locked {
		return b.pal.BorderSubtle
	}
	return b.pal.WidgetUnlockedBorder
}

func (b *cardBase) rootContainer(c ui.C) ui.Box {
	box := ui.Column(c).
		Fill().
		PadX(widgetPadX).
		PadY(widgetPadY).
		Radius(b.CornerRadius()).
		Border(theme.BorderWidth, b.borderColor()).
		Background(b.surfaceColor()).
		Clip()
	if !b.locked {
		box = box.MovesWindow()
	}
	return box
}

func (b *cardBase) bindSurfaceCallbacks(cfg *app.Config, inv *app.Invalidator, isActive func() bool) {
	cfg.OnTransparentChange = func(active bool) {
		if isActive != nil && !isActive() {
			return
		}
		if b.SetTransparent(active) && inv != nil {
			inv.Invalidate()
		}
	}
}

func (b *cardBase) baseWindowConfig(title string, placement config.WidgetPlacement) app.Config {
	cfg := app.Config{
		Title:      title,
		Width:      theme.WidgetWidth,
		Height:     theme.WidgetHeight,
		MinWidth:   theme.WidgetWidth,
		MinHeight:  theme.WidgetHeight,
		WindowMode: DefaultWindowMode(),
		// Zero-alpha ClearColor + Transparent keeps the 4 outer corners outside
		// Radius(20) 100% transparent on macOS Metal (_metalLayer.opaque = NO) and
		// Windows DirectComposition. WindowBackdrop stays nil so Windows DWM does
		// not paint a rectangular/8px Acrylic surface behind the custom R20 card.
		ClearColor:  app.Color{},
		Transparent: true,
	}
	b.bindSurfaceCallbacks(&cfg, nil, nil)
	if placement.HasPosition {
		cfg.Origin = new(gfx.Point{
			X: float32(placement.X),
			Y: float32(placement.Y),
		})
	}
	return cfg
}

// chartRingSync tracks up to two bound RingBuffer pointers and their latest
// versions so Viva's AreaChart.Version stays synchronized with primary.Version()
// in single-series mode and strictly advances whenever a buffer swaps (even onto
// a colliding version) or a secondary buffer mutates.
type chartRingSync struct {
	primary    *collector.RingBuffer
	primaryV   uint32
	secondary  *collector.RingBuffer
	secondaryV uint32
	bias       uint32
}

func (s *chartRingSync) sync(primary, secondary *collector.RingBuffer, chartVer *uint32) bool {
	var pV, sV uint32
	if primary != nil {
		pV = primary.Version()
	}
	if secondary != nil {
		sV = secondary.Version()
	}
	if s.primary == primary && s.primaryV == pV && s.secondary == secondary && s.secondaryV == sV {
		return false
	}

	prevVer := *chartVer
	swapped := s.primary != primary || s.secondary != secondary
	s.primary = primary
	s.primaryV = pV
	s.secondary = secondary
	s.secondaryV = sV

	var nextVer uint32
	switch {
	case primary != nil && secondary == nil:
		nextVer = pV + s.bias
		if swapped && nextVer == prevVer {
			s.bias++
			nextVer++
		}
	case primary == nil && secondary == nil:
		s.bias++
		nextVer = prevVer + 1
	default:
		nextVer = prevVer + 1
	}
	*chartVer = nextVer
	return true
}

// CPUCard renders Murmur's frameless CPU desktop widget: aggregate utilization
// percentage, 60-second [chart.AreaChartView], and a compact bucketed core
// load indicator.
type CPUCard struct {
	cardBase

	percentText  string
	coresSummary string
	totalPercent float32
	loadLevel    theme.LoadLevel

	coreBars     [maxCoreBars]float32
	coreBarCount int
	lastCPU      collector.CPUMetrics
	hasCPU       bool

	chart      chart.AreaChartView
	series     [1]chart.Series
	zeroValues [collector.HistoryPoints]float32
	zeroSeries [1][]float32
	ringSync   chartRingSync

	scratch theme.Scratch
}

// NewCPUCard constructs a ready-to-paint [CPUCard] with pre-bound chart series
// and initial zero-state display strings.
func NewCPUCard() *CPUCard {
	c := &CPUCard{
		percentText:  "0%",
		coresSummary: "—",
		loadLevel:    theme.LoadNormal,
	}
	c.init()
	cat := c.catalog()
	c.zeroSeries[0] = c.zeroValues[:]
	c.series[0] = chart.Series{
		Key:   "cpu",
		Label: cat.MetricCPU,
		Color: c.pal.LoadNormal,
	}
	c.chart.Chart = chart.AreaChart{
		Label:       cat.ChartCPUHistory,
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

// ID returns [model.WidgetCPU].
func (c *CPUCard) ID() model.WidgetID {
	return model.WidgetCPU
}

// Title returns [TitleCPU].
func (c *CPUCard) Title() string {
	return TitleCPU
}

// SetDark switches the card between dark and light palettes and refreshes its
// cached chart series color without allocating. It reports whether the polarity
// changed.
func (c *CPUCard) SetDark(dark bool) bool {
	if !c.setDark(dark) {
		return false
	}
	c.series[0].Color = c.pal.ColorForLevel(c.loadLevel)
	return true
}

// SetCatalog updates the card's localization catalog and refreshes cached core
// summary text and chart labels. A nil cat falls back to [i18n.EN]. It reports
// whether the active catalog changed.
func (c *CPUCard) SetCatalog(cat *i18n.Catalog) bool {
	next, changed := c.setCatalog(cat)
	if !changed {
		return false
	}
	c.series[0].Label = next.MetricCPU
	c.chart.Chart.Label = next.ChartCPUHistory
	if c.hasCPU {
		c.applyCores(&c.lastCPU)
	}
	return true
}

// PercentText returns the cached formatted CPU percentage string.
func (c *CPUCard) PercentText() string {
	return c.percentText
}

// CoresSummary returns the cached compact core count and peak summary string.
func (c *CPUCard) CoresSummary() string {
	return c.coresSummary
}

// CoreBuckets returns a read-only slice view over the active bucketed core
// utilization values in [0, 100].
func (c *CPUCard) CoreBuckets() []float32 {
	return c.coreBars[:c.coreBarCount]
}

// ChartVersion returns the current Viva [chart.AreaChart.Version] synchronized
// with the bound CPU [collector.RingBuffer].
func (c *CPUCard) ChartVersion() uint32 {
	return c.chart.Chart.Version
}

// Apply updates cached strings, bucketed core bars, and chart bindings from
// snap and history without heap allocations on steady-state ticks. It reports
// whether any visual state changed and requires a repaint.
func (c *CPUCard) Apply(snap *collector.Snapshot, history HistoryViews) bool {
	changed := c.syncChart(history.CPU)
	if snap == nil {
		return changed
	}

	pct := collector.ClampPercent(snap.CPU.TotalPercent)
	level := theme.LevelForDisplayed(pct, 0)
	nextPercent := theme.StringIfChanged(c.percentText, c.scratch.Percent(pct, 0))
	if nextPercent != c.percentText {
		c.percentText = nextPercent
		changed = true
	}
	if c.loadLevel != level {
		c.loadLevel = level
		c.series[0].Color = c.pal.ColorForLevel(level)
		changed = true
	}
	if c.totalPercent != pct {
		c.totalPercent = pct
	}

	c.lastCPU = snap.CPU
	c.hasCPU = true
	if c.applyCores(&snap.CPU) {
		changed = true
	}
	return changed
}

func (c *CPUCard) syncChart(rb *collector.RingBuffer) bool {
	if rb == nil {
		c.chart.Chart.Values = c.zeroSeries[:]
	} else {
		c.chart.Chart.Values = rb.Series()
	}
	return c.ringSync.sync(rb, nil, &c.chart.Chart.Version)
}

func (c *CPUCard) applyCores(cpu *collector.CPUMetrics) bool {
	cores := cpu.Cores()
	changed := false

	if len(cores) == 0 {
		if c.coreBarCount != 0 {
			clear(c.coreBars[:])
			c.coreBarCount = 0
			changed = true
		}
		nextSummary := "—"
		if cpu.LogicalCoreCount > 0 {
			buf := strconv.AppendUint(c.scratch[:0], uint64(cpu.LogicalCoreCount), 10)
			buf = append(buf, c.catalog().WidgetCoreUnit...)
			nextSummary = theme.StringIfChanged(c.coresSummary, buf)
		}
		if nextSummary != c.coresSummary {
			c.coresSummary = nextSummary
			changed = true
		}
		return changed
	}

	buckets := min(len(cores), maxCoreBars)
	if c.coreBarCount != buckets {
		if buckets < c.coreBarCount {
			clear(c.coreBars[buckets:c.coreBarCount])
		}
		c.coreBarCount = buckets
		changed = true
	}

	var peak float32
	for i := range buckets {
		start := i * len(cores) / buckets
		end := max((i+1)*len(cores)/buckets, start+1)
		var bucketPeak float32
		for j := start; j < end; j++ {
			v := collector.ClampPercent(cores[j])
			bucketPeak = max(bucketPeak, v)
		}
		peak = max(peak, bucketPeak)
		if c.coreBars[i] != bucketPeak {
			c.coreBars[i] = bucketPeak
			changed = true
		}
	}

	totalCores := max(int(cpu.LogicalCoreCount), len(cores))
	buf := strconv.AppendInt(c.scratch[:0], int64(totalCores), 10)
	buf = append(buf, c.catalog().WidgetCoreUnit...)
	buf = append(buf, " · "...)
	buf = theme.AppendPercent(buf, peak, 0)
	nextSummary := theme.StringIfChanged(c.coresSummary, buf)
	if nextSummary != c.coresSummary {
		c.coresSummary = nextSummary
		changed = true
	}
	return changed
}

// PageConfig returns the Viva [ui.PageConfig] bound to this card's view and
// pre-built dark glass theme.
func (c *CPUCard) PageConfig() ui.PageConfig {
	return ui.PageConfig{
		View:       c.View,
		Theme:      &c.theme,
		Background: &c.pageBg,
	}
}

// WindowConfig returns the frameless translucent [app.Config] configured for
// this card at placement.
func (c *CPUCard) WindowConfig(placement config.WidgetPlacement) app.Config {
	return c.baseWindowConfig(c.Title(), placement)
}

// View declares the CPU widget card layout for the current Viva paint frame.
func (c *CPUCard) View(ctx ui.C) {
	cat := c.catalog()
	c.rootContainer(ctx).Gap(4).Children(func() {
		// Header row: sentence-case label + crisp white hero percentage (Orange/Red on high load).
		ui.Row(ctx).FillWidth().Items(ui.Baseline).Justify(ui.Between).Children(func() {
			ui.Text(ctx, cat.MetricCPU).
				FontSize(widgetTitleSize).
				Bold().
				Color(c.pal.TextPrimary)
			ui.Text(ctx, c.percentText).
				FontSize(theme.MetricFontSize).
				Bold().
				Mono().
				Color(c.pal.HeroColorForLevel(c.loadLevel))
		})

		// Compact 60-second CPU utilization area sparkline.
		chart.View(ctx, cat.ChartCPUHistory, &c.chart).
			FillWidth().
			Height(theme.WidgetChartHeight)

		// Footer row: compact bucketed core bars + logical core / peak summary.
		ui.Row(ctx).FillWidth().Items(ui.Center).Justify(ui.Between).Gap(theme.SectionGap).Children(func() {
			ui.Row(ctx).Grow(1).Height(coreBarHeight).Gap(coreBarGap).Items(ui.End).Children(func() {
				n := c.coreBarCount
				if n <= 0 {
					n = maxCoreBars
				}
				for i := range n {
					pct := c.coreBars[i]
					ui.Column(ctx).
						Grow(1).
						FillHeight().
						Justify(ui.End).
						Background(c.pal.TrackBackground).
						Radius(coreBarRadius).
						Clip().
						Children(func() {
							if pct > 0 {
								ui.Container(ctx).
									FillWidth().
									HeightPercent(pct).
									Background(c.pal.ColorForPercent(pct)).
									Radius(coreBarRadius)
							}
						})
				}
			})

			ui.Text(ctx, c.coresSummary).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(c.pal.TextMuted)
		})
	})
}
