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

const ipScratchSize = 64

// NetworkCard renders Murmur's frameless Network desktop widget: active LAN IP
// or offline status, live upload/download throughput rates, and a compact
// rolling download (or dual download + upload) [chart.AreaChartView].
type NetworkCard struct {
	cardBase

	netUnit          model.NetUnit
	lastUploadRate   float64
	lastDownloadRate float64
	uploadText       string
	downloadText     string
	ipText           string
	online           bool

	chart      chart.AreaChartView
	series     [2]chart.Series
	dualValues [2][]float32
	zeroValues [collector.HistoryPoints]float32
	ringSync   chartRingSync

	scratch   theme.Scratch
	ipScratch [ipScratchSize]byte
}

// NewNetworkCard constructs a ready-to-paint [NetworkCard] with pre-bound
// download/upload chart series and initial offline zero-state strings.
func NewNetworkCard() *NetworkCard {
	c := &NetworkCard{
		netUnit:      model.NetUnitBytes,
		uploadText:   "↑ 0 B/s",
		downloadText: "↓ 0 B/s",
		online:       false,
	}
	c.init()
	cat := c.catalog()
	c.ipText = cat.Offline
	c.dualValues[0] = c.zeroValues[:]
	c.dualValues[1] = c.zeroValues[:]
	c.series[0] = chart.Series{
		Key:   "download",
		Label: cat.SeriesDownload,
		Color: c.pal.AccentDownload,
	}
	c.series[1] = chart.Series{
		Key:   "upload",
		Label: cat.SeriesUpload,
		Color: c.pal.AccentUpload,
	}
	c.chart.Chart = chart.AreaChart{
		Label:       cat.ChartNetworkHistory,
		Series:      c.series[:1],
		Values:      c.dualValues[:1],
		Curve:       chart.CurveMonotone,
		Fill:        chart.FillGradient,
		StrokeWidth: chartStrokeThin,
		XAxis:       chart.Axis{Hidden: true},
		YAxis:       chart.Axis{Hidden: true},
		Grid:        chart.GridNone,
		Legend:      chart.LegendNone,
		HideTooltip: true,
	}
	return c
}

// ID returns [model.WidgetNetwork].
func (c *NetworkCard) ID() model.WidgetID {
	return model.WidgetNetwork
}

// Title returns [TitleNetwork].
func (c *NetworkCard) Title() string {
	return TitleNetwork
}

// SetDark switches the card between dark and light palettes and refreshes its
// cached download/upload chart series colors without allocating. It reports
// whether the polarity changed.
func (c *NetworkCard) SetDark(dark bool) bool {
	if !c.setDark(dark) {
		return false
	}
	c.series[0].Color = c.pal.AccentDownload
	c.series[1].Color = c.pal.AccentUpload
	return true
}

// SetCatalog updates the card's localization catalog and refreshes chart
// labels and the offline status string. A nil cat falls back to [i18n.EN].
// It reports whether the active catalog changed.
func (c *NetworkCard) SetCatalog(cat *i18n.Catalog) bool {
	next, changed := c.setCatalog(cat)
	if !changed {
		return false
	}
	c.series[0].Label = next.SeriesDownload
	c.series[1].Label = next.SeriesUpload
	c.chart.Chart.Label = next.ChartNetworkHistory
	if !c.online {
		c.ipText = next.Offline
	}
	return true
}

// NetUnit returns the active network throughput unit, defaulting to
// [model.NetUnitBytes].
func (c *NetworkCard) NetUnit() model.NetUnit {
	return c.effectiveNetUnit()
}

// SetNetUnit updates the card's network throughput display unit
// ([model.NetUnitBytes] or [model.NetUnitBits]) and immediately re-formats the
// cached upload/download strings without allocating when unchanged. An invalid
// unit falls back to [model.NetUnitBytes]. It reports whether visual state
// changed.
func (c *NetworkCard) SetNetUnit(unit model.NetUnit) bool {
	if !unit.Valid() {
		unit = model.NetUnitBytes
	}
	if c.effectiveNetUnit() == unit {
		return false
	}
	c.netUnit = unit
	return c.formatRates(c.lastUploadRate, c.lastDownloadRate, unit)
}

func (c *NetworkCard) effectiveNetUnit() model.NetUnit {
	if c.netUnit.Valid() {
		return c.netUnit
	}
	return model.NetUnitBytes
}

func (c *NetworkCard) formatRates(uploadRate, downloadRate float64, unit model.NetUnit) bool {
	changed := false

	upBuf := append(c.scratch[:0], "↑ "...)
	upBuf = theme.AppendRateWithUnit(upBuf, uploadRate, unit)
	nextUp := theme.StringIfChanged(c.uploadText, upBuf)
	if nextUp != c.uploadText {
		c.uploadText = nextUp
		changed = true
	}

	downBuf := append(c.scratch[:0], "↓ "...)
	downBuf = theme.AppendRateWithUnit(downBuf, downloadRate, unit)
	nextDown := theme.StringIfChanged(c.downloadText, downBuf)
	if nextDown != c.downloadText {
		c.downloadText = nextDown
		changed = true
	}

	return changed
}

