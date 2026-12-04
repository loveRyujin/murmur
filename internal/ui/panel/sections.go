package panel

import (
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/chart"

	"murmur/internal/collector"
	"murmur/internal/ui/theme"
)

const (
	coreBarHeight    float32 = 18
	coreBarMinFill   float32 = 2
	coreBarRadius    float32 = 2
	coreBarDenseFrom         = 17
	coreBarGapNormal float32 = 3
	coreBarGapDense  float32 = 2
	compactGap       float32 = 4
	tightGap         float32 = 2
)

func (p *Panel) renderHeader(c ui.C) {
	ui.Row(c).FillWidth().Items(ui.Center).Gap(compactGap).Children(func() {
		ui.Text(c, p.uptimeText).
			FontSize(theme.CaptionFontSize).
			Color(theme.TextSecondary).
			Mono().
			Grow(1).
			Ellipsis()

		if ui.Button(c, "Style").XSmall().Ghost().Tooltip("Cycle tray icon style").Clicked() {
			if p.actions.OnCycleTrayStyle != nil {
				p.actions.OnCycleTrayStyle()
			}
		}

		lockLabel := "Lock"
		if p.widgetsLocked {
			lockLabel = "Unlock"
		}
		if ui.Button(c, lockLabel).XSmall().Ghost().Tooltip("Toggle desktop widget lock").Clicked() {
			if p.actions.OnToggleWidgetsLock != nil {
				p.actions.OnToggleWidgetsLock()
			}
		}

		if ui.Button(c, "Settings").XSmall().Ghost().Tooltip("Open preferences").Clicked() {
			if p.actions.OnOpenSettings != nil {
				p.actions.OnOpenSettings()
			}
		}
	})
}

func (p *Panel) renderCPUCard(c ui.C) {
	panelCard(c, func() {
		ui.Row(c).FillWidth().Items(ui.Center).Gap(theme.ItemGap).Children(func() {
			ui.Text(c, "CPU").
				FontSize(theme.TitleFontSize).
				Bold().
				Color(theme.TextPrimary)

			if p.cpuCoresText != "" {
				ui.Text(c, p.cpuCoresText).
					FontSize(theme.CaptionFontSize).
					Color(theme.TextMuted).
					Mono()
			}

			ui.Spacer(c)

			ui.Text(c, p.cpuPercentText).
				FontSize(theme.MetricFontSize).
				Bold().
				Mono().
				Color(p.cpuColor)
		})

		chart.View(c, cpuChartLabel, p.cpuChart).
			FillWidth().
			Height(theme.PanelChartHeight)

		if p.coreCount > 0 {
			p.renderCoreBars(c)
		}
	})
}

func (p *Panel) renderCoreBars(c ui.C) {
	n := min(p.coreCount, maxDisplayedCores)
	gap := coreBarGapNormal
	if n >= coreBarDenseFrom {
		gap = coreBarGapDense
	}

	ui.Row(c).FillWidth().Height(coreBarHeight).Gap(gap).Items(ui.End).Children(func() {
		for i := range n {
			pct := p.corePercents[i]
			fillH := coreBarFillHeight(pct, coreBarHeight)
			ui.Column(c.KeyInt(i)).
				Basis(0).
				Grow(1).
				Height(coreBarHeight).
				Radius(coreBarRadius).
				Background(theme.TrackBackground).
				Justify(ui.End).
				Clip().
				Children(func() {
					if fillH > 0 {
						ui.Container(c).
							FillWidth().
							Height(fillH).
							Radius(coreBarRadius).
							Background(theme.ColorForPercent(pct))
					}
				})
		}
	})
}

