// Package panel implements Murmur's tray-anchored Apple Control Center
// multi-tab detail popup panel built on Viva's [app.WindowPanel] mode.
//
// All methods on [Panel] are single-threaded and MUST be called exclusively on
// the Viva UI main thread. When the panel is closed, callers skip [Panel.Apply],
// [Panel.ApplyHistories], [Panel.ApplyProcesses], and window invalidation so
// the hidden popup incurs zero redraws and zero GPU submissions.
package panel

import (
	"strconv"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/chart"

	"murmur/internal/collector"
	"murmur/internal/i18n"
	"murmur/internal/model"
	"murmur/internal/platform"
	"murmur/internal/ui/theme"
)

const (
	uploadPrefix        = "↑ "
	downloadPrefix      = "↓ "
	maxDisplayedCores   = 32
	dashPlaceholder     = "—"
	detailScratchBuffer = 80
)

var allTabs = [...]Tab{TabAll, TabCPU, TabGPU, TabMem, TabNet, TabDisk}

// Tab selects the active view inside Murmur's detail panel segmented control.
type Tab uint8

const (
	// TabAll renders the Control Center overview across CPU, GPU, Memory, Network, and Disk.
	TabAll Tab = iota
	// TabCPU renders detailed CPU telemetry and the top 5 CPU processes.
	TabCPU
	// TabGPU renders live GPU utilization, 60-second history, multi-GPU selection, and VRAM details.
	TabGPU
	// TabMem renders detailed Memory telemetry and the top 5 resident-memory processes.
	TabMem
	// TabNet renders live Network rates, 60-second dual throughput history, and connection details.
	TabNet
	// TabDisk renders Disk capacity, 60-second dual Read/Write history, and storage details.
	TabDisk
)

// Valid reports whether t is one of Murmur's six supported panel tabs.
func (t Tab) Valid() bool {
	return t <= TabDisk
}

// String returns the concise Apple segmented-control label for t.
func (t Tab) String() string {
	switch t {
	case TabAll:
		return "All"
	case TabCPU:
		return "CPU"
	case TabGPU:
		return "GPU"
	case TabMem:
		return "Mem"
	case TabNet:
		return "Net"
	case TabDisk:
		return "Disk"
	default:
		return "All"
	}
}

// NeedsProcesses reports whether t displays demand-gated Top 5 process rows
// (true for [TabCPU], [TabMem], and [TabGPU] on platforms with user-mode GPU
// process memory attribution such as Windows; false for [TabAll], [TabNet],
// and [TabDisk]).
func (t Tab) NeedsProcesses() bool {
	return t == TabCPU || t == TabMem || (t == TabGPU && platform.SupportsGPUProcessMemory())
}

// HistoryViews bundles the UI-thread-owned rolling metric ring buffers
// displayed across all detail panel tabs. Nil fields are tolerated cleanly and
// render a flat zero baseline without allocating.
type HistoryViews struct {
	CPU       *collector.RingBuffer
	GPU       *collector.RingBuffer
	Memory    *collector.RingBuffer
	Download  *collector.RingBuffer
	Upload    *collector.RingBuffer
	DiskRead  *collector.RingBuffer
	DiskWrite *collector.RingBuffer
}

// noCopy prevents accidental value copies of [Panel] after initialization;
// go vet's copylocks analyzer flags copies statically.
type noCopy struct{}

func (*noCopy) Lock()   {}
func (*noCopy) Unlock() {}

// Actions groups UI-thread callbacks invoked by the panel's compact header
// action button, segmented tab switcher, and inline network/disk controls.
// Any nil callback is safely ignored.
type Actions struct {
	OnOpenSettings        func()
	OnClose               func()
	OnTabChange           func(Tab)
	OnSelectNIC           func(string)
	OnSelectNetUnit       func(model.NetUnit)
	OnSelectPrimaryVolume func(string)
	OnSelectGPU           func(string)
}

type chartRingSync struct {
	primary    *collector.RingBuffer
	primaryV   uint32
	secondary  *collector.RingBuffer
	secondaryV uint32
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
	s.primary = primary
	s.primaryV = pV
	s.secondary = secondary
	s.secondaryV = sV
	*chartVer++
	return true
}

type processRowCache struct {
	name       string
	valText    string
	barPercent float32
}

type volumeRowCache struct {
	mount       string
	label       string
	percentText string
	detailText  string
	usedPercent float32
	level       theme.LoadLevel
	isPrimary   bool
}

type gpuAdapterChoice struct {
	id   string
	name string
}

type gpuEngineCache struct {
	label   string
	pctText string
	percent float32
	color   ui.Color
}

// Panel holds the UI-thread-owned presentation state, cached theme, pre-bound
// area charts, active tab state, and demand-gated process rows for Murmur's
// tray detail popup.
//
// Construct a Panel via [New] and do not copy it by value.
type Panel struct {
	noCopy noCopy

	pal            theme.Palette
	theme          ui.Theme
	appIcon        gfx.Bitmap
	backdropActive bool
	backdropFn     func() app.BackdropStyle
	cat            *i18n.Catalog
	actions        Actions

	lastSnap    collector.Snapshot
	lastHistory HistoryViews

	open               bool
	activeTab          Tab
	tabStripFocused    bool
	hasFocusedTab      bool
	lastFocusedTab     Tab
	netUnitFocusIdx    int
	detailChartFocused bool

	zeroValues [collector.HistoryPoints]float32
	zeroSingle [1][]float32

	drawCPUChartFn         func(*ui.DrawContext)
	drawGPUChartFn         func(*ui.DrawContext)
	drawOverviewMemRingFn  func(*ui.DrawContext)
	drawOverviewDiskRingFn func(*ui.DrawContext)

	cpuChart   *chart.AreaChartView
	cpuSeries  [1]chart.Series
	cpuSync    chartRingSync
	cpuVersion uint32

	gpuChart   *chart.AreaChartView
	gpuSeries  [1]chart.Series
	gpuSync    chartRingSync
	gpuVersion uint32

	memChart   *chart.AreaChartView
	memSeries  [1]chart.Series
	memSync    chartRingSync
	memVersion uint32

	netChart   *chart.AreaChartView
	netSeries  [2]chart.Series
	netValues  [2][]float32
	netSync    chartRingSync
	netVersion uint32

	diskChart   *chart.AreaChartView
	diskSeries  [2]chart.Series
	diskValues  [2][]float32
	diskSync    chartRingSync
	diskVersion uint32

	// Cached header display string.
	uptimeText string

	// Cached CPU display state.
	cpuPercent      float32
	cpuPercentText  string
	cpuPercent1DP   string
	cpuCoresText    string
	cpuHeroColor    ui.Color
	cpuHeroColor1DP ui.Color
	cpuChartColor   ui.Color
	coreBars        [maxDisplayedCores]float32
	coreBarCount    int

	// Cached GPU display state.
	pinnedGPU           string
	selectedGPU         string
	gpuLabelFn          func(string) string
	gpuChoicesBuf       [collector.MaxGPUs + 2]string
	gpuChoiceCount      int
	gpuAdapters         [collector.MaxGPUs]gpuAdapterChoice
	gpuAdapterCount     int
	gpuAvailable        bool
	gpuHasDedicatedVRAM bool
	gpuHasShared        bool
	gpuPercent          float32
	gpuHeroColor        ui.Color
	gpuHeroColor1DP     ui.Color
	gpuChartColor       ui.Color
	gpuPercentText      string
	gpuPercent1DP       string
	gpuNameText         string
	gpuTypeText         string
	gpuCoresText        string
	gpuCoresShortText   string
	gpuEngines          [collector.MaxGPUEngines]gpuEngineCache
	gpuEngineCount      int
	gpuVRAMPercent      float32
	gpuVRAMLevel        theme.LoadLevel
	gpuVRAMBarColor     ui.Color
	gpuVRAMPercentText  string
	gpuVRAMBadgeText    string
	gpuVRAMText         string
	gpuSharedText       string

	// Cached Memory display state.
	memPercent      float32
	memLevel        theme.LoadLevel
	memHeroColor    ui.Color
	memHeroColor1DP ui.Color
	memAccentColor  ui.Color
	memPercentText  string
	memPercent1DP   string
	memOfText       string
	memMetaText     string
	memFreeSwapText string

	// Cached Network display state.
	netUnit               model.NetUnit
	pinnedNIC             string
	selectedNIC           string
	adapterLabelFn        func(string) string
	netAdapterChoicesBuf  [collector.MaxNetworkAdapters + 2]string
	netAdapterChoiceCount int
	netPinnedOffline      bool
	netOnline             bool
	hasNetStatus          bool
	lastNetOnline         bool
	lastNetIface          string
	netStatusText         string
	netUpText             string
	netDownText           string
	netIPText             string
	netIfaceText          string
	netIfaceRowText       string
	netTotalRecvText      string
	netTotalSentText      string

	// Cached Disk display state.
	diskPercent        float32
	diskLevel          theme.LoadLevel
	diskHeroColor      ui.Color
	diskPercentText    string
	diskFreeShortText  string
	diskUsedText       string
	diskFreeText       string
	diskReadText       string
	diskWriteText      string
	diskReadRateText   string
	diskWriteRateText  string
	diskPrimaryMount   string
	diskPinnedFallback bool
	diskVolumes        [collector.MaxDiskVolumes]volumeRowCache
	diskVolumeCount    int

	// Cached Battery display state (rendered on TabAll only when present).
	batteryPresent     bool
	batteryGreen       bool
	batteryDischarging bool
	batteryPercent     float32
	batteryLevel       theme.LoadLevel
	batteryHeroColor   ui.Color
	batteryStatusColor ui.Color
	batteryPercentText string
	batteryStatusText  string
	batteryMetaText    string

	// Demand-gated Top 5 process caches.
	hasProcesses     bool
	procUnavailable  bool
	procCPUReady     bool
	gpuProcSupported bool
	cpuProcs         [collector.MaxTopProcesses]processRowCache
	cpuProcCount     int
	memProcs         [collector.MaxTopProcesses]processRowCache
	memProcCount     int
	gpuProcs         [collector.MaxTopProcesses]processRowCache
	gpuProcCount     int
}

