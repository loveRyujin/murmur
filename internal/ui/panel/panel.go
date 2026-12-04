// Package panel implements Murmur's tray-anchored detail popup panel built on
// Viva's [app.WindowPanel] mode.
//
// All methods on [Panel] are single-threaded and MUST be called exclusively on
// the Viva UI main thread. When the panel is closed, callers skip [Panel.Apply]
// and window invalidation so the hidden popup incurs zero redraws and zero GPU
// submissions.
package panel

import (
	"strconv"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/chart"

	"murmur/internal/collector"
	"murmur/internal/ui/theme"
)

const (
	offlineLabel      = "Offline"
	uptimePrefix      = "Up "
	swapPrefix        = "Swap "
	uploadPrefix      = "↑ "
	downloadPrefix    = "↓ "
	diskReadPrefix    = "R "
	diskWritePrefix   = "W "
	cpuChartLabel     = "CPU History"
	maxDisplayedCores = 32
)

// noCopy prevents accidental value copies of [Panel] after initialization;
// go vet's copylocks analyzer flags copies statically.
type noCopy struct{}

func (*noCopy) Lock()   {}
func (*noCopy) Unlock() {}

// Actions groups UI-thread callbacks invoked by the panel's compact header
// action buttons. Any nil callback is safely ignored.
type Actions struct {
	OnCycleTrayStyle    func()
	OnOpenSettings      func()
	OnToggleWidgetsLock func()
}

// Panel holds the UI-thread-owned presentation state, cached theme, pre-bound
// CPU area chart, and visibility flag for Murmur's tray detail popup.
//
// Construct a Panel via [New] and do not copy it by value.
type Panel struct {
	noCopy noCopy

	theme   ui.Theme
	actions Actions

	open          bool
	widgetsLocked bool

	cpuChart           *chart.AreaChartView
	emptyHistory       collector.RingBuffer
	lastHistory        *collector.RingBuffer
	lastHistoryVersion uint32
	chartVersion       uint32

	// Cached header display string.
	uptimeText string

	// Cached CPU display state.
	cpuPercent     float32
	cpuPercentText string
	cpuCoresText   string
	cpuColor       ui.Color
	coreBars       [maxDisplayedCores]float32
	coreBarCount   int

	// Cached Memory display state.
	memPercent      float32
	memLevel        theme.LoadLevel
	memColor        ui.Color
	memPercentText  string
	memRatioText    string
	swapPercentText string

	// Cached Network display state.
	netUpText    string
	netDownText  string
	netIPText    string
	netIfaceText string

	// Cached Disk display state.
	diskPercent     float32
	diskLevel       theme.LoadLevel
	diskColor       ui.Color
	diskPercentText string
	diskCapText     string
	diskReadText    string
	diskWriteText   string
}

// New constructs a [Panel] initialized with Murmur's dark glass theme, a
// pre-bound 60-second CPU [chart.AreaChartView], and zero-value safe fallback
// strings. The returned panel starts closed ([Panel.Open] == false).
func New(actions Actions) *Panel {
	p := &Panel{
		theme:   theme.DarkTheme(),
		actions: actions,
	}

	p.lastHistory = &p.emptyHistory
	p.lastHistoryVersion = p.emptyHistory.Version()
	p.chartVersion = 1

	p.cpuChart = &chart.AreaChartView{
		Chart: chart.AreaChart{
			Series: []chart.Series{
				{
					Key:   "cpu",
					Label: "CPU",
					Color: theme.LoadNormalColor,
				},
			},
			Values:      p.emptyHistory.Series(),
			Curve:       chart.CurveMonotone,
			Fill:        chart.FillGradient,
			Grid:        chart.GridHorizontal,
			Legend:      chart.LegendNone,
			StrokeWidth: 1.5,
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
			Label:       cpuChartLabel,
			Version:     p.chartVersion,
		},
	}

	p.applySnapshot(&collector.Snapshot{}, nil)
	return p
}

// Open reports whether the panel popup window is currently open and visible.
// Callers use this gate on 1 Hz sampler wakeups to skip [Panel.Apply] and
// invalidation while the popup is closed.
func (p *Panel) Open() bool {
	return p.open
}

