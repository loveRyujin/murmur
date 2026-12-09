// Package widget implements Murmur's unified frameless translucent desktop
// summary widget (Compact Card and Slim Bar layouts) and its UI-thread
// lifecycle manager.
//
// All card state, Viva pages, and [Manager] methods belong strictly to the Viva
// UI main thread. Steady-state 1 Hz metric updates avoid heap allocations by
// caching formatted strings via [theme.Scratch], fixed stack/struct byte
// buffers, and [theme.StringIfChanged].
package widget

import (
	"math"
	"strconv"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"murmur/internal/collector"
	"murmur/internal/config"
	"murmur/internal/i18n"
	"murmur/internal/model"
	"murmur/internal/ui/theme"
)

// TitleSummary is the unique top-level Viva/Win32 window title for Murmur's
// unified desktop summary widget.
//
// Viva v0.6.10 registers a single shared Win32 class ("VivaNativeWindow") for
// all windows in the process, so [platform.WidgetWindowManager.FindWidgetWindow]
// locates the widget window by its exact unique title and process ID.
const TitleSummary = "MurmurWidget_Summary"

const (
	// Compact Card geometry constants (in logical pixels).
	summaryCardPadX        float32 = 12
	summaryCardPadY        float32 = 11 // 11*2 + 1*2 border = 24px vertical chrome
	summaryCardGrabberPadT float32 = 4  // 4 top + 3 grabber + 4 bottom margin = 11px matching summaryCardPadY
	summaryCardGrabberW    float32 = 28
	summaryCardGrabberH    float32 = 3
	summaryCardGrabberGapB float32 = 4
	summaryCardRowH        float32 = 22
	summaryCardRowGap      float32 = 10
	summaryCardBadgeSize   float32 = 16
	summaryCardBadgeRadius float32 = 5
	summaryCardBadgeIconSz float32 = 11
	summaryCardLabelW      float32 = 30
	summaryCardPctW        float32 = 34
	summaryCardMetaW       float32 = 68
	summaryCardInnerGap    float32 = 5
	summaryProgressH       float32 = 5
	summaryProgressR       float32 = 2.5
	summaryLabelFontSize   float32 = 11
	summaryValueFontSize   float32 = 11
	summaryMetaFontSize    float32 = 10

	// Slim Bar geometry constants (in logical pixels).
	summaryBarPadX       float32 = 12
	summaryBarGap        float32 = 8
	summaryBarSegGap     float32 = 4
	summaryBarGripW      float32 = 3
	summaryBarGripH      float32 = 12
	summaryBarIconSize   float32 = 12
	summaryBarDividerW   float32 = 1
	summaryBarDividerH   float32 = 13
	summaryBarChromeW            = 37 // 2*PadX(12) + 2*Border(1) + Grip(3) + Gap(8) (constant across locked/unlocked)
	summaryBarSeparatorW         = 17 // Gap(8) + Divider(1) + Gap(8)
	summaryBarMinW               = 120
	summaryBarSegCPUW            = 88
	summaryBarSegGPUW            = 172
	summaryBarSegMemW            = 92
	summaryBarSegNetW            = 166
	summaryBarSegDiskW           = 88

	maxCompactByteRate = 9999.0 * float64(uint64(1)<<60)
	maxCompactBitRate  = 9999.0 * 1e18
)

var (
	compactByteSuffixes = [...]byte{'B', 'K', 'M', 'G', 'T', 'P', 'E'}
	compactRateUnits    = [...]string{"B/s", "K/s", "M/s", "G/s", "T/s", "P/s", "E/s"}
	compactBitRateUnits = [...]string{"bps", "Kbps", "Mbps", "Gbps", "Tbps", "Pbps", "Ebps"}
)

// SummaryMetrics controls which telemetry rows or bar segments are visible in
// [SummaryCard].
type SummaryMetrics struct {
	CPU     bool
	GPU     bool
	Memory  bool
	Network bool
	Disk    bool
}

// Count returns the number of enabled metrics in m.
func (m SummaryMetrics) Count() int {
	n := 0
	if m.CPU {
		n++
	}
	if m.GPU {
		n++
	}
	if m.Memory {
		n++
	}
	if m.Network {
		n++
	}
	if m.Disk {
		n++
	}
	return n
}

// Any reports whether at least one metric is enabled in m.
func (m SummaryMetrics) Any() bool {
	return m.CPU || m.GPU || m.Memory || m.Network || m.Disk
}

// SummaryMetricsFromConfig extracts the enabled metric flags from cfg.
func SummaryMetricsFromConfig(cfg config.Config) SummaryMetrics {
	return SummaryMetrics{
		CPU:     cfg.Widgets[model.WidgetCPU].Enabled,
		GPU:     cfg.Widgets[model.WidgetGPU].Enabled,
		Memory:  cfg.Widgets[model.WidgetMemory].Enabled,
		Network: cfg.Widgets[model.WidgetNetwork].Enabled,
		Disk:    cfg.Widgets[model.WidgetDisk].Enabled,
	}
}

// cardBase owns the shared Viva theme, window transparency / solid-fill
// accessibility fallback state, and lock-mode drag affordance state.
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
// fill because either window transparency is unavailable or OS
// accessibility/personalization settings prefer opaque surfaces.
func (b *cardBase) OpaqueFallback() bool {
	return !b.transparent || b.preferOpaqueFill
}