// New constructs a [Panel] initialized with Murmur's Apple Graphite Vibrancy
// theme, pre-bound 60-second area charts across CPU/Memory/Network/Disk, and
// zero-value safe fallback strings. The returned panel starts closed
// ([Panel.Open] == false) on [TabAll].
func New(actions Actions) *Panel {
	pal := theme.DarkPalette()
	p := &Panel{
		pal:             pal,
		theme:           theme.ThemeFor(pal),
		appIcon:         loadPanelIcon(),
		backdropActive:  true,
		cat:             i18n.EN,
		actions:         actions,
		activeTab:       TabAll,
		netUnitFocusIdx: -1,
		netUnit:         model.NetUnitBytes,
		cpuVersion:      1,
		gpuVersion:      1,
		memVersion:      1,
		netVersion:      1,
		diskVersion:     1,
	}
	p.backdropFn = p.windowBackdrop
	p.drawCPUChartFn = p.drawCPUChart
	p.drawGPUChartFn = p.drawGPUChart
	p.drawOverviewMemRingFn = p.drawOverviewMemRing
	p.drawOverviewDiskRingFn = p.drawOverviewDiskRing
	p.adapterLabelFn = p.formatAdapterChoice
	p.netAdapterChoicesBuf[0] = ""
	p.netAdapterChoiceCount = 1
	p.gpuLabelFn = p.formatGPUChoice
	p.gpuChoicesBuf[0] = ""
	p.gpuChoiceCount = 1

	cat := p.catalog()
	p.zeroSingle[0] = p.zeroValues[:]
	p.netValues[0] = p.zeroValues[:]
	p.netValues[1] = p.zeroValues[:]
	p.diskValues[0] = p.zeroValues[:]
	p.diskValues[1] = p.zeroValues[:]

	p.cpuSeries[0] = chart.Series{
		Key:   "cpu",
		Label: cat.MetricCPU,
		Color: p.pal.LoadNormal,
	}
	p.cpuChart = &chart.AreaChartView{
		Chart: chart.AreaChart{
			Series:      p.cpuSeries[:],
			Values:      p.zeroSingle[:],
			Curve:       chart.CurveMonotone,
			Fill:        chart.FillGradient,
			Grid:        chart.GridHorizontal,
			Legend:      chart.LegendNone,
			StrokeWidth: 1.75,
			XAxis:       chart.Axis{Hidden: true},
			YAxis: chart.Axis{
				Hidden: true,
				Fixed:  true,
				Min:    0,
				Max:    100,
				Ticks:  3,
				Format: formatChartPercent,
			},
			ValueFormat: formatChartPercent,
			HideTooltip: true,
			Label:       cat.ChartCPUHistory,
			Version:     p.cpuVersion,
		},
	}

	p.gpuSeries[0] = chart.Series{
		Key:   "gpu",
		Label: cat.MetricGPU,
		Color: p.pal.AccentGPU,
	}
	p.gpuChart = &chart.AreaChartView{
		Chart: chart.AreaChart{
			Series:      p.gpuSeries[:],
			Values:      p.zeroSingle[:],
			Curve:       chart.CurveMonotone,
			Fill:        chart.FillGradient,
			Grid:        chart.GridHorizontal,
			Legend:      chart.LegendNone,
			StrokeWidth: 1.75,
			XAxis:       chart.Axis{Hidden: true},
			YAxis: chart.Axis{
				Hidden: true,
				Fixed:  true,
				Min:    0,
				Max:    100,
				Ticks:  3,
				Format: formatChartPercent,
			},
			ValueFormat: formatChartPercent,
			HideTooltip: true,
			Label:       cat.ChartGPUHistory,
			Version:     p.gpuVersion,
		},
	}

	p.memSeries[0] = chart.Series{
		Key:   "mem",
		Label: cat.MetricMemory,
		Color: p.pal.AccentMemory,
	}
	p.memChart = &chart.AreaChartView{
		Chart: chart.AreaChart{
			Series:      p.memSeries[:],
			Values:      p.zeroSingle[:],
			Curve:       chart.CurveMonotone,
			Fill:        chart.FillGradient,
			Grid:        chart.GridHorizontal,
			Legend:      chart.LegendNone,
			StrokeWidth: 1.75,
			XAxis:       chart.Axis{Hidden: true},
			YAxis: chart.Axis{
				Hidden: true,
				Fixed:  true,
				Min:    0,
				Max:    100,
				Ticks:  3,
				Format: formatChartPercent,
			},
			ValueFormat: formatChartPercent,
			HideTooltip: true,
			Label:       cat.ChartMemoryHistory,
			Version:     p.memVersion,
		},
	}

	p.netSeries[0] = chart.Series{
		Key:   "download",
		Label: cat.SeriesDownload,
		Color: p.pal.AccentDownload,
	}
	p.netSeries[1] = chart.Series{
		Key:   "upload",
		Label: cat.SeriesUpload,
		Color: p.pal.AccentUpload,
	}
	p.netChart = &chart.AreaChartView{
		Chart: chart.AreaChart{
			Series:      p.netSeries[:],
			Values:      p.netValues[:],
			Curve:       chart.CurveMonotone,
			Fill:        chart.FillGradient,
			Grid:        chart.GridHorizontal,
			Legend:      chart.LegendNone,
			StrokeWidth: 1.75,
			XAxis:       chart.Axis{Hidden: true},
			YAxis: chart.Axis{
				Hidden: true,
				Ticks:  3,
				Format: formatChartRate,
			},
			ValueFormat: formatChartRate,
			HideTooltip: true,
			Label:       cat.ChartNetworkHistory,
			Version:     p.netVersion,
		},
	}

	p.diskSeries[0] = chart.Series{
		Key:   "read",
		Label: cat.SeriesRead,
		Color: p.pal.AccentDiskRead,
	}
	p.diskSeries[1] = chart.Series{
		Key:   "write",
		Label: cat.SeriesWrite,
		Color: p.pal.AccentDiskWrite,
	}
	p.diskChart = &chart.AreaChartView{
		Chart: chart.AreaChart{
			Series:      p.diskSeries[:],
			Values:      p.diskValues[:],
			Curve:       chart.CurveMonotone,
			Fill:        chart.FillGradient,
			Grid:        chart.GridHorizontal,
			Legend:      chart.LegendNone,
			StrokeWidth: 1.75,
			XAxis:       chart.Axis{Hidden: true},
			YAxis: chart.Axis{
				Hidden: true,
				Ticks:  3,
				Format: formatChartRate,
			},
			ValueFormat: formatChartRate,
			HideTooltip: true,
			Label:       cat.ChartDiskHistory,
			Version:     p.diskVersion,
		},
	}

	p.applySnapshot(&collector.Snapshot{}, HistoryViews{})
	return p
}