// UploadText returns the cached formatted upload throughput string.
func (c *NetworkCard) UploadText() string {
	return c.uploadText
}

// DownloadText returns the cached formatted download throughput string.
func (c *NetworkCard) DownloadText() string {
	return c.downloadText
}

// IPText returns the cached LAN IP address or "Offline".
func (c *NetworkCard) IPText() string {
	return c.ipText
}

// Online reports whether the most recent snapshot carried a valid local IP.
func (c *NetworkCard) Online() bool {
	return c.online
}

// ChartVersion returns the current Viva [chart.AreaChart.Version] synchronized
// with the bound network ring buffers.
func (c *NetworkCard) ChartVersion() uint32 {
	return c.chart.Chart.Version
}

// SeriesCount returns the number of active series currently bound to the mini
// network curve (1 for download-only, 2 for dual download + upload).
func (c *NetworkCard) SeriesCount() int {
	return len(c.chart.Chart.Values)
}

// Apply updates cached upload/download rate strings, LAN IP/offline status,
// and mini chart bindings without heap allocations on steady-state ticks. It
// reports whether any visual state changed and requires a repaint.
func (c *NetworkCard) Apply(snap *collector.Snapshot, history HistoryViews) bool {
	changed := c.syncCharts(history.Download, history.Upload)
	if snap == nil {
		return changed
	}

	netMetrics := snap.Network

	c.lastUploadRate = netMetrics.UploadBytesPerSec
	c.lastDownloadRate = netMetrics.DownloadBytesPerSec
	if c.formatRates(netMetrics.UploadBytesPerSec, netMetrics.DownloadBytesPerSec, c.effectiveNetUnit()) {
		changed = true
	}

	var nextIP string
	nextOnline := netMetrics.LocalIP.IsValid()
	if nextOnline {
		ipBuf := netMetrics.LocalIP.AppendTo(c.ipScratch[:0])
		nextIP = theme.StringIfChanged(c.ipText, ipBuf)
	} else {
		nextIP = c.catalog().Offline
	}
	if nextIP != c.ipText {
		c.ipText = nextIP
		changed = true
	}
	if c.online != nextOnline {
		c.online = nextOnline
		changed = true
	}

	return changed
}

func (c *NetworkCard) syncCharts(down, up *collector.RingBuffer) bool {
	if down != nil {
		c.dualValues[0] = down.Values()
	} else {
		c.dualValues[0] = c.zeroValues[:]
	}

	if up != nil {
		c.dualValues[1] = up.Values()
		c.chart.Chart.Series = c.series[:2]
		c.chart.Chart.Values = c.dualValues[:2]
	} else {
		c.dualValues[1] = c.zeroValues[:]
		c.chart.Chart.Series = c.series[:1]
		c.chart.Chart.Values = c.dualValues[:1]
	}

	return c.ringSync.sync(down, up, &c.chart.Chart.Version)
}

// PageConfig returns the Viva [ui.PageConfig] bound to this card's view and
// pre-built dark glass theme.
func (c *NetworkCard) PageConfig() ui.PageConfig {
	return ui.PageConfig{
		View:       c.View,
		Theme:      &c.theme,
		Background: &c.pageBg,
	}
}

// WindowConfig returns the frameless translucent [app.Config] configured for
// this card at placement.
func (c *NetworkCard) WindowConfig(placement config.WidgetPlacement) app.Config {
	return c.baseWindowConfig(c.Title(), placement)
}

// View declares the Network widget card layout for the current Viva paint frame.
func (c *NetworkCard) View(ctx ui.C) {
	cat := c.catalog()
	c.rootContainer(ctx).Gap(6).Children(func() {
		// Header row: sentence-case label + active LAN IP or Offline badge.
		ui.Row(ctx).FillWidth().Items(ui.Center).Justify(ui.Between).Gap(theme.ItemGap).Children(func() {
			ui.Text(ctx, cat.MetricNetwork).
				FontSize(widgetTitleSize).
				Bold().
				Color(c.pal.TextPrimary).
				Shrink(0)
			ipColor := c.pal.TextMuted
			if c.online {
				ipColor = c.pal.TextSecondary
			}
			ui.Text(ctx, c.ipText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(ipColor).
				Shrink(1).
				Ellipsis()
		})

		// Live download / upload rate row in Apple System Green & System Cyan.
		ui.Row(ctx).FillWidth().Items(ui.Center).Justify(ui.Between).Gap(theme.ItemGap).Children(func() {
			ui.Text(ctx, c.downloadText).
				FontSize(theme.CaptionFontSize).
				Bold().
				Mono().
				Color(c.pal.AccentDownload).
				Ellipsis()
			ui.Text(ctx, c.uploadText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(c.pal.AccentUpload).
				Ellipsis()
		})

		// Mini rolling network throughput curve.
		chart.View(ctx, cat.ChartNetworkHistory, &c.chart).
			FillWidth().
			Height(theme.WidgetChartHeight)
	})
}
