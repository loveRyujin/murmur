package widget

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/chart"

	"murmur/internal/collector"
	"murmur/internal/config"
	"murmur/internal/model"
	"murmur/internal/ui/theme"
)

const (
	networkOfflineText = "Offline"
	ipScratchSize      = 64
)

// NetworkCard renders Murmur's frameless Network desktop widget: active LAN IP
// or offline status, live upload/download throughput rates, and a compact
// rolling download (or dual download + upload) [chart.AreaChartView].
type NetworkCard struct {
	cardBase

	uploadText   string
	downloadText string
	ipText       string
	online       bool

	chart       chart.AreaChartView
	series      [2]chart.Series
	dualValues  [2][]float32
	zeroValues  [collector.HistoryPoints]float32
	boundDown   *collector.RingBuffer
	boundDownV  uint32
	boundUp     *collector.RingBuffer
	boundUpV    uint32
	versionBias uint32

	scratch   theme.Scratch
	ipScratch [ipScratchSize]byte
}

// NewNetworkCard constructs a ready-to-paint [NetworkCard] with pre-bound
// download/upload chart series and initial offline zero-state strings.
func NewNetworkCard() *NetworkCard {
	c := &NetworkCard{
		uploadText:   "↑ 0 B/s",
		downloadText: "↓ 0 B/s",
		ipText:       networkOfflineText,
		online:       false,
	}
	c.init()
	c.dualValues[0] = c.zeroValues[:]
	c.dualValues[1] = c.zeroValues[:]
	c.series[0] = chart.Series{
		Key:   "download",
		Label: "Download",
		Color: theme.AccentDownload,
	}
	c.series[1] = chart.Series{
		Key:   "upload",
		Label: "Upload",
		Color: theme.AccentUpload,
	}
	c.chart.Chart = chart.AreaChart{
		Label:       "Network throughput history",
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

	upBuf := append(c.scratch[:0], "↑ "...)
	upBuf = theme.AppendRate(upBuf, netMetrics.UploadBytesPerSec)
	nextUp := theme.StringIfChanged(c.uploadText, upBuf)
	if nextUp != c.uploadText {
		c.uploadText = nextUp
		changed = true
	}

	downBuf := append(c.scratch[:0], "↓ "...)
	downBuf = theme.AppendRate(downBuf, netMetrics.DownloadBytesPerSec)
	nextDown := theme.StringIfChanged(c.downloadText, downBuf)
	if nextDown != c.downloadText {
		c.downloadText = nextDown
		changed = true
	}

	var nextIP string
	nextOnline := netMetrics.LocalIP.IsValid()
	if nextOnline {
		ipBuf := netMetrics.LocalIP.AppendTo(c.ipScratch[:0])
		nextIP = theme.StringIfChanged(c.ipText, ipBuf)
	} else {
		nextIP = networkOfflineText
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
	var downV, upV uint32
	if down != nil {
		c.dualValues[0] = down.Values()
		downV = down.Version()
	} else {
		c.dualValues[0] = c.zeroValues[:]
	}

	if up != nil {
		c.dualValues[1] = up.Values()
		upV = up.Version()
		c.chart.Chart.Series = c.series[:2]
		c.chart.Chart.Values = c.dualValues[:2]
	} else {
		c.dualValues[1] = c.zeroValues[:]
		c.chart.Chart.Series = c.series[:1]
		c.chart.Chart.Values = c.dualValues[:1]
	}

	if c.boundDown == down && c.boundDownV == downV && c.boundUp == up && c.boundUpV == upV {
		return false
	}

	prevChartVer := c.chart.Chart.Version
	bufSwapped := c.boundDown != down || c.boundUp != up
	c.boundDown = down
	c.boundDownV = downV
	c.boundUp = up
	c.boundUpV = upV

	var nextVer uint32
	switch {
	case down != nil && up == nil:
		nextVer = downV + c.versionBias
		if bufSwapped && nextVer == prevChartVer {
			c.versionBias++
			nextVer++
		}
	case down == nil && up == nil:
		c.versionBias++
		nextVer = prevChartVer + 1
	default:
		nextVer = prevChartVer + 1
	}
	c.chart.Chart.Version = nextVer
	return true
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
	c.rootContainer(ctx).Gap(6).Children(func() {
		// Header row: label + active LAN IP or Offline badge.
		ui.Row(ctx).FillWidth().Items(ui.Center).Justify(ui.Between).Gap(theme.ItemGap).Children(func() {
			ui.Text(ctx, "NET").
				FontSize(theme.CaptionFontSize).
				Bold().
				Color(theme.TextSecondary)
			ipColor := theme.TextMuted
			if c.online {
				ipColor = theme.TextSecondary
			}
			ui.Text(ctx, c.ipText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(ipColor).
				Ellipsis()
		})

		// Live upload / download rate row.
		ui.Row(ctx).FillWidth().Items(ui.Center).Justify(ui.Between).Gap(theme.ItemGap).Children(func() {
			ui.Text(ctx, c.uploadText).
				FontSize(theme.CaptionFontSize).
				Bold().
				Mono().
				Color(theme.AccentUpload).
				Ellipsis()
			ui.Text(ctx, c.downloadText).
				FontSize(theme.CaptionFontSize).
				Bold().
				Mono().
				Color(theme.AccentDownload).
				Ellipsis()
		})

		// Mini rolling network throughput curve.
		chart.View(ctx, "Network history", &c.chart).
			FillWidth().
			Height(theme.WidgetChartHeight)
	})
}