// Dark reports whether the details panel is currently using Murmur's dark
// appearance palette.
func (p *Panel) Dark() bool {
	return p.pal.IsDark
}

// SetDark switches the details panel between Murmur's dark and light palettes,
// rebuilding the cached Viva theme (preserving opaque fallback when the native
// backdrop is inactive) and recomputing cached telemetry/chart colors in 0
// allocations. It reports whether the appearance polarity changed.
func (p *Panel) SetDark(dark bool) bool {
	if p.pal.IsDark == dark {
		return false
	}
	p.pal = theme.PaletteFor(dark)
	p.theme = theme.ThemeFor(p.pal)
	if !p.backdropActive {
		p.theme.Background = p.pal.PanelBackgroundSolid
	}
	p.refreshPaletteColors()
	return true
}

func (p *Panel) refreshPaletteColors() {
	p.cpuHeroColor = p.pal.HeroColorForDisplayed(p.cpuPercent, 0)
	p.cpuHeroColor1DP = p.pal.HeroColorForDisplayed(p.cpuPercent, 1)
	p.cpuChartColor = p.pal.ColorForDisplayed(p.cpuPercent, 0)
	p.cpuSeries[0].Color = p.cpuChartColor

	if p.gpuAvailable {
		p.gpuHeroColor = p.pal.HeroColorForDisplayed(p.gpuPercent, 0)
		p.gpuHeroColor1DP = p.pal.HeroColorForDisplayed(p.gpuPercent, 1)
		p.gpuChartColor = p.pal.AccentColorForPercent(p.gpuPercent, p.pal.AccentGPU)
		for i := range p.gpuEngineCount {
			p.gpuEngines[i].color = p.pal.AccentColorForPercent(p.gpuEngines[i].percent, p.pal.AccentGPU)
		}
		if p.gpuHasDedicatedVRAM {
			p.gpuVRAMBarColor = p.pal.VRAMBarColor(p.gpuVRAMLevel)
		} else {
			p.gpuVRAMBarColor = p.pal.AccentVRAM
		}
	} else {
		p.gpuHeroColor = p.pal.TextMuted
		p.gpuHeroColor1DP = p.pal.TextMuted
		p.gpuChartColor = p.pal.AccentGPU
		p.gpuVRAMBarColor = p.pal.AccentVRAM
	}
	p.gpuSeries[0].Color = p.gpuChartColor

	p.memHeroColor = p.pal.HeroColorForDisplayed(p.memPercent, 0)
	p.memHeroColor1DP = p.pal.HeroColorForDisplayed(p.memPercent, 1)
	p.memAccentColor = p.pal.AccentColorForPercent(p.memPercent, p.pal.AccentMemory)
	p.memSeries[0].Color = p.memAccentColor

	p.netSeries[0].Color = p.pal.AccentDownload
	p.netSeries[1].Color = p.pal.AccentUpload

	p.diskHeroColor = p.pal.HeroColorForDisplayed(p.diskPercent, 0)
	p.diskSeries[0].Color = p.pal.AccentDiskRead
	p.diskSeries[1].Color = p.pal.AccentDiskWrite

	p.syncBatteryColors()
}

func (p *Panel) syncBatteryColors() {
	if !p.batteryPresent {
		p.batteryHeroColor = p.pal.TextPrimary
		p.batteryStatusColor = p.pal.TextSecondary
		return
	}
	p.batteryHeroColor = p.pal.HeroColorForLevel(p.batteryLevel)
	switch {
	case p.batteryGreen:
		p.batteryStatusColor = p.pal.AccentMemory
	case p.batteryDischarging:
		switch p.batteryLevel {
		case theme.LoadCritical:
			p.batteryStatusColor = p.pal.LoadCritical
		case theme.LoadWarning:
			p.batteryStatusColor = p.pal.LoadWarning
		default:
			p.batteryStatusColor = p.pal.TextSecondary
		}
	default:
		p.batteryStatusColor = p.pal.TextSecondary
	}
}

func (p *Panel) windowBackdrop() app.BackdropStyle {
	return app.BackdropStyle{
		Kind: app.BackdropAcrylic,
		Dark: p.pal.IsDark,
	}
}

// Catalog returns the active localization catalog, defaulting to [i18n.EN].
func (p *Panel) Catalog() *i18n.Catalog {
	return p.catalog()
}

// SetCatalog updates the active localization catalog for the details panel and
// refreshes all cached localized labels and chart metadata immediately. A nil
// cat falls back to [i18n.EN].
func (p *Panel) SetCatalog(cat *i18n.Catalog) {
	if cat == nil {
		cat = i18n.EN
	}
	if p.catalog() == cat {
		return
	}
	p.cat = cat
	p.cpuSeries[0].Label = cat.MetricCPU
	p.cpuChart.Chart.Label = cat.ChartCPUHistory
	p.gpuSeries[0].Label = cat.MetricGPU
	p.gpuChart.Chart.Label = cat.ChartGPUHistory
	p.memSeries[0].Label = cat.MetricMemory
	p.memChart.Chart.Label = cat.ChartMemoryHistory
	p.netSeries[0].Label = cat.SeriesDownload
	p.netSeries[1].Label = cat.SeriesUpload
	p.netChart.Chart.Label = cat.ChartNetworkHistory
	p.diskSeries[0].Label = cat.SeriesRead
	p.diskSeries[1].Label = cat.SeriesWrite
	p.diskChart.Chart.Label = cat.ChartDiskHistory
	p.hasNetStatus = false
	p.applySnapshot(&p.lastSnap, p.lastHistory)
}

func (p *Panel) catalog() *i18n.Catalog {
	if p.cat == nil {
		return i18n.EN
	}
	return p.cat
}

func (p *Panel) tabLabel(t Tab) string {
	cat := p.catalog()
	switch t {
	case TabAll:
		return cat.TabAll
	case TabCPU:
		return cat.TabCPU
	case TabGPU:
		return cat.TabGPU
	case TabMem:
		return cat.TabMem
	case TabNet:
		return cat.TabNet
	case TabDisk:
		return cat.TabDisk
	default:
		return cat.TabAll
	}
}

// Open reports whether the panel popup window is currently open and visible.
func (p *Panel) Open() bool {
	return p.open
}