func (p *Panel) renderMemoryCard(c ui.C) {
	panelCard(c, func() {
		ui.Row(c).FillWidth().Items(ui.Center).Children(func() {
			ui.Text(c, "Memory").
				FontSize(theme.TitleFontSize).
				Bold().
				Color(theme.TextPrimary)

			ui.Spacer(c)

			ui.Text(c, p.memPercentText).
				FontSize(theme.TitleFontSize).
				Bold().
				Mono().
				Color(p.memColor)
		})

		ui.Progress(c, p.memPercent/100).
			Status(statusForLoadLevel(p.memLevel)).
			FillWidth().
			Height(theme.ProgressTrackHeight).
			Label("Memory Usage")

		ui.Row(c).FillWidth().Items(ui.Center).Gap(theme.ItemGap).Children(func() {
			ui.Text(c, p.memRatioText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(theme.TextSecondary).
				Grow(1).
				Ellipsis()

			ui.Text(c, p.swapPercentText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(theme.TextMuted)
		})
	})
}

func (p *Panel) renderBottomCards(c ui.C) {
	ui.Row(c).FillWidth().Grow(1).Gap(theme.SectionGap).Children(func() {
		p.renderNetworkCard(c)
		p.renderDiskCard(c)
	})
}

func (p *Panel) renderNetworkCard(c ui.C) {
	dualCard(c, func() {
		ui.Text(c, "Network").
			FontSize(theme.TitleFontSize).
			Bold().
			Color(theme.TextPrimary)

		ui.Column(c).FillWidth().Gap(compactGap).Children(func() {
			ui.Text(c, p.netUpText).
				FontSize(theme.BodyFontSize).
				Bold().
				Mono().
				Color(theme.AccentUpload).
				Ellipsis()

			ui.Text(c, p.netDownText).
				FontSize(theme.BodyFontSize).
				Bold().
				Mono().
				Color(theme.AccentDownload).
				Ellipsis()
		})

		ui.Spacer(c)

		ipColor := theme.TextSecondary
		if p.netIPText == offlineLabel {
			ipColor = theme.TextMuted
		}

		ui.Column(c).FillWidth().Gap(tightGap).Children(func() {
			ui.Text(c, p.netIPText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(ipColor).
				Ellipsis()

			if p.netIfaceText != "" {
				ui.Text(c, p.netIfaceText).
					FontSize(theme.CaptionFontSize).
					Color(theme.TextMuted).
					Ellipsis()
			}
		})
	})
}

func (p *Panel) renderDiskCard(c ui.C) {
	dualCard(c, func() {
		ui.Row(c).FillWidth().Items(ui.Center).Children(func() {
			ui.Text(c, "Disk").
				FontSize(theme.TitleFontSize).
				Bold().
				Color(theme.TextPrimary)

			ui.Spacer(c)

			ui.Text(c, p.diskPercentText).
				FontSize(theme.BodyFontSize).
				Bold().
				Mono().
				Color(p.diskColor)
		})

		ui.Progress(c, p.diskPercent/100).
			Status(statusForLoadLevel(p.diskLevel)).
			FillWidth().
			Height(theme.ProgressTrackHeight).
			Label("Disk Usage")

		ui.Column(c).FillWidth().Gap(tightGap).Children(func() {
			ui.Text(c, "Free / Total").
				FontSize(theme.CaptionFontSize).
				Color(theme.TextMuted)

			ui.Text(c, p.diskCapText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(theme.TextSecondary).
				Ellipsis()
		})

		ui.Spacer(c)

		ui.Column(c).FillWidth().Gap(tightGap).Children(func() {
			ui.Text(c, p.diskReadText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(theme.AccentDiskRead).
				Ellipsis()

			ui.Text(c, p.diskWriteText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(theme.AccentDiskWrite).
				Ellipsis()
		})
	})
}

func panelCard(c ui.C, body func()) ui.Box {
	return ui.Column(c).
		FillWidth().
		Pad(theme.CardPadding).
		Gap(theme.ItemGap).
		Radius(theme.CardRadius).
		Background(theme.CardBackground).
		Border(theme.BorderWidth, theme.BorderSubtle).
		Children(body)
}

func dualCard(c ui.C, body func()) ui.Box {
	return ui.Column(c).
		Basis(0).
		Grow(1).
		FillHeight().
		Pad(theme.CardPadding).
		Gap(theme.ItemGap).
		Radius(theme.CardRadius).
		Background(theme.CardBackground).
		Border(theme.BorderWidth, theme.BorderSubtle).
		Clip().
		Children(body)
}

func statusForLoadLevel(level theme.LoadLevel) ui.Status {
	switch level {
	case theme.LoadWarning:
		return ui.StatusWarning
	case theme.LoadCritical:
		return ui.StatusDanger
	case theme.LoadNormal:
		return ui.StatusDefault
	default:
		return ui.StatusDefault
	}
}

func coreBarFillHeight(pct, maxHeight float32) float32 {
	clamped := collector.ClampPercent(pct)
	if clamped <= 0 {
		return 0
	}
	return max(coreBarMinFill, maxHeight*(clamped/100))
}