// SetOpen updates the panel's visibility state on the UI main thread.
func (p *Panel) SetOpen(open bool) {
	p.open = open
}

// WidgetsLocked reports whether desktop widgets are currently marked locked in
// the panel header action state.
func (p *Panel) WidgetsLocked() bool {
	return p.widgetsLocked
}

// SetWidgetsLocked updates the lock state reflected by the header action button.
func (p *Panel) SetWidgetsLocked(locked bool) {
	p.widgetsLocked = locked
}

// Apply updates the panel's cached display strings, severity colors, per-core
// load values, and CPU chart binding from snap and cpuHistory, returning true
// when the snapshot was applied.
//
// Apply MUST be called only on the Viva UI main thread. When the panel is
// closed ([Panel.Open] == false) or snap is nil, Apply returns false
// immediately with zero work so closed panels never perform wasted formatting
// or chart updates even if callers omit an explicit Open check. Callers opening
// the panel should call [Panel.SetOpen](true) before priming with Apply.
//
// When values have not changed since the previous call, Apply reuses existing
// strings via [theme.Scratch] and [theme.StringIfChanged], performing zero heap
// allocations. Swapping to a different *collector.RingBuffer (even one with the
// same Version) advances the panel's monotonic chart version so Viva's
// AreaChart cache invalidates accurately.
func (p *Panel) Apply(snap *collector.Snapshot, cpuHistory *collector.RingBuffer) bool {
	if !p.open || snap == nil {
		return false
	}
	p.applySnapshot(snap, cpuHistory)
	return true
}

func (p *Panel) applySnapshot(snap *collector.Snapshot, cpuHistory *collector.RingBuffer) {
	var scratch theme.Scratch
	var ipBuf [64]byte

	// Header uptime ("Up 3d 04h 12m").
	buf := append(scratch[:0], uptimePrefix...)
	buf = theme.AppendUptime(buf, snap.Uptime)
	p.uptimeText = theme.StringIfChanged(p.uptimeText, buf)

	// CPU aggregate & chart binding.
	p.cpuPercent = collector.ClampPercent(snap.CPU.TotalPercent)
	p.cpuColor = theme.ColorForDisplayed(p.cpuPercent, 0)
	p.cpuPercentText = theme.StringIfChanged(p.cpuPercentText, scratch.Percent(p.cpuPercent, 0))

	logicalCores := snap.CPU.LogicalCoreCount
	if logicalCores == 0 {
		logicalCores = snap.CPU.CoreCount
	}
	if logicalCores > 0 {
		buf = strconv.AppendUint(scratch[:0], uint64(logicalCores), 10)
		buf = append(buf, 'C')
		p.cpuCoresText = theme.StringIfChanged(p.cpuCoresText, buf)
	} else {
		p.cpuCoresText = ""
	}

	p.coreBarCount = aggregateCoreBars(&p.coreBars, snap.CPU.Cores())

	targetHistory := cpuHistory
	if targetHistory == nil {
		targetHistory = &p.emptyHistory
	}
	histVersion := targetHistory.Version()
	if targetHistory != p.lastHistory || histVersion != p.lastHistoryVersion {
		p.lastHistory = targetHistory
		p.lastHistoryVersion = histVersion
		p.chartVersion++
	}
	p.cpuChart.Chart.Values = targetHistory.Series()
	p.cpuChart.Chart.Version = p.chartVersion
	p.cpuChart.Chart.Series[0].Color = p.cpuColor

	// Memory & Swap.
	p.memPercent = collector.ClampPercent(snap.Memory.UsedPercent)
	p.memLevel = theme.LevelForDisplayed(p.memPercent, 0)
	p.memColor = p.memLevel.Color()
	p.memPercentText = theme.StringIfChanged(p.memPercentText, scratch.Percent(p.memPercent, 0))
	p.memRatioText = theme.StringIfChanged(p.memRatioText, scratch.ByteRatio(snap.Memory.UsedBytes, snap.Memory.TotalBytes))

	buf = append(scratch[:0], swapPrefix...)
	buf = theme.AppendPercent(buf, snap.Memory.SwapPercent, 0)
	p.swapPercentText = theme.StringIfChanged(p.swapPercentText, buf)

	// Network throughput, active LAN IP, and interface.
	buf = append(scratch[:0], uploadPrefix...)
	buf = theme.AppendRate(buf, snap.Network.UploadBytesPerSec)
	p.netUpText = theme.StringIfChanged(p.netUpText, buf)

	buf = append(scratch[:0], downloadPrefix...)
	buf = theme.AppendRate(buf, snap.Network.DownloadBytesPerSec)
	p.netDownText = theme.StringIfChanged(p.netDownText, buf)

	if snap.Network.LocalIP.IsValid() {
		p.netIPText = theme.StringIfChanged(p.netIPText, snap.Network.LocalIP.AppendTo(ipBuf[:0]))
	} else {
		p.netIPText = offlineLabel
	}
	p.netIfaceText = snap.Network.InterfaceName

	// Primary Disk capacity & live R/W throughput.
	p.diskPercent = collector.ClampPercent(snap.Disk.UsedPercent)
	p.diskLevel = theme.LevelForDisplayed(p.diskPercent, 0)
	p.diskColor = p.diskLevel.Color()
	p.diskPercentText = theme.StringIfChanged(p.diskPercentText, scratch.Percent(p.diskPercent, 0))
	p.diskCapText = theme.StringIfChanged(p.diskCapText, scratch.ByteRatio(snap.Disk.FreeBytes, snap.Disk.TotalBytes))

	buf = append(scratch[:0], diskReadPrefix...)
	buf = theme.AppendRate(buf, snap.Disk.ReadBytesPerSec)
	p.diskReadText = theme.StringIfChanged(p.diskReadText, buf)

	buf = append(scratch[:0], diskWritePrefix...)
	buf = theme.AppendRate(buf, snap.Disk.WriteBytesPerSec)
	p.diskWriteText = theme.StringIfChanged(p.diskWriteText, buf)
}