// SetOpen updates the panel's visibility state on the UI main thread.
func (p *Panel) SetOpen(open bool) {
	p.open = open
}

// NetUnit returns the active network throughput display unit, defaulting to
// [model.NetUnitBytes].
func (p *Panel) NetUnit() model.NetUnit {
	return p.effectiveNetUnit()
}

// SetNetUnit switches the network throughput display unit ([model.NetUnitBytes]
// or [model.NetUnitBits]) across the Overview and Net tabs and refreshes cached
// rate strings immediately. An invalid unit falls back to [model.NetUnitBytes].
func (p *Panel) SetNetUnit(unit model.NetUnit) {
	if !unit.Valid() {
		unit = model.NetUnitBytes
	}
	if p.effectiveNetUnit() == unit {
		return
	}
	p.netUnit = unit
	if unit == model.NetUnitBits {
		p.netChart.Chart.YAxis.Format = formatChartRateBits
		p.netChart.Chart.ValueFormat = formatChartRateBits
	} else {
		p.netChart.Chart.YAxis.Format = formatChartRate
		p.netChart.Chart.ValueFormat = formatChartRate
	}
	p.applySnapshot(&p.lastSnap, p.lastHistory)
}

func (p *Panel) effectiveNetUnit() model.NetUnit {
	if p.netUnit.Valid() {
		return p.netUnit
	}
	return model.NetUnitBytes
}

// PinnedNIC returns the currently pinned network adapter name ("" = Auto).
func (p *Panel) PinnedNIC() string {
	return p.pinnedNIC
}

// SetPinnedNIC synchronizes the pinned network adapter selection reflected by
// the Net tab's inline adapter selector without invoking [Actions.OnSelectNIC].
func (p *Panel) SetPinnedNIC(name string) {
	if p.pinnedNIC == name && p.selectedNIC == name {
		return
	}
	p.pinnedNIC = name
	p.selectedNIC = name
	p.syncAdapterChoices(p.lastSnap.Network.Adapters())
}

func (p *Panel) formatAdapterChoice(name string) string {
	if name == "" {
		return p.catalog().SelectionAuto
	}
	return name
}

func (p *Panel) selectNICFromUI(name string) {
	if p.pinnedNIC == name {
		p.selectedNIC = name
		return
	}
	p.pinnedNIC = name
	p.selectedNIC = name
	p.syncAdapterChoices(p.lastSnap.Network.Adapters())
	if p.actions.OnSelectNIC != nil {
		p.actions.OnSelectNIC(name)
	}
}

func (p *Panel) selectNetUnitFromUI(unit model.NetUnit) {
	if !unit.Valid() || p.effectiveNetUnit() == unit {
		return
	}
	p.SetNetUnit(unit)
	if p.actions.OnSelectNetUnit != nil {
		p.actions.OnSelectNetUnit(unit)
	}
}

func (p *Panel) selectPrimaryVolumeFromUI(mount string) {
	if mount == "" {
		return
	}
	if p.actions.OnSelectPrimaryVolume != nil {
		p.actions.OnSelectPrimaryVolume(mount)
	}
}

// PinnedGPU returns the currently pinned GPU adapter identifier ("" = Auto).
func (p *Panel) PinnedGPU() string {
	return p.pinnedGPU
}

// SetPinnedGPU synchronizes the pinned GPU adapter selection reflected by the
// GPU tab's inline selector without invoking [Actions.OnSelectGPU].
func (p *Panel) SetPinnedGPU(id string) {
	if p.pinnedGPU == id && p.selectedGPU == id {
		return
	}
	p.pinnedGPU = id
	p.selectedGPU = id
	p.syncGPUChoices(p.lastSnap.GPU.ActiveAdapters())
}

func (p *Panel) formatGPUChoice(id string) string {
	if id == "" {
		return p.catalog().GPUAuto
	}
	for i := range p.gpuAdapterCount {
		if p.gpuAdapters[i].id == id && p.gpuAdapters[i].name != "" {
			return p.gpuAdapters[i].name
		}
	}
	return id
}

func (p *Panel) selectGPUFromUI(id string) {
	if p.pinnedGPU == id {
		p.selectedGPU = id
		return
	}
	p.pinnedGPU = id
	p.selectedGPU = id
	p.syncGPUChoices(p.lastSnap.GPU.ActiveAdapters())
	if p.actions.OnSelectGPU != nil {
		p.actions.OnSelectGPU(id)
	}
}

func (p *Panel) syncGPUChoices(adapters []collector.GPUAdapterMetrics) {
	n := min(len(adapters), len(p.gpuAdapters))
	if n < p.gpuAdapterCount {
		clear(p.gpuAdapters[n:p.gpuAdapterCount])
	}
	p.gpuAdapterCount = n

	count := 1
	p.gpuChoicesBuf[0] = ""
	pinnedFound := p.pinnedGPU == ""
	for i := range n {
		a := adapters[i]
		p.gpuAdapters[i] = gpuAdapterChoice{id: a.ID, name: a.Name}
		if a.ID == "" || count >= len(p.gpuChoicesBuf)-1 {
			continue
		}
		p.gpuChoicesBuf[count] = a.ID
		if a.ID == p.pinnedGPU {
			pinnedFound = true
		}
		count++
	}
	if !pinnedFound && count < len(p.gpuChoicesBuf) {
		p.gpuChoicesBuf[count] = p.pinnedGPU
		count++
	}
	if count < p.gpuChoiceCount {
		clear(p.gpuChoicesBuf[count:p.gpuChoiceCount])
	}
	p.gpuChoiceCount = count
}

func (p *Panel) syncAdapterChoices(adapters []string) {
	count := 1
	p.netAdapterChoicesBuf[0] = ""
	pinnedFound := p.pinnedNIC == ""
	for _, a := range adapters {
		if a == "" || count >= len(p.netAdapterChoicesBuf)-1 {
			continue
		}
		p.netAdapterChoicesBuf[count] = a
		if a == p.pinnedNIC {
			pinnedFound = true
		}
		count++
	}
	if !pinnedFound && count < len(p.netAdapterChoicesBuf) {
		p.netAdapterChoicesBuf[count] = p.pinnedNIC
		count++
	}
	if count < p.netAdapterChoiceCount {
		clear(p.netAdapterChoicesBuf[count:p.netAdapterChoiceCount])
	}
	p.netAdapterChoiceCount = count
}

// Tab returns the currently active detail panel tab.
func (p *Panel) Tab() Tab {
	return p.activeTab
}

// SetTab switches the active panel tab and invokes [Actions.OnTabChange] when
// the tab changes. Out-of-range tab values are ignored and return false.
func (p *Panel) SetTab(tab Tab) bool {
	if !tab.Valid() || p.activeTab == tab {
		return false
	}
	p.activeTab = tab
	if p.actions.OnTabChange != nil {
		p.actions.OnTabChange(tab)
	}
	return true
}

func (p *Panel) stepTab(delta int) {
	n := len(allTabs)
	next := Tab((int(p.activeTab) + delta + n) % n)
	p.SetTab(next)
}

// Apply updates the panel from snap and cpuHistory when open. It delegates to
// [Panel.ApplyHistories] with HistoryViews{CPU: cpuHistory}.
func (p *Panel) Apply(snap *collector.Snapshot, cpuHistory *collector.RingBuffer) bool {
	return p.ApplyHistories(snap, HistoryViews{CPU: cpuHistory})
}

// ApplyHistories updates the panel's cached display strings, severity colors,
// per-core load values, and all multi-tab chart bindings from snap and history,
// returning true when the snapshot was applied.
//
// ApplyHistories MUST be called only on the Viva UI main thread. When the panel
// is closed ([Panel.Open] == false) or snap is nil, it returns false
// immediately with zero work and zero allocations.
func (p *Panel) ApplyHistories(snap *collector.Snapshot, history HistoryViews) bool {
	if !p.open || snap == nil {
		return false
	}
	p.applySnapshot(snap, history)
	return true
}