func (b *cardBase) syncSurface() {
	if !b.transparent {
		b.pageBg = b.pal.PanelBackgroundSolid
		b.theme.Background = b.pal.PanelBackgroundSolid
	} else {
		// Transparent page fill paired with a zero-alpha ClearColor keeps the 4
		// outer corners outside the rounded surface 100% transparent on macOS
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

// SummaryCard renders Murmur's unified adaptive desktop summary widget in
// either Compact Card ([model.WidgetLayoutCard]) or Slim Bar
// ([model.WidgetLayoutBar]) layout.
type SummaryCard struct {
	cardBase

	layout  model.WidgetLayout
	metrics SummaryMetrics
	netUnit model.NetUnit

	// Cached CPU display state.
	cpuBarPct      float32
	cpuPercentText string
	cpuMetaText    string
	cpuLevel       theme.LoadLevel
	lastCPU        collector.CPUMetrics
	hasCPU         bool

	// Cached GPU display state.
	gpuAvailable     bool
	gpuBarPct        float32
	gpuPercentText   string
	gpuMetaText      string
	gpuVRAMBadgeText string
	gpuHasVRAMBadge  bool
	gpuLevel         theme.LoadLevel
	gpuVRAMLevel     theme.LoadLevel
	lastGPU          collector.GPUMetrics
	hasGPU           bool

	// Cached Memory display state.
	memBarPct      float32
	memPercentText string
	memMetaText    string
	memLevel       theme.LoadLevel

	// Cached Disk display state.
	diskBarPct      float32
	diskPercentText string
	diskMetaText    string
	diskLevel       theme.LoadLevel
	lastDisk        collector.DiskMetrics
	hasDisk         bool

	// Cached Network display state.
	netDownText string
	netUpText   string
	lastNetDown float64
	lastNetUp   float64
	hasNet      bool

	scratch theme.Scratch
	metaBuf [48]byte
}

// NewSummaryCard constructs a ready-to-paint [SummaryCard] initialized to
// dark mode, English catalog, bytes/sec network unit, Compact Card layout, and
// default metrics (CPU, GPU, Memory, Network enabled; Disk disabled).
func NewSummaryCard() *SummaryCard {
	c := &SummaryCard{
		layout: model.WidgetLayoutCard,
		metrics: SummaryMetrics{
			CPU:     true,
			GPU:     true,
			Memory:  true,
			Network: true,
			Disk:    false,
		},
		netUnit:         model.NetUnitBytes,
		cpuPercentText:  "0%",
		cpuMetaText:     "—",
		cpuLevel:        theme.LoadNormal,
		gpuPercentText:  "—",
		gpuMetaText:     "—",
		gpuLevel:        theme.LoadNormal,
		gpuVRAMLevel:    theme.LoadNormal,
		memPercentText:  "0%",
		memMetaText:     "—",
		memLevel:        theme.LoadNormal,
		diskPercentText: "0%",
		diskMetaText:    "—",
		diskLevel:       theme.LoadNormal,
		netDownText:     "↓ 0B/s",
		netUpText:       "↑ 0B/s",
	}
	c.init()
	return c
}

// Title returns [TitleSummary].
func (c *SummaryCard) Title() string {
	return TitleSummary
}

// SetDark switches the card between dark and light palettes. It reports whether
// the polarity changed.
func (c *SummaryCard) SetDark(dark bool) bool {
	return c.setDark(dark)
}

// SetCatalog updates the localization catalog and refreshes localized cached
// metadata strings (CPU core unit, GPU VRAM label, Disk free suffix). A nil cat
// falls back to [i18n.EN]. It reports whether the active catalog changed.
func (c *SummaryCard) SetCatalog(cat *i18n.Catalog) bool {
	_, changed := c.setCatalog(cat)
	if !changed {
		return false
	}
	if c.hasCPU {
		c.applyCPU(&c.lastCPU)
	}
	if c.hasGPU {
		c.applyGPU(&c.lastGPU)
	}
	if c.hasDisk {
		c.applyDisk(&c.lastDisk)
	}
	return true
}

// NetUnit returns the active network throughput unit, defaulting to
// [model.NetUnitBytes].
func (c *SummaryCard) NetUnit() model.NetUnit {
	if c.netUnit.Valid() {
		return c.netUnit
	}
	return model.NetUnitBytes
}

// SetNetUnit updates the network throughput display unit and reformats cached
// network rates immediately. An invalid unit falls back to [model.NetUnitBytes].
// It reports whether the unit changed.
func (c *SummaryCard) SetNetUnit(unit model.NetUnit) bool {
	if !unit.Valid() {
		unit = model.NetUnitBytes
	}
	if c.NetUnit() == unit {
		return false
	}
	c.netUnit = unit
	if c.hasNet {
		c.applyNetwork(c.lastNetDown, c.lastNetUp)
	} else {
		c.applyNetwork(0, 0)
	}
	return true
}

// Layout returns the active [model.WidgetLayout], defaulting to
// [model.WidgetLayoutCard].
func (c *SummaryCard) Layout() model.WidgetLayout {
	if c.layout.Valid() {
		return c.layout
	}
	return model.WidgetLayoutCard
}

// SetLayout updates the summary widget layout form factor. An invalid layout
// falls back to [model.WidgetLayoutCard]. It reports whether the layout changed.
func (c *SummaryCard) SetLayout(layout model.WidgetLayout) bool {
	if !layout.Valid() {
		layout = model.WidgetLayoutCard
	}
	if c.Layout() == layout {
		return false
	}
	c.layout = layout
	return true
}

// Metrics returns the active [SummaryMetrics] selection.
func (c *SummaryCard) Metrics() SummaryMetrics {
	return c.metrics
}

// SetMetrics updates which metrics are displayed by the summary widget. It
// reports whether the selection changed.
func (c *SummaryCard) SetMetrics(metrics SummaryMetrics) bool {
	if c.metrics == metrics {
		return false
	}
	c.metrics = metrics
	return true
}

// CornerRadius returns the active outer corner radius: 0 when window
// transparency is unavailable, [theme.SummaryBarRadius] (17) in Slim Bar mode,
// and [theme.SummaryCardRadius] (16) in Compact Card mode.
func (c *SummaryCard) CornerRadius() float32 {
	if !c.transparent {
		return 0
	}
	if c.Layout() == model.WidgetLayoutBar {
		return theme.SummaryBarRadius
	}
	return theme.SummaryCardRadius
}

// Dimensions computes the deterministic window width and height in logical
// pixels for the active layout and enabled metrics.
func (c *SummaryCard) Dimensions() (width, height int) {
	if c.Layout() == model.WidgetLayoutBar {
		n := c.metrics.Count()
		if n == 0 {
			return summaryBarMinW, theme.SummaryBarHeight
		}
		w := summaryBarChromeW + (n-1)*summaryBarSeparatorW
		if c.metrics.CPU {
			w += summaryBarSegCPUW
		}
		if c.metrics.GPU {
			w += summaryBarSegGPUW
		}
		if c.metrics.Memory {
			w += summaryBarSegMemW
		}
		if c.metrics.Network {
			w += summaryBarSegNetW
		}
		if c.metrics.Disk {
			w += summaryBarSegDiskW
		}
		return max(w, summaryBarMinW), theme.SummaryBarHeight
	}

	n := max(c.metrics.Count(), 1)
	h := 24 + n*22 + (n-1)*10
	return theme.SummaryCardWidth, h
}

// CPUPercentText returns the cached formatted CPU utilization string.
func (c *SummaryCard) CPUPercentText() string { return c.cpuPercentText }

// CPUMetaText returns the cached compact CPU core count string (e.g. "8C" / "8核").
func (c *SummaryCard) CPUMetaText() string { return c.cpuMetaText }

// GPUAvailable reports whether the latest snapshot contained a valid active GPU.
func (c *SummaryCard) GPUAvailable() bool { return c.gpuAvailable }

// GPUPercentText returns the cached formatted GPU utilization string or "—".
func (c *SummaryCard) GPUPercentText() string { return c.gpuPercentText }

// GPUMetaText returns the cached right-column GPU memory text ("VRAM 33%",
// "显存 33%", compact unified bytes, or "—").
func (c *SummaryCard) GPUMetaText() string { return c.gpuMetaText }

// GPUVRAMBadgeText returns the cached dedicated VRAM badge string ("VRAM 33%" /
// "显存 33%"), or "" when dedicated VRAM is absent.
func (c *SummaryCard) GPUVRAMBadgeText() string { return c.gpuVRAMBadgeText }

// MemoryPercentText returns the cached formatted memory utilization string.
func (c *SummaryCard) MemoryPercentText() string { return c.memPercentText }

// MemoryMetaText returns the cached compact memory ratio string (e.g. "14/32G").
func (c *SummaryCard) MemoryMetaText() string { return c.memMetaText }

// DiskPercentText returns the cached formatted disk utilization string.
func (c *SummaryCard) DiskPercentText() string { return c.diskPercentText }

// DiskMetaText returns the cached compact disk free-space string (e.g. "148G free").
func (c *SummaryCard) DiskMetaText() string { return c.diskMetaText }

// NetDownText returns the cached formatted download rate string (e.g. "↓ 12.4M/s").
func (c *SummaryCard) NetDownText() string { return c.netDownText }

// NetUpText returns the cached formatted upload rate string (e.g. "↑ 320K/s").
func (c *SummaryCard) NetUpText() string { return c.netUpText }

// Apply updates cached strings and severity tiers from snap without heap
// allocations on steady-state ticks. It returns true only when at least one
// currently enabled metric's visible output changed.
func (c *SummaryCard) Apply(snap *collector.Snapshot) bool {
	if snap == nil {
		return false
	}

	c.lastCPU = snap.CPU
	c.hasCPU = true
	cpuChanged := c.applyCPU(&snap.CPU)

	c.lastGPU = snap.GPU
	c.hasGPU = true
	gpuChanged := c.applyGPU(&snap.GPU)

	memChanged := c.applyMemory(&snap.Memory)

	c.lastDisk = snap.Disk
	c.hasDisk = true
	diskChanged := c.applyDisk(&snap.Disk)

	c.lastNetDown = snap.Network.DownloadBytesPerSec
	c.lastNetUp = snap.Network.UploadBytesPerSec
	c.hasNet = true
	netChanged := c.applyNetwork(c.lastNetDown, c.lastNetUp)

	return (c.metrics.CPU && cpuChanged) ||
		(c.metrics.GPU && gpuChanged) ||
		(c.metrics.Memory && memChanged) ||
		(c.metrics.Disk && diskChanged) ||
		(c.metrics.Network && netChanged)
}

func (c *SummaryCard) applyCPU(cpu *collector.CPUMetrics) bool {
	changed := false
	pct := collector.ClampPercent(cpu.TotalPercent)
	barPct := quantizeWholePercent(pct)
	level := theme.LevelForDisplayed(pct, 0)

	nextPct := theme.StringIfChanged(c.cpuPercentText, c.scratch.Percent(pct, 0))
	if nextPct != c.cpuPercentText {
		c.cpuPercentText = nextPct
		changed = true
	}
	if c.cpuLevel != level {
		c.cpuLevel = level
		changed = true
	}
	if c.cpuBarPct != barPct {
		c.cpuBarPct = barPct
		if c.Layout() == model.WidgetLayoutCard {
			changed = true
		}
	}

	totalCores := max(int(cpu.LogicalCoreCount), len(cpu.Cores()))
	nextMeta := "—"
	if totalCores > 0 {
		buf := strconv.AppendInt(c.metaBuf[:0], int64(totalCores), 10)
		buf = append(buf, c.catalog().WidgetCoreUnit...)
		nextMeta = theme.StringIfChanged(c.cpuMetaText, buf)
	}
	if nextMeta != c.cpuMetaText {
		c.cpuMetaText = nextMeta
		if c.Layout() == model.WidgetLayoutCard {
			changed = true
		}
	}
	return changed
}

func (c *SummaryCard) applyGPU(gpu *collector.GPUMetrics) bool {
	changed := false
	cat := c.catalog()

	active, ok := gpu.Active()
	if !ok {
		if c.gpuAvailable {
			c.gpuAvailable = false
			changed = true
		}
		if c.gpuPercentText != "—" {
			c.gpuPercentText = "—"
			changed = true
		}
		if c.gpuBarPct != 0 {
			c.gpuBarPct = 0
			if c.Layout() == model.WidgetLayoutCard {
				changed = true
			}
		}
		if c.gpuLevel != theme.LoadNormal {
			c.gpuLevel = theme.LoadNormal
			changed = true
		}
		if c.gpuMetaText != "—" {
			c.gpuMetaText = "—"
			if c.Layout() == model.WidgetLayoutCard {
				changed = true
			}
		}
		if c.gpuVRAMBadgeText != "" {
			c.gpuVRAMBadgeText = ""
			changed = true
		}
		if c.gpuHasVRAMBadge {
			c.gpuHasVRAMBadge = false
			changed = true
		}
		if c.gpuVRAMLevel != theme.LoadNormal {
			c.gpuVRAMLevel = theme.LoadNormal
			changed = true
		}
		return changed
	}

	if !c.gpuAvailable {
		c.gpuAvailable = true
		changed = true
	}

	pct := collector.ClampPercent(active.UtilPercent)
	barPct := quantizeWholePercent(pct)
	level := theme.LevelForDisplayed(pct, 0)

	nextPct := theme.StringIfChanged(c.gpuPercentText, c.scratch.Percent(pct, 0))
	if nextPct != c.gpuPercentText {
		c.gpuPercentText = nextPct
		changed = true
	}
	if c.gpuLevel != level {
		c.gpuLevel = level
		changed = true
	}
	if c.gpuBarPct != barPct {
		c.gpuBarPct = barPct
		if c.Layout() == model.WidgetLayoutCard {
			changed = true
		}
	}

	var (
		nextMeta      = "—"
		nextBadge     string
		nextHasBadge  bool
		nextVRAMLevel = theme.LoadNormal
	)
	switch {
	case active.VRAMTotalBytes > 0:
		vramPct := collector.ClampPercent(float32((float64(active.VRAMUsedBytes) * 100.0) / float64(active.VRAMTotalBytes)))
		nextVRAMLevel = theme.LevelForDisplayed(vramPct, 0)
		buf := append(c.metaBuf[:0], cat.VRAMShortLabel...)
		buf = append(buf, ' ')
		buf = theme.AppendPercent(buf, vramPct, 0)
		nextBadge = theme.StringIfChanged(c.gpuVRAMBadgeText, buf)
		nextMeta = theme.StringIfChanged(c.gpuMetaText, buf)
		nextHasBadge = true
	case active.VRAMUsedBytes > 0:
		buf := appendCompactBytes(c.metaBuf[:0], active.VRAMUsedBytes)
		nextMeta = theme.StringIfChanged(c.gpuMetaText, buf)
	}

	if nextHasBadge != c.gpuHasVRAMBadge {
		c.gpuHasVRAMBadge = nextHasBadge
		changed = true
	}
	if nextBadge != c.gpuVRAMBadgeText {
		c.gpuVRAMBadgeText = nextBadge
		changed = true
	}
	if nextVRAMLevel != c.gpuVRAMLevel {
		c.gpuVRAMLevel = nextVRAMLevel
		changed = true
	}
	if nextMeta != c.gpuMetaText {
		c.gpuMetaText = nextMeta
		changed = true
	}
	return changed
}

func (c *SummaryCard) applyMemory(mem *collector.MemoryMetrics) bool {
	changed := false
	pct := collector.ClampPercent(mem.UsedPercent)
	barPct := quantizeWholePercent(pct)
	level := theme.LevelForDisplayed(pct, 0)

	nextPct := theme.StringIfChanged(c.memPercentText, c.scratch.Percent(pct, 0))
	if nextPct != c.memPercentText {
		c.memPercentText = nextPct
		changed = true
	}
	if c.memLevel != level {
		c.memLevel = level
		changed = true
	}
	if c.memBarPct != barPct {
		c.memBarPct = barPct
		if c.Layout() == model.WidgetLayoutCard {
			changed = true
		}
	}

	nextMeta := "—"
	if mem.TotalBytes > 0 {
		buf := appendCompactByteRatio(c.metaBuf[:0], mem.UsedBytes, mem.TotalBytes)
		nextMeta = theme.StringIfChanged(c.memMetaText, buf)
	}
	if nextMeta != c.memMetaText {
		c.memMetaText = nextMeta
		if c.Layout() == model.WidgetLayoutCard {
			changed = true
		}
	}
	return changed
}

func (c *SummaryCard) applyDisk(disk *collector.DiskMetrics) bool {
	changed := false
	pct := collector.ClampPercent(disk.UsedPercent)
	barPct := quantizeWholePercent(pct)
	level := theme.LevelForDisplayed(pct, 0)

	nextPct := theme.StringIfChanged(c.diskPercentText, c.scratch.Percent(pct, 0))
	if nextPct != c.diskPercentText {
		c.diskPercentText = nextPct
		changed = true
	}
	if c.diskLevel != level {
		c.diskLevel = level
		changed = true
	}
	if c.diskBarPct != barPct {
		c.diskBarPct = barPct
		if c.Layout() == model.WidgetLayoutCard {
			changed = true
		}
	}

	nextMeta := "—"
	if disk.TotalBytes > 0 {
		freeBytes := uint64(0)
		if disk.TotalBytes > disk.UsedBytes {
			freeBytes = disk.TotalBytes - disk.UsedBytes
		}
		buf := appendCompactBytes(c.metaBuf[:0], freeBytes)
		buf = append(buf, c.catalog().WidgetFreeShortSuffix...)
		nextMeta = theme.StringIfChanged(c.diskMetaText, buf)
	}
	if nextMeta != c.diskMetaText {
		c.diskMetaText = nextMeta
		if c.Layout() == model.WidgetLayoutCard {
			changed = true
		}
	}
	return changed
}

func (c *SummaryCard) applyNetwork(downBytesPerSec, upBytesPerSec float64) bool {
	changed := false
	unit := c.NetUnit()

	downBuf := append(c.metaBuf[:0], "↓ "...)
	downBuf = appendCompactRate(downBuf, downBytesPerSec, unit)
	nextDown := theme.StringIfChanged(c.netDownText, downBuf)
	if nextDown != c.netDownText {
		c.netDownText = nextDown
		changed = true
	}

	upBuf := append(c.metaBuf[:0], "↑ "...)
	upBuf = appendCompactRate(upBuf, upBytesPerSec, unit)
	nextUp := theme.StringIfChanged(c.netUpText, upBuf)
	if nextUp != c.netUpText {
		c.netUpText = nextUp
		changed = true
	}
	return changed
}

// PageConfig returns the Viva [ui.PageConfig] bound to this card's view and
// pre-built translucent glass theme.
func (c *SummaryCard) PageConfig() ui.PageConfig {
	return ui.PageConfig{
		View:       c.View,
		Theme:      &c.theme,
		Background: &c.pageBg,
	}
}

// WindowConfig returns the frameless translucent [app.Config] sized for the
// active layout and enabled metrics at pos.
func (c *SummaryCard) WindowConfig(pos config.WidgetPosition) app.Config {
	w, h := c.Dimensions()
	cfg := app.Config{
		Title:      c.Title(),
		Width:      w,
		Height:     h,
		MinWidth:   w,
		MinHeight:  h,
		WindowMode: DefaultWindowMode(),
		// Zero-alpha ClearColor + Transparent keeps the 4 outer corners outside
		// the rounded surface 100% transparent on macOS Metal and Windows
		// DirectComposition. WindowBackdrop stays nil so Windows DWM does not
		// paint a rectangular/8px Acrylic surface behind the custom card/pill.
		ClearColor:  app.Color{},
		Transparent: true,
	}
	c.bindSurfaceCallbacks(&cfg, nil, nil)
	if pos.HasPosition {
		cfg.Origin = new(gfx.Point{
			X: float32(pos.X),
			Y: float32(pos.Y),
		})
	}
	return cfg
}

// View declares the summary widget layout for the current Viva paint frame.
func (c *SummaryCard) View(ctx ui.C) {
	if c.Layout() == model.WidgetLayoutBar {
		c.viewBar(ctx)
		return
	}
	c.viewCard(ctx)
}

func (c *SummaryCard) applySurface(box ui.Box) ui.Box {
	if c.OpaqueFallback() {
		return box.Background(c.surfaceColor())
	}
	return box.Gradient(ui.ToBottom, c.pal.WidgetSheenTop, c.pal.WidgetSheenBottom)
}

func (c *SummaryCard) renderCardIconBadge(ctx ui.C, icon gfx.Icon, accent gfx.Color) {
	ui.Row(ctx).
		Size(summaryCardBadgeSize, summaryCardBadgeSize).
		Radius(summaryCardBadgeRadius).
		Background(c.pal.IconBadgeBg(accent)).
		Items(ui.Center).
		Justify(ui.Center).
		Shrink(0).
		Children(func() {
			ui.Icon(ctx, icon).
				Size(summaryCardBadgeIconSz, summaryCardBadgeIconSz).
				Color(accent)
		})
}

func (c *SummaryCard) viewCard(ctx ui.C) {
	cat := c.catalog()
	root := c.applySurface(
		ui.Column(ctx).
			Fill().
			PadLeft(summaryCardPadX).
			PadRight(summaryCardPadX).
			PadBottom(summaryCardPadY).
			Radius(c.CornerRadius()).
			Border(theme.BorderWidth, c.borderColor()).
			Clip(),
	)
	if !c.locked {
		root = root.PadTop(summaryCardGrabberPadT).MovesWindow()
	} else {
		root = root.PadTop(summaryCardPadY)
	}
	root.Children(func() {
		if !c.locked {
			ui.Row(ctx).
				FillWidth().
				Justify(ui.Center).
				MarginBottom(summaryCardGrabberGapB).
				Children(func() {
					ui.Container(ctx).
						Size(summaryCardGrabberW, summaryCardGrabberH).
						Radius(999).
						Background(c.pal.BorderStrong)
				})
		}

		ui.Column(ctx).FillWidth().Gap(summaryCardRowGap).Children(func() {
			if c.metrics.CPU {
				c.renderCardBarRow(
					ctx,
					theme.IconCPU,
					c.pal.LoadNormal,
					cat.TabCPU,
					c.cpuPercentText,
					c.pal.HeroColorForLevel(c.cpuLevel),
					c.cpuBarPct,
					c.pal.ColorForLevel(c.cpuLevel),
					c.cpuMetaText,
					c.pal.TextMuted,
				)
			}
			if c.metrics.GPU {
				pctColor := c.pal.TextMuted
				if c.gpuAvailable {
					pctColor = c.pal.HeroColorForLevel(c.gpuLevel)
				}
				barColor := c.pal.AccentGPU
				switch c.gpuLevel {
				case theme.LoadWarning:
					barColor = c.pal.LoadWarning
				case theme.LoadCritical:
					barColor = c.pal.LoadCritical
				}
				metaColor := c.pal.TextMuted
				if c.gpuHasVRAMBadge {
					metaColor = c.pal.VRAMBarColor(c.gpuVRAMLevel)
				}
				c.renderCardBarRow(
					ctx,
					theme.IconGPU,
					c.pal.AccentGPU,
					cat.TabGPU,
					c.gpuPercentText,
					pctColor,
					c.gpuBarPct,
					barColor,
					c.gpuMetaText,
					metaColor,
				)
			}
			if c.metrics.Memory {
				barColor := c.pal.AccentMemory
				switch c.memLevel {
				case theme.LoadWarning:
					barColor = c.pal.LoadWarning
				case theme.LoadCritical:
					barColor = c.pal.LoadCritical
				}
				c.renderCardBarRow(
					ctx,
					theme.IconMemory,
					c.pal.AccentMemory,
					cat.TabMem,
					c.memPercentText,
					c.pal.HeroColorForLevel(c.memLevel),
					c.memBarPct,
					barColor,
					c.memMetaText,
					c.pal.TextMuted,
				)
			}
			if c.metrics.Disk {
				barColor := c.pal.AccentDisk
				switch c.diskLevel {
				case theme.LoadWarning:
					barColor = c.pal.LoadWarning
				case theme.LoadCritical:
					barColor = c.pal.LoadCritical
				}
				c.renderCardBarRow(
					ctx,
					theme.IconDisk,
					c.pal.AccentDisk,
					cat.TabDisk,
					c.diskPercentText,
					c.pal.HeroColorForLevel(c.diskLevel),
					c.diskBarPct,
					barColor,
					c.diskMetaText,
					c.pal.TextMuted,
				)
			}
			if c.metrics.Network {
				c.renderCardNetRow(ctx, cat.TabNet)
			}
		})
	})
}

func (c *SummaryCard) renderCardBarRow(
	ctx ui.C,
	icon gfx.Icon,
	accent gfx.Color,
	label string,
	pctText string,
	pctColor gfx.Color,
	barPct float32,
	barColor gfx.Color,
	metaText string,
	metaColor gfx.Color,
) {
	ui.Row(ctx).FillWidth().Height(summaryCardRowH).Items(ui.Center).Gap(summaryCardInnerGap).Children(func() {
		c.renderCardIconBadge(ctx, icon, accent)

		ui.Row(ctx).Width(summaryCardLabelW).Items(ui.Center).Shrink(0).Children(func() {
			ui.Text(ctx, label).
				FontSize(summaryLabelFontSize).
				Color(c.pal.TextSecondary).
				Shrink(0)
		})

		ui.Row(ctx).Width(summaryCardPctW).Items(ui.Center).Justify(ui.End).Shrink(0).Children(func() {
			ui.Text(ctx, pctText).
				FontSize(summaryValueFontSize).
				Bold().
				Mono().
				Color(pctColor).
				Shrink(0)
		})

		ui.Row(ctx).
			Grow(1).
			Basis(0).
			Height(summaryProgressH).
			Radius(summaryProgressR).
			Background(c.pal.TrackBackground).
			Clip().
			Children(func() {
				if barPct > 0 {
					ui.Container(ctx).
						FillHeight().
						WidthPercent(barPct).
						Radius(summaryProgressR).
						Background(barColor)
				}
			})

		ui.Row(ctx).Width(summaryCardMetaW).Items(ui.Center).Justify(ui.End).Shrink(0).Children(func() {
			ui.Text(ctx, metaText).
				FontSize(summaryMetaFontSize).
				Mono().
				Color(metaColor).
				Shrink(0)
		})
	})
}

func (c *SummaryCard) renderCardNetRow(ctx ui.C, label string) {
	ui.Row(ctx).FillWidth().Height(summaryCardRowH).Items(ui.Center).Gap(summaryCardInnerGap).Children(func() {
		c.renderCardIconBadge(ctx, theme.IconNetwork, c.pal.AccentDownload)

		ui.Row(ctx).Width(summaryCardLabelW).Items(ui.Center).Shrink(0).Children(func() {
			ui.Text(ctx, label).
				FontSize(summaryLabelFontSize).
				Color(c.pal.TextSecondary).
				Shrink(0)
		})

		ui.Spacer(ctx)

		ui.Row(ctx).Items(ui.Center).Gap(8).Shrink(0).Children(func() {
			ui.Text(ctx, c.netDownText).
				FontSize(summaryMetaFontSize).
				Bold().
				Mono().
				Color(c.pal.AccentDownload).
				Shrink(0)
			ui.Text(ctx, c.netUpText).
				FontSize(summaryMetaFontSize).
				Bold().
				Mono().
				Color(c.pal.AccentUpload).
				Shrink(0)
		})
	})
}

func (c *SummaryCard) viewBar(ctx ui.C) {
	cat := c.catalog()
	root := c.applySurface(
		ui.Row(ctx).
			Fill().
			PadX(summaryBarPadX).
			Items(ui.Center).
			Justify(ui.Center).
			Gap(summaryBarGap).
			Radius(c.CornerRadius()).
			Border(theme.BorderWidth, c.borderColor()).
			Clip(),
	)
	if !c.locked {
		root = root.MovesWindow()
	}
	root.Children(func() {
		if !c.locked {
			ui.Container(ctx).
				Size(summaryBarGripW, summaryBarGripH).
				Radius(999).
				Background(c.pal.BorderStrong).
				Shrink(0)
		}

		emitted := false
		emitSep := func() {
			if emitted {
				ui.Container(ctx).
					Size(summaryBarDividerW, summaryBarDividerH).
					Background(c.pal.HairlineDivider).
					Shrink(0)
			}
			emitted = true
		}

		if c.metrics.CPU {
			emitSep()
			c.renderBarMetric(ctx, theme.IconCPU, c.pal.LoadNormal, cat.TabCPU, c.cpuPercentText, c.pal.HeroColorForLevel(c.cpuLevel))
		}
		if c.metrics.GPU {
			emitSep()
			pctColor := c.pal.TextMuted
			if c.gpuAvailable {
				pctColor = c.pal.HeroColorForLevel(c.gpuLevel)
			}
			ui.Row(ctx).Items(ui.Center).Gap(summaryBarSegGap).Shrink(0).Children(func() {
				ui.Icon(ctx, theme.IconGPU).
					Size(summaryBarIconSize, summaryBarIconSize).
					Color(c.pal.AccentGPU).
					Shrink(0)
				ui.Text(ctx, cat.TabGPU).
					FontSize(summaryLabelFontSize).
					Color(c.pal.TextSecondary).
					Shrink(0)
				ui.Text(ctx, c.gpuPercentText).
					FontSize(summaryValueFontSize).
					Bold().
					Mono().
					Color(pctColor).
					Shrink(0)
				if c.gpuHasVRAMBadge {
					ui.Row(ctx).
						PadX(4).
						PadY(1).
						Radius(999).
						Background(c.pal.VRAMBadgeBg(c.gpuVRAMLevel)).
						Items(ui.Center).
						Shrink(0).
						Children(func() {
							ui.Text(ctx, c.gpuVRAMBadgeText).
								FontSize(summaryMetaFontSize).
								Bold().
								Mono().
								Color(c.pal.VRAMBarColor(c.gpuVRAMLevel)).
								Shrink(0)
						})
				} else if c.gpuAvailable && c.gpuMetaText != "" && c.gpuMetaText != "—" {
					ui.Text(ctx, c.gpuMetaText).
						FontSize(summaryMetaFontSize).
						Mono().
						Color(c.pal.TextMuted).
						Shrink(0)
				}
			})
		}
		if c.metrics.Memory {
			emitSep()
			c.renderBarMetric(ctx, theme.IconMemory, c.pal.AccentMemory, cat.TabMem, c.memPercentText, c.pal.HeroColorForLevel(c.memLevel))
		}
		if c.metrics.Network {
			emitSep()
			ui.Row(ctx).Items(ui.Center).Gap(6).Shrink(0).Children(func() {
				ui.Text(ctx, c.netDownText).
					FontSize(summaryValueFontSize).
					Bold().
					Mono().
					Color(c.pal.AccentDownload).
					Shrink(0)
				ui.Text(ctx, c.netUpText).
					FontSize(summaryValueFontSize).
					Bold().
					Mono().
					Color(c.pal.AccentUpload).
					Shrink(0)
			})
		}
		if c.metrics.Disk {
			emitSep()
			c.renderBarMetric(ctx, theme.IconDisk, c.pal.AccentDisk, cat.TabDisk, c.diskPercentText, c.pal.HeroColorForLevel(c.diskLevel))
		}
	})
}

func (c *SummaryCard) renderBarMetric(
	ctx ui.C,
	icon gfx.Icon,
	accent gfx.Color,
	label string,
	pctText string,
	pctColor gfx.Color,
) {
	ui.Row(ctx).Items(ui.Center).Gap(summaryBarSegGap).Shrink(0).Children(func() {
		ui.Icon(ctx, icon).
			Size(summaryBarIconSize, summaryBarIconSize).
			Color(accent).
			Shrink(0)
		ui.Text(ctx, label).
			FontSize(summaryLabelFontSize).
			Color(c.pal.TextSecondary).
			Shrink(0)
		ui.Text(ctx, pctText).
			FontSize(summaryValueFontSize).
			Bold().
			Mono().
			Color(pctColor).
			Shrink(0)
	})
}

func quantizeWholePercent(pct float32) float32 {
	clamped := collector.ClampPercent(pct)
	rounded := math.Round(float64(clamped))
	if rounded < 0 {
		return 0
	}
	if rounded > 100 {
		return 100
	}
	return float32(rounded)
}

func appendCompactBytes(dst []byte, bytes uint64) []byte {
	val := float64(bytes)
	u := 0
	for u < len(compactByteSuffixes)-1 && val >= 1024 {
		val /= 1024
		u++
	}
	for u < len(compactByteSuffixes)-1 {
		if u <= 1 || val >= 10 {
			if math.Round(val) < 1024 {
				break
			}
		} else if math.Round(val*10) < 10240 {
			break
		}
		val /= 1024
		u++
	}
	dst = appendCompactScaled(dst, val, u, 10)
	return append(dst, compactByteSuffixes[u])
}

func appendCompactByteRatio(dst []byte, used, total uint64) []byte {
	ref := float64(max(used, total))
	u := 0
	for u < len(compactByteSuffixes)-1 && ref >= 1024 {
		ref /= 1024
		u++
	}
	for u < len(compactByteSuffixes)-1 {
		if u <= 1 || ref >= 10 {
			if math.Round(ref) < 1024 {
				break
			}
		} else if math.Round(ref*10) < 10240 {
			break
		}
		ref /= 1024
		u++
	}
	divisor := float64(uint64(1) << (u * 10))
	usedScaled := float64(used) / divisor
	totalScaled := float64(total) / divisor

	if u <= 1 || totalScaled >= 10 {
		dst = strconv.AppendUint(dst, uint64(math.Round(usedScaled)), 10)
		dst = append(dst, '/')
		dst = strconv.AppendUint(dst, uint64(math.Round(totalScaled)), 10)
	} else {
		dst = appendOneDecimal(dst, usedScaled)
		dst = append(dst, '/')
		dst = appendOneDecimal(dst, totalScaled)
	}
	return append(dst, compactByteSuffixes[u])
}

func appendCompactRate(dst []byte, bytesPerSec float64, unit model.NetUnit) []byte {
	if unit == model.NetUnitBits {
		rate := collector.ClampRate(bytesPerSec)
		var bitsPerSec float64
		if rate >= maxCompactBitRate/8 {
			bitsPerSec = maxCompactBitRate
		} else {
			bitsPerSec = rate * 8
		}
		val := bitsPerSec
		u := 0
		for u < len(compactBitRateUnits)-1 && val >= 1000 {
			val /= 1000
			u++
		}
		for u < len(compactBitRateUnits)-1 {
			if u <= 1 || val >= 100 {
				if math.Round(val) < 1000 {
					break
				}
			} else if math.Round(val*10) < 10000 {
				break
			}
			val /= 1000
			u++
		}
		dst = appendCompactScaled(dst, val, u, 100)
		return append(dst, compactBitRateUnits[u]...)
	}

	rate := min(collector.ClampRate(bytesPerSec), maxCompactByteRate)
	val := rate
	u := 0
	for u < len(compactRateUnits)-1 && val >= 1024 {
		val /= 1024
		u++
	}
	for u < len(compactRateUnits)-1 {
		if u <= 1 || val >= 100 {
			if math.Round(val) < 1024 {
				break
			}
		} else if math.Round(val*10) < 10240 {
			break
		}
		val /= 1024
		u++
	}
	dst = appendCompactScaled(dst, val, u, 100)
	return append(dst, compactRateUnits[u]...)
}

func appendCompactScaled(dst []byte, val float64, unitIdx int, intThreshold float64) []byte {
	if unitIdx <= 1 || val >= intThreshold {
		return strconv.AppendUint(dst, uint64(math.Round(val)), 10)
	}
	tenths := uint64(math.Round(val * 10))
	if tenths >= uint64(intThreshold)*10 {
		return strconv.AppendUint(dst, tenths/10, 10)
	}
	dst = strconv.AppendUint(dst, tenths/10, 10)
	return append(dst, '.', byte('0'+tenths%10))
}

func appendOneDecimal(dst []byte, val float64) []byte {
	tenths := uint64(math.Round(val * 10))
	dst = strconv.AppendUint(dst, tenths/10, 10)
	return append(dst, '.', byte('0'+tenths%10))
}