// WindowConfig builds a Viva [app.Config] for opening the tray-anchored detail
// popup in [app.WindowPanel] mode with Murmur's dark glass backdrop and theme.
//
// ClearColor uses opaque [theme.PanelBackgroundSolid] as the solid fallback
// when OS backdrop materials (such as Acrylic under battery saver or disabled
// transparency) are unavailable, while [ui.PageConfig.EllipsisTooltips] reveals
// full hover text for truncated IPv6 addresses or long adapter names.
//
// When the popup closes (for example, when losing focus), the returned config's
// OnClosed hook marks the panel closed ([Panel.SetOpen](false)) before invoking
// onClosed.
func (p *Panel) WindowConfig(anchor app.StatusAnchor, inv *app.Invalidator, onWake, onClosed func()) app.Config {
	base := app.Config{
		Title:          "Murmur",
		Width:          theme.PanelWidth,
		Height:         theme.PanelHeight,
		WindowMode:     app.WindowPanel,
		Anchor:         anchor,
		ClearColor:     toAppColor(theme.PanelBackgroundSolid),
		WindowBackdrop: darkGlassBackdrop,
		Invalidator:    inv,
		OnWake:         onWake,
		OnClosed: func() {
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

// Page declares the Viva UI tree for the detail popup panel.
func (p *Panel) Page(c ui.C) {
	ui.Column(c).Fill().Pad(theme.PanelPadding).Gap(theme.SectionGap).Children(func() {
		p.renderHeader(c)
		p.renderCPUCard(c)
		p.renderMemoryCard(c)
		p.renderBottomCards(c)
	})
}

func toAppColor(c ui.Color) app.Color {
	return app.Color{
		Red:   float64(c.Red),
		Green: float64(c.Green),
		Blue:  float64(c.Blue),
		Alpha: float64(c.Alpha),
	}
}

func darkGlassBackdrop() app.BackdropStyle {
	return app.BackdropStyle{
		Kind: app.BackdropAcrylic,
		Dark: true,
	}
}

func formatChartPercent(dst []byte, v float32) []byte {
	return theme.AppendPercent(dst, v, 0)
}