// ClearProcesses resets cached Top 5 process rows and status flags so closing
// the panel or leaving process tabs never flashes stale rows upon reopening.
func (p *Panel) ClearProcesses() {
	p.hasProcesses = false
	p.procUnavailable = false
	p.procCPUReady = false
	p.gpuProcSupported = false
	p.cpuProcCount = 0
	p.memProcCount = 0
	p.gpuProcCount = 0
	clear(p.cpuProcs[:])
	clear(p.memProcs[:])
	clear(p.gpuProcs[:])
}

// ApplyProcesses updates the cached Top 5 CPU, Memory, and GPU VRAM process
// rows from ps without allocating on unchanged ticks. It returns true ONLY when
// the visible state for the currently active tab changed (skipping redundant
// GPU repaints when closed, on non-process tabs, or when rows are unchanged).
func (p *Panel) ApplyProcesses(ps *collector.ProcessSnapshot) bool {
	if !p.open || ps == nil {
		return false
	}

	cpuChanged := !p.hasProcesses || p.procUnavailable != ps.Unavailable || p.procCPUReady != ps.CPUReady
	memChanged := !p.hasProcesses || p.procUnavailable != ps.Unavailable
	gpuChanged := !p.hasProcesses || p.procUnavailable != ps.Unavailable || p.gpuProcSupported != ps.GPUSupported

	p.hasProcesses = true
	p.procUnavailable = ps.Unavailable
	p.procCPUReady = ps.CPUReady
	p.gpuProcSupported = ps.GPUSupported

	if ps.Unavailable {
		if p.cpuProcCount != 0 {
			p.cpuProcCount = 0
			clear(p.cpuProcs[:])
			cpuChanged = true
		}
		if p.memProcCount != 0 {
			p.memProcCount = 0
			clear(p.memProcs[:])
			memChanged = true
		}
		if p.gpuProcCount != 0 {
			p.gpuProcCount = 0
			clear(p.gpuProcs[:])
			gpuChanged = true
		}
		return p.activeTabChanged(cpuChanged, memChanged, gpuChanged)
	}

	var scratch theme.Scratch

	if ps.CPUReady {
		cpuSlice := ps.TopCPUSlice()
		if p.cpuProcCount != len(cpuSlice) {
			if len(cpuSlice) < p.cpuProcCount {
				clear(p.cpuProcs[len(cpuSlice):p.cpuProcCount])
			}
			p.cpuProcCount = len(cpuSlice)
			cpuChanged = true
		}
		var maxCPU float32
		for _, e := range cpuSlice {
			if e.CPUPercent > maxCPU {
				maxCPU = e.CPUPercent
			}
		}
		cpuScale := max(maxCPU, 25)
		for i, e := range cpuSlice {
			nextVal := theme.StringIfChanged(p.cpuProcs[i].valText, scratch.Percent(e.CPUPercent, 1))
			nextBar := computeBarPercent(e.CPUPercent, cpuScale)
			if p.cpuProcs[i].name != e.Name || p.cpuProcs[i].valText != nextVal || p.cpuProcs[i].barPercent != nextBar {
				p.cpuProcs[i].name = e.Name
				p.cpuProcs[i].valText = nextVal
				p.cpuProcs[i].barPercent = nextBar
				cpuChanged = true
			}
		}
	} else if p.cpuProcCount != 0 {
		p.cpuProcCount = 0
		clear(p.cpuProcs[:])
		cpuChanged = true
	}

	memSlice := ps.TopMemSlice()
	if p.memProcCount != len(memSlice) {
		if len(memSlice) < p.memProcCount {
			clear(p.memProcs[len(memSlice):p.memProcCount])
		}
		p.memProcCount = len(memSlice)
		memChanged = true
	}
	var maxMem uint64
	for _, e := range memSlice {
		if e.MemBytes > maxMem {
			maxMem = e.MemBytes
		}
	}
	for i, e := range memSlice {
		nextVal := theme.StringIfChanged(p.memProcs[i].valText, scratch.Bytes(e.MemBytes))
		var nextBar float32
		if maxMem > 0 {
			nextBar = computeBarPercent(float32(e.MemBytes), float32(maxMem))
		}
		if p.memProcs[i].name != e.Name || p.memProcs[i].valText != nextVal || p.memProcs[i].barPercent != nextBar {
			p.memProcs[i].name = e.Name
			p.memProcs[i].valText = nextVal
			p.memProcs[i].barPercent = nextBar
			memChanged = true
		}
	}

	gpuSlice := ps.TopGPUSlice()
	if p.gpuProcCount != len(gpuSlice) {
		if len(gpuSlice) < p.gpuProcCount {
			clear(p.gpuProcs[len(gpuSlice):p.gpuProcCount])
		}
		p.gpuProcCount = len(gpuSlice)
		gpuChanged = true
	}
	var maxVRAM uint64
	for _, e := range gpuSlice {
		if e.VRAMBytes > maxVRAM {
			maxVRAM = e.VRAMBytes
		}
	}
	for i, e := range gpuSlice {
		nextVal := theme.StringIfChanged(p.gpuProcs[i].valText, scratch.Bytes(e.VRAMBytes))
		var nextBar float32
		if maxVRAM > 0 {
			nextBar = computeBarPercent(float32(e.VRAMBytes), float32(maxVRAM))
		}
		if p.gpuProcs[i].name != e.Name || p.gpuProcs[i].valText != nextVal || p.gpuProcs[i].barPercent != nextBar {
			p.gpuProcs[i].name = e.Name
			p.gpuProcs[i].valText = nextVal
			p.gpuProcs[i].barPercent = nextBar
			gpuChanged = true
		}
	}

	return p.activeTabChanged(cpuChanged, memChanged, gpuChanged)
}

func (p *Panel) activeTabChanged(cpuChanged, memChanged, gpuChanged bool) bool {
	switch p.activeTab {
	case TabCPU:
		return cpuChanged
	case TabMem:
		return memChanged
	case TabGPU:
		return gpuChanged
	default:
		return false
	}
}

func computeBarPercent(val, scale float32) float32 {
	if val <= 0 || scale <= 0 {
		return 0
	}
	pct := (val / scale) * 100
	if pct < 3 {
		return 3
	}
	if pct > 100 {
		return 100
	}
	return pct
}

func (p *Panel) applySnapshot(snap *collector.Snapshot, history HistoryViews) {
	p.lastSnap = *snap
	p.lastHistory = history

	cat := p.catalog()
	var scratch theme.Scratch
	var detailBuf [detailScratchBuffer]byte

	// Header uptime ("Up 3d 04h 12m" / "运行 3d 04h 12m").
	buf := append(detailBuf[:0], cat.UptimePrefix...)
	buf = theme.AppendUptime(buf, snap.Uptime)
	p.uptimeText = theme.StringIfChanged(p.uptimeText, buf)

	// CPU aggregate, hero colors, per-core bars & 60s chart binding.
	p.cpuPercent = collector.ClampPercent(snap.CPU.TotalPercent)
	p.cpuHeroColor = p.pal.HeroColorForDisplayed(p.cpuPercent, 0)
	p.cpuHeroColor1DP = p.pal.HeroColorForDisplayed(p.cpuPercent, 1)
	p.cpuChartColor = p.pal.ColorForDisplayed(p.cpuPercent, 0)
	p.cpuPercentText = theme.StringIfChanged(p.cpuPercentText, scratch.Percent(p.cpuPercent, 0))
	p.cpuPercent1DP = theme.StringIfChanged(p.cpuPercent1DP, scratch.Percent(p.cpuPercent, 1))

	logicalCores := snap.CPU.LogicalCoreCount
	if logicalCores == 0 {
		logicalCores = snap.CPU.CoreCount
	}
	if logicalCores > 0 {
		buf = strconv.AppendUint(detailBuf[:0], uint64(logicalCores), 10)
		if logicalCores == 1 {
			buf = append(buf, cat.UnitCoreSuffix...)
		} else {
			buf = append(buf, cat.UnitCoresSuffix...)
		}
		p.cpuCoresText = theme.StringIfChanged(p.cpuCoresText, buf)
	} else {
		p.cpuCoresText = ""
	}

	p.coreBarCount = aggregateCoreBars(&p.coreBars, snap.CPU.Cores())

	if history.CPU != nil {
		p.cpuChart.Chart.Values = history.CPU.Series()
	} else {
		p.cpuChart.Chart.Values = p.zeroSingle[:]
	}
	p.cpuSync.sync(history.CPU, nil, &p.cpuVersion)
	p.cpuChart.Chart.Version = p.cpuVersion
	p.cpuSeries[0].Color = p.cpuChartColor

	// GPU utilization, multi-GPU selector choices, VRAM & 60s chart binding.
	p.syncGPUChoices(snap.GPU.ActiveAdapters())
	p.selectedGPU = p.pinnedGPU
	if activeGPU, ok := snap.GPU.Active(); ok {
		p.gpuAvailable = true
		p.gpuPercent = collector.ClampPercent(activeGPU.UtilPercent)
		p.gpuHeroColor = p.pal.HeroColorForDisplayed(p.gpuPercent, 0)
		p.gpuHeroColor1DP = p.pal.HeroColorForDisplayed(p.gpuPercent, 1)
		p.gpuChartColor = p.pal.AccentColorForPercent(p.gpuPercent, p.pal.AccentGPU)
		p.gpuPercentText = theme.StringIfChanged(p.gpuPercentText, scratch.Percent(p.gpuPercent, 0))
		p.gpuPercent1DP = theme.StringIfChanged(p.gpuPercent1DP, scratch.Percent(p.gpuPercent, 1))
		p.gpuNameText = activeGPU.Name
		if p.gpuNameText == "" {
			p.gpuNameText = activeGPU.ID
		}

		p.gpuHasDedicatedVRAM = activeGPU.VRAMTotalBytes > 0
		switch {
		case activeGPU.IsDiscrete:
			p.gpuTypeText = cat.GPUDiscrete
		case p.gpuHasDedicatedVRAM:
			p.gpuTypeText = cat.GPUIntegrated
		default:
			p.gpuTypeText = cat.GPUUnifiedMemory
		}

		if activeGPU.CoreCount > 0 {
			buf = strconv.AppendUint(detailBuf[:0], uint64(activeGPU.CoreCount), 10)
			if activeGPU.CoreCount == 1 {
				buf = append(buf, cat.UnitCoreSuffix...)
			} else {
				buf = append(buf, cat.UnitCoresSuffix...)
			}
			p.gpuCoresText = theme.StringIfChanged(p.gpuCoresText, buf)

			buf = strconv.AppendUint(detailBuf[:0], uint64(activeGPU.CoreCount), 10)
			buf = append(buf, cat.WidgetCoreUnit...)
			p.gpuCoresShortText = theme.StringIfChanged(p.gpuCoresShortText, buf)
		} else {
			p.gpuCoresText = ""
			p.gpuCoresShortText = ""
		}

		engCount := 0
		for _, eng := range activeGPU.ActiveEngines() {
			lbl := gpuEngineLabel(cat, eng.Kind)
			if lbl == "" || engCount >= len(p.gpuEngines) {
				continue
			}
			pct := collector.ClampPercent(eng.UtilPercent)
			slot := &p.gpuEngines[engCount]
			slot.label = lbl
			slot.percent = pct
			slot.pctText = theme.StringIfChanged(slot.pctText, scratch.Percent(pct, 0))
			slot.color = p.pal.AccentColorForPercent(pct, p.pal.AccentGPU)
			engCount++
		}
		if engCount < p.gpuEngineCount {
			clear(p.gpuEngines[engCount:p.gpuEngineCount])
		}
		p.gpuEngineCount = engCount

		if p.gpuHasDedicatedVRAM {
			vramPct := collector.ClampPercent(float32((float64(activeGPU.VRAMUsedBytes) * 100.0) / float64(activeGPU.VRAMTotalBytes)))
			p.gpuVRAMPercent = vramPct
			p.gpuVRAMLevel = theme.LevelForDisplayed(vramPct, 0)
			p.gpuVRAMBarColor = p.pal.VRAMBarColor(p.gpuVRAMLevel)
			p.gpuVRAMPercentText = theme.StringIfChanged(p.gpuVRAMPercentText, scratch.Percent(vramPct, 0))
			buf = append(detailBuf[:0], cat.VRAMShortLabel...)
			buf = append(buf, ' ')
			buf = theme.AppendPercent(buf, vramPct, 0)
			p.gpuVRAMBadgeText = theme.StringIfChanged(p.gpuVRAMBadgeText, buf)
			p.gpuVRAMText = theme.StringIfChanged(p.gpuVRAMText, scratch.ByteRatio(activeGPU.VRAMUsedBytes, activeGPU.VRAMTotalBytes))
		} else {
			p.gpuVRAMPercent = 0
			p.gpuVRAMLevel = theme.LoadNormal
			p.gpuVRAMBarColor = p.pal.AccentVRAM
			p.gpuVRAMPercentText = ""
			p.gpuVRAMBadgeText = ""
			if activeGPU.VRAMUsedBytes > 0 {
				p.gpuVRAMText = theme.StringIfChanged(p.gpuVRAMText, scratch.Bytes(activeGPU.VRAMUsedBytes))
			} else {
				p.gpuVRAMText = dashPlaceholder
			}
		}

		p.gpuHasShared = activeGPU.SharedUsedBytes > 0
		if p.gpuHasShared {
			p.gpuSharedText = theme.StringIfChanged(p.gpuSharedText, scratch.Bytes(activeGPU.SharedUsedBytes))
		} else {
			p.gpuSharedText = dashPlaceholder
		}
	} else {
		p.gpuAvailable = false
		p.gpuHasDedicatedVRAM = false
		p.gpuHasShared = false
		p.gpuPercent = 0
		p.gpuHeroColor = p.pal.TextMuted
		p.gpuHeroColor1DP = p.pal.TextMuted
		p.gpuChartColor = p.pal.AccentGPU
		p.gpuPercentText = dashPlaceholder
		p.gpuPercent1DP = dashPlaceholder
		p.gpuNameText = cat.GPUUnavailable
		p.gpuTypeText = ""
		p.gpuCoresText = ""
		p.gpuCoresShortText = ""
		if p.gpuEngineCount > 0 {
			clear(p.gpuEngines[:p.gpuEngineCount])
			p.gpuEngineCount = 0
		}
		p.gpuVRAMPercent = 0
		p.gpuVRAMLevel = theme.LoadNormal
		p.gpuVRAMBarColor = p.pal.AccentVRAM
		p.gpuVRAMPercentText = ""
		p.gpuVRAMBadgeText = ""
		p.gpuVRAMText = dashPlaceholder
		p.gpuSharedText = dashPlaceholder
	}

	if history.GPU != nil {
		p.gpuChart.Chart.Values = history.GPU.Series()
	} else {
		p.gpuChart.Chart.Values = p.zeroSingle[:]
	}
	p.gpuSync.sync(history.GPU, nil, &p.gpuVersion)
	p.gpuChart.Chart.Version = p.gpuVersion
	p.gpuSeries[0].Color = p.gpuChartColor

	// Memory & Swap + 60s Memory chart binding.
	p.memPercent = collector.ClampPercent(snap.Memory.UsedPercent)
	p.memLevel = theme.LevelForDisplayed(p.memPercent, 0)
	p.memHeroColor = p.pal.HeroColorForDisplayed(p.memPercent, 0)
	p.memHeroColor1DP = p.pal.HeroColorForDisplayed(p.memPercent, 1)
	p.memAccentColor = p.pal.AccentColorForPercent(p.memPercent, p.pal.AccentMemory)
	p.memPercentText = theme.StringIfChanged(p.memPercentText, scratch.Percent(p.memPercent, 0))
	p.memPercent1DP = theme.StringIfChanged(p.memPercent1DP, scratch.Percent(p.memPercent, 1))

	p.memOfText = theme.StringIfChanged(p.memOfText, scratch.ByteRatio(snap.Memory.UsedBytes, snap.Memory.TotalBytes))

	buf = theme.AppendByteRatio(detailBuf[:0], snap.Memory.UsedBytes, snap.Memory.TotalBytes)
	buf = append(buf, " · "...)
	buf = append(buf, cat.SwapPrefix...)
	buf = theme.AppendPercent(buf, snap.Memory.SwapPercent, 0)
	p.memMetaText = theme.StringIfChanged(p.memMetaText, buf)

	buf = theme.AppendBytes(detailBuf[:0], snap.Memory.AvailableBytes)
	buf = append(buf, cat.FreeSuffix...)
	buf = append(buf, " · "...)
	buf = append(buf, cat.SwapPrefix...)
	buf = theme.AppendPercent(buf, snap.Memory.SwapPercent, 0)
	p.memFreeSwapText = theme.StringIfChanged(p.memFreeSwapText, buf)

	if history.Memory != nil {
		p.memChart.Chart.Values = history.Memory.Series()
	} else {
		p.memChart.Chart.Values = p.zeroSingle[:]
	}
	p.memSync.sync(history.Memory, nil, &p.memVersion)
	p.memChart.Chart.Version = p.memVersion
	p.memSeries[0].Color = p.memAccentColor

	// Network throughput, active LAN IP, interface, totals & 60s dual chart.
	netUnit := p.effectiveNetUnit()
	buf = append(detailBuf[:0], uploadPrefix...)
	buf = theme.AppendRateWithUnit(buf, snap.Network.UploadBytesPerSec, netUnit)
	p.netUpText = theme.StringIfChanged(p.netUpText, buf)

	buf = append(detailBuf[:0], downloadPrefix...)
	buf = theme.AppendRateWithUnit(buf, snap.Network.DownloadBytesPerSec, netUnit)
	p.netDownText = theme.StringIfChanged(p.netDownText, buf)

	p.netPinnedOffline = snap.Network.PinnedOffline
	p.syncAdapterChoices(snap.Network.Adapters())
	p.selectedNIC = p.pinnedNIC

	p.netOnline = snap.Network.LocalIP.IsValid()
	if p.netOnline {
		p.netIPText = theme.StringIfChanged(p.netIPText, snap.Network.LocalIP.AppendTo(detailBuf[:0]))
	} else {
		p.netIPText = cat.Offline
	}
	p.netIfaceText = snap.Network.InterfaceName
	if p.netIfaceText != "" {
		p.netIfaceRowText = p.netIfaceText
	} else {
		p.netIfaceRowText = dashPlaceholder
	}

	if !p.hasNetStatus || p.lastNetOnline != p.netOnline || p.lastNetIface != p.netIfaceText {
		p.hasNetStatus = true
		p.lastNetOnline = p.netOnline
		p.lastNetIface = p.netIfaceText
		if p.netOnline {
			if p.netIfaceText != "" {
				p.netStatusText = p.netIfaceText + " · " + cat.Online
			} else {
				p.netStatusText = cat.Online
			}
		} else {
			p.netStatusText = cat.Offline
		}
	}

	p.netTotalRecvText = theme.StringIfChanged(p.netTotalRecvText, scratch.Bytes(snap.Network.TotalRecvBytes))
	p.netTotalSentText = theme.StringIfChanged(p.netTotalSentText, scratch.Bytes(snap.Network.TotalSentBytes))

	if history.Download != nil {
		p.netValues[0] = history.Download.Values()
	} else {
		p.netValues[0] = p.zeroValues[:]
	}
	if history.Upload != nil {
		p.netValues[1] = history.Upload.Values()
	} else {
		p.netValues[1] = p.zeroValues[:]
	}
	p.netSync.sync(history.Download, history.Upload, &p.netVersion)
	p.netChart.Chart.Version = p.netVersion

	// Primary Disk capacity, R/W throughput & 60s dual Read/Write chart.
	p.diskPercent = collector.ClampPercent(snap.Disk.UsedPercent)
	p.diskLevel = theme.LevelForDisplayed(p.diskPercent, 0)
	p.diskHeroColor = p.pal.HeroColorForDisplayed(p.diskPercent, 0)
	p.diskPercentText = theme.StringIfChanged(p.diskPercentText, scratch.Percent(p.diskPercent, 0))

	p.diskUsedText = theme.StringIfChanged(p.diskUsedText, scratch.Bytes(snap.Disk.UsedBytes))
	p.diskFreeText = theme.StringIfChanged(p.diskFreeText, scratch.Bytes(snap.Disk.FreeBytes))

	buf = theme.AppendBytes(detailBuf[:0], snap.Disk.FreeBytes)
	buf = append(buf, cat.FreeSuffix...)
	p.diskFreeShortText = theme.StringIfChanged(p.diskFreeShortText, buf)

	p.diskReadRateText = theme.StringIfChanged(p.diskReadRateText, scratch.Rate(snap.Disk.ReadBytesPerSec))
	p.diskWriteRateText = theme.StringIfChanged(p.diskWriteRateText, scratch.Rate(snap.Disk.WriteBytesPerSec))

	buf = append(detailBuf[:0], cat.DiskReadPrefix...)
	buf = theme.AppendRate(buf, snap.Disk.ReadBytesPerSec)
	p.diskReadText = theme.StringIfChanged(p.diskReadText, buf)

	buf = append(detailBuf[:0], cat.DiskWritePrefix...)
	buf = theme.AppendRate(buf, snap.Disk.WriteBytesPerSec)
	p.diskWriteText = theme.StringIfChanged(p.diskWriteText, buf)

	if history.DiskRead != nil {
		p.diskValues[0] = history.DiskRead.Values()
	} else {
		p.diskValues[0] = p.zeroValues[:]
	}
	if history.DiskWrite != nil {
		p.diskValues[1] = history.DiskWrite.Values()
	} else {
		p.diskValues[1] = p.zeroValues[:]
	}
	p.diskSync.sync(history.DiskRead, history.DiskWrite, &p.diskVersion)
	p.diskChart.Chart.Version = p.diskVersion

	// Multi-volume local disk list (up to collector.MaxDiskVolumes, 0 allocs).
	p.diskPrimaryMount = snap.Disk.PrimaryMount
	p.diskPinnedFallback = snap.Disk.PinnedFallback
	vols := snap.Disk.ActiveVolumes()
	if len(vols) < p.diskVolumeCount {
		clear(p.diskVolumes[len(vols):p.diskVolumeCount])
	}
	p.diskVolumeCount = len(vols)
	for i, v := range vols {
		row := &p.diskVolumes[i]
		row.mount = v.Mount
		row.label = v.Label
		row.usedPercent = collector.ClampPercent(v.UsedPercent)
		row.level = theme.LevelForDisplayed(row.usedPercent, 0)
		row.percentText = theme.StringIfChanged(row.percentText, scratch.Percent(row.usedPercent, 0))
		row.detailText = theme.StringIfChanged(row.detailText, scratch.ByteRatio(v.UsedBytes, v.TotalBytes))
		row.isPrimary = uint8(i) == snap.Disk.PrimaryIndex
	}

	// Adaptive Battery overview strip (0 allocs/op in steady state).
	p.batteryPresent = snap.Battery.Present
	if snap.Battery.Present {
		b := snap.Battery
		p.batteryPercent = collector.ClampPercent(b.Percent)
		p.batteryLevel = theme.BatteryLevel(p.batteryPercent, b.Charging)
		p.batteryPercentText = theme.StringIfChanged(p.batteryPercentText, scratch.Percent(p.batteryPercent, 0))

		switch {
		case b.Charging:
			p.batteryStatusText = cat.BatteryCharging
			p.batteryGreen = true
			p.batteryDischarging = false
		case b.ACOnline && !b.Discharging && p.batteryPercentText == "100%":
			p.batteryStatusText = cat.BatteryFull
			p.batteryGreen = true
			p.batteryDischarging = false
		case b.ACOnline && !b.Discharging:
			p.batteryStatusText = cat.BatteryPluggedIn
			p.batteryGreen = false
			p.batteryDischarging = false
		default:
			p.batteryStatusText = cat.BatteryOnBattery
			p.batteryGreen = false
			p.batteryDischarging = true
		}
		p.syncBatteryColors()

		hasTime := b.RemainingSeconds > 0
		hasWatts := b.HasPowerRate && b.PowerMilliwatts >= 50
		buf = detailBuf[:0]
		if hasTime {
			if cat.Lang == model.LangZH {
				buf = append(buf, cat.BatteryRemainingLabel...)
				buf = append(buf, ' ')
				buf = theme.AppendBatteryDuration(buf, b.RemainingSeconds)
			} else {
				buf = theme.AppendBatteryDuration(buf, b.RemainingSeconds)
				buf = append(buf, ' ')
				buf = append(buf, cat.BatteryRemainingLabel...)
			}
		}
		if hasWatts {
			if hasTime {
				buf = append(buf, " · "...)
			}
			buf = theme.AppendWatts(buf, b.PowerMilliwatts)
		}
		p.batteryMetaText = theme.StringIfChanged(p.batteryMetaText, buf)
	} else {
		p.batteryPercent = 0
		p.batteryLevel = theme.LoadNormal
		p.batteryGreen = false
		p.batteryDischarging = false
		p.syncBatteryColors()
		p.batteryPercentText = ""
		p.batteryStatusText = ""
		p.batteryMetaText = ""
	}
}

// WindowConfig builds a Viva [app.Config] for opening the tray-anchored detail
// popup in [app.WindowPanel] mode with Murmur's adaptive backdrop and theme.
func (p *Panel) WindowConfig(anchor app.StatusAnchor, inv *app.Invalidator, onWake, onClosed func()) app.Config {
	p.backdropActive = true
	p.theme.Background = p.pal.PanelBackground
	windowActive := true
	base := app.Config{
		Title:          "Murmur",
		Width:          theme.PanelWidth,
		Height:         theme.PanelHeight,
		WindowMode:     app.WindowPanel,
		Anchor:         anchor,
		ClearColor:     toAppColor(p.pal.PanelBackgroundSolid),
		WindowBackdrop: p.backdropFn,
		OnBackdropChange: func(active bool) {
			if !windowActive {
				return
			}
			changed := p.backdropActive != active
			p.backdropActive = active
			if active {
				p.theme.Background = p.pal.PanelBackground
			} else {
				p.theme.Background = p.pal.PanelBackgroundSolid
			}
			if changed && p.open && inv != nil {
				inv.Invalidate()
			}
		},
		Invalidator: inv,
		OnWake:      onWake,
		OnClosed: func() {
			windowActive = false
			p.SetOpen(false)
			if onClosed != nil {
				onClosed()
			}
		},
	}
	page := ui.NewPage(ui.PageConfig{
		View:             p.Page,
		Theme:            &p.theme,
		EllipsisTooltips: true,
	})
	return ui.Configure(page, base)
}

// Page declares the Viva UI tree for the multi-tab detail popup panel.
func (p *Panel) Page(c ui.C) {
	p.detailChartFocused = false

	if ui.Shortcut(c, 0, "escape") && p.actions.OnClose != nil {
		p.actions.OnClose()
	}

	ui.Column(c).Fill().Pad(theme.PanelPadding).Gap(theme.SectionGap).Children(func() {
		p.renderHeader(c)
		p.renderSegmentedBar(c)
		if p.activeTab != TabNet {
			p.netUnitFocusIdx = -1
		}
		switch p.activeTab {
		case TabCPU:
			p.renderCPUTab(c)
		case TabGPU:
			p.renderGPUTab(c)
		case TabMem:
			p.renderMemTab(c)
		case TabNet:
			p.renderNetTab(c)
		case TabDisk:
			p.renderDiskTab(c)
		default:
			p.renderAllTab(c)
		}
	})

	// Bind page-wide Left/Right tab shortcuts only while keyboard focus is
	// outside horizontal roving controls (segmented tab strip, Net unit radio
	// toggle, and focusable detail history charts). Checked after the tree so
	// focus changes take effect on the same frame and never steal arrow keys
	// from FocusGroup(FocusHorizontal) or chart history inspection.
	if !p.tabStripFocused && p.netUnitFocusIdx < 0 && !p.detailChartFocused {
		if ui.Shortcut(c, 0, "left") {
			p.stepTab(-1)
		} else if ui.Shortcut(c, 0, "right") {
			p.stepTab(1)
		}
	}
}

func (p *Panel) drawCPUChart(d *ui.DrawContext) {
	paintReadOnlyAreaChart(d, p.cpuChart)
}

func (p *Panel) drawGPUChart(d *ui.DrawContext) {
	paintReadOnlyAreaChart(d, p.gpuChart)
}

func (p *Panel) drawOverviewMemRing(d *ui.DrawContext) {
	theme.PaintRingGauge(d.Canvas, d.Rect, p.memPercent/100, p.pal.TrackBackground, p.memAccentColor, 3.5)
}

func (p *Panel) drawOverviewDiskRing(d *ui.DrawContext) {
	theme.PaintRingGauge(d.Canvas, d.Rect, p.diskPercent/100, p.pal.TrackBackground, p.diskVolumeBarColor(p.diskLevel), 3)
}

func paintReadOnlyAreaChart(d *ui.DrawContext, v *chart.AreaChartView) {
	components.PaintAreaChart(d.Canvas, *d.Theme, d.Rect, gfx.ID{}, v.Chart, &v.State)
}

func toAppColor(c ui.Color) app.Color {
	return app.Color{
		Red:   float64(c.Red),
		Green: float64(c.Green),
		Blue:  float64(c.Blue),
		Alpha: float64(c.Alpha),
	}
}

func formatChartPercent(dst []byte, v float32) []byte {
	return theme.AppendPercent(dst, v, 0)
}

func formatChartRate(dst []byte, v float32) []byte {
	return theme.AppendRate(dst, float64(v))
}

func formatChartRateBits(dst []byte, v float32) []byte {
	return theme.AppendRateWithUnit(dst, float64(v), model.NetUnitBits)
}

func gpuEngineLabel(cat *i18n.Catalog, kind collector.GPUEngineKind) string {
	switch kind {
	case collector.GPUEngine3D:
		return cat.GPUEngine3D
	case collector.GPUEngineCompute:
		return cat.GPUEngineCompute
	case collector.GPUEngineDecode:
		return cat.GPUEngineDecode
	case collector.GPUEngineCopy:
		return cat.GPUEngineCopy
	case collector.GPUEngineRenderer:
		return cat.GPUEngineRender
	case collector.GPUEngineTiler:
		return cat.GPUEngineTiler
	default:
		return ""
	}
}
