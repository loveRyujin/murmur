package panel

import (
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/chart"

	"murmur/internal/collector"
	"murmur/internal/model"
	"murmur/internal/ui/theme"
)

const (
	coreBarHeight        float32 = 16
	coreBarTallHeight    float32 = 20
	coreBarMinFill       float32 = 2
	coreBarRadius        float32 = 3
	coreBarDenseFrom             = 17
	coreBarGapNormal     float32 = 3
	coreBarGapDense      float32 = 2
	compactGap           float32 = 5
	tightGap             float32 = 3
	tilePadX             float32 = 13
	tilePadY             float32 = 10
	segTrackRadius       float32 = 9
	segItemRadius        float32 = 7
	pillRadius           float32 = 999
	overviewChartHeight  float32 = 42
	cpuDetailChartHeight float32 = 78
	gpuDetailChartHeight float32 = 82
	memDetailChartHeight float32 = 64
	dualDetailChartH     float32 = 92
	netDetailChartH      float32 = 68
	diskDetailChartH     float32 = 64
	procBarHeight        float32 = 3
	midMetricFontSize    float32 = 18
	tileTitleFontSize    float32 = 13
	rowTextFontSize      float32 = 12
)

var (
	pillBtnBg       = ui.RGBA(255, 255, 255, 0.08)
	segTrackBg      = ui.RGBA(0, 0, 0, 0.24)
	segTrackBorder  = ui.RGBA(255, 255, 255, 0.06)
	segActiveBg     = ui.RGBA(255, 255, 255, 0.17)
	segHoverBg      = ui.RGBA(255, 255, 255, 0.06)
	hairlineDivider = ui.RGBA(255, 255, 255, 0.08)
	procBarTrackBg  = ui.RGBA(255, 255, 255, 0.08)
	whiteActive     = ui.RGB(255, 255, 255)
	warnBannerBg    = ui.RGBA(255, 159, 10, 0.14)
	warnBannerBdr   = ui.RGBA(255, 159, 10, 0.36)
	primaryRowBg    = ui.RGBA(94, 92, 230, 0.16)
	primaryRowBdr   = ui.RGBA(94, 92, 230, 0.42)
	primaryBadgeBg  = ui.RGBA(94, 92, 230, 0.28)
)

func (p *Panel) renderHeader(c ui.C) {
	cat := p.catalog()
	ui.Row(c).FillWidth().Items(ui.Center).Gap(compactGap).Children(func() {
		ui.Row(c).Grow(1).Items(ui.Baseline).Gap(6).Clip().Children(func() {
			ui.Text(c, cat.AppName).
				FontSize(theme.TitleFontSize).
				Bold().
				Color(theme.TextPrimary).
				Shrink(0)

			ui.Text(c, p.uptimeText).
				FontSize(theme.CaptionFontSize).
				Color(theme.TextMuted).
				Mono().
				Grow(1).
				Shrink(1).
				Ellipsis()
		})

		if pillGhostButton(c, cat.PanelStyleButton, cat.PanelStyleTooltip).Clicked() {
			if p.actions.OnCycleTrayStyle != nil {
				p.actions.OnCycleTrayStyle()
			}
		}

		lockLabel := cat.PanelLockButton
		if p.widgetsLocked {
			lockLabel = cat.PanelUnlockButton
		}
		if pillGhostButton(c, lockLabel, cat.PanelLockTooltip).Clicked() {
			if p.actions.OnToggleWidgetsLock != nil {
				p.actions.OnToggleWidgetsLock()
			}
		}

		if pillGhostButton(c, cat.PanelSettingsButton, cat.PanelSettingsTooltip).Clicked() {
			if p.actions.OnOpenSettings != nil {
				p.actions.OnOpenSettings()
			}
		}
	})
}

func pillGhostButton(c ui.C, label, tooltip string) ui.Box {
	return ui.ButtonBase(c, label).
		PadX(9).
		PadY(3).
		Radius(pillRadius).
		Background(pillBtnBg).
		Border(theme.BorderWidth, theme.BorderSubtle).
		Hover(ui.Look{}.Background(theme.CardHoverBackground)).
		Tooltip(tooltip).
		Children(func() {
			ui.Text(c, label).
				FontSize(theme.CaptionFontSize).
				Color(theme.TextPrimary)
		})
}

func (p *Panel) renderSegmentedBar(c ui.C) {
	prevTab := p.activeTab
	anyFocused := false
	ui.Row(c).
		FillWidth().
		Pad(2.5).
		Gap(2).
		Radius(segTrackRadius).
		Background(segTrackBg).
		Border(theme.BorderWidth, segTrackBorder).
		FocusGroup(ui.FocusHorizontal).
		Children(func() {
			for _, tab := range allTabs {
				label := p.tabLabel(tab)
				btn := ui.TabBase(c.KeyInt(int(tab)), &p.activeTab, tab, label).
					Basis(0).
					Grow(1).
					PadY(4).
					Radius(segItemRadius).
					Justify(ui.Center).
					Items(ui.Center)
				if btn.State().Focused {
					anyFocused = true
					if !p.hasFocusedTab || p.lastFocusedTab != tab {
						p.hasFocusedTab = true
						p.lastFocusedTab = tab
						p.activeTab = tab
					}
				}
				active := p.activeTab == tab
				if active {
					btn = btn.Background(segActiveBg)
				} else {
					btn = btn.Hover(ui.Look{}.Background(segHoverBg))
				}
				btn.Children(func() {
					txt := ui.Text(c, label).FontSize(theme.CaptionFontSize)
					if active {
						txt.Bold().Color(whiteActive)
					} else {
						txt.Color(theme.TextSecondary)
					}
				})
			}
		})
	p.tabStripFocused = anyFocused
	if !anyFocused {
		p.hasFocusedTab = false
	}
	if p.activeTab != prevTab && p.actions.OnTabChange != nil {
		p.actions.OnTabChange(p.activeTab)
	}
}

func (p *Panel) renderAllTab(c ui.C) {
	p.renderOverviewCPUTile(c)
	ui.Row(c).FillWidth().Items(ui.Stretch).Gap(theme.SectionGap).Children(func() {
		p.renderOverviewMemoryTile(c)
		p.renderOverviewGPUTile(c)
	})
	ui.Row(c).FillWidth().Grow(1).Gap(theme.SectionGap).Children(func() {
		p.renderOverviewNetworkTile(c)
		p.renderOverviewDiskTile(c)
	})
	if p.batteryPresent {
		p.renderOverviewBatteryStrip(c)
	}
}

func (p *Panel) renderOverviewBatteryStrip(c ui.C) {
	cat := p.catalog()
	ui.Row(c).
		FillWidth().
		PadX(tilePadX).
		PadY(7).
		Gap(10).
		Items(ui.Center).
		Radius(theme.CardRadius).
		Background(theme.CardBackground).
		Border(theme.BorderWidth, theme.BorderSubtle).
		Children(func() {
			ui.Column(c).Shrink(0).Gap(2).Children(func() {
				ui.Text(c, cat.MetricBattery).
					FontSize(tileTitleFontSize).
					Bold().
					Color(theme.TextPrimary)

				ui.Text(c, p.batteryStatusText).
					FontSize(theme.CaptionFontSize).
					Color(p.batteryStatusColor)
			})

			ui.Progress(c, p.batteryPercent/100).
				Status(memProgressStatus(p.batteryLevel)).
				Grow(1).
				MinWidth(32).
				Height(theme.ProgressTrackHeight).
				Label(cat.ProgressBatteryLevel)

			ui.Column(c).Shrink(0).Items(ui.End).Gap(2).Children(func() {
				ui.Text(c, p.batteryPercentText).
					FontSize(theme.TitleFontSize).
					Bold().
					Mono().
					Color(p.batteryHeroColor)

				if p.batteryMetaText != "" {
					ui.Text(c, p.batteryMetaText).
						FontSize(theme.CaptionFontSize).
						Mono().
						Color(theme.TextMuted).
						Ellipsis()
				}
			})
		})
}

func (p *Panel) renderOverviewCPUTile(c ui.C) {
	cat := p.catalog()
	if clickableTile(c, cat.OpenCPUTab, func() {
		ui.Row(c).FillWidth().Items(ui.Baseline).Gap(theme.ItemGap).Children(func() {
			ui.Text(c, cat.MetricCPU).
				FontSize(tileTitleFontSize).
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
				Color(p.cpuHeroColor)
		})

		chart.View(c, cat.ChartCPUHistory, p.cpuChart).
			FillWidth().
			Height(overviewChartHeight)

		if p.coreBarCount > 0 {
			p.renderCoreBars(c, coreBarHeight)
		}
	}).Clicked() {
		p.SetTab(TabCPU)
	}
}

func (p *Panel) renderOverviewMemoryTile(c ui.C) {
	cat := p.catalog()
	if clickableHalfTile(c, cat.OpenMemTab, func() {
		ui.Row(c).FillWidth().Items(ui.Baseline).Children(func() {
			ui.Text(c, cat.MetricMemory).
				FontSize(tileTitleFontSize).
				Bold().
				Color(theme.TextPrimary)

			ui.Spacer(c)

			ui.Text(c, p.memPercentText).
				FontSize(midMetricFontSize).
				Bold().
				Mono().
				Color(p.memHeroColor)
		})

		ui.Progress(c, p.memPercent/100).
			Status(memProgressStatus(p.memLevel)).
			FillWidth().
			Height(theme.ProgressTrackHeight).
			Label(cat.ProgressMemoryUsage)

		ui.Column(c).FillWidth().Gap(tightGap).Children(func() {
			ui.Text(c, p.memOfText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(theme.TextSecondary).
				Ellipsis()

			ui.Text(c, p.swapPercentText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(theme.TextMuted).
				Ellipsis()
		})
	}).Clicked() {
		p.SetTab(TabMem)
	}
}

func (p *Panel) renderOverviewGPUTile(c ui.C) {
	cat := p.catalog()
	if clickableHalfTile(c, cat.OpenGPUTab, func() {
		ui.Row(c).FillWidth().Items(ui.Baseline).Children(func() {
			ui.Text(c, cat.MetricGPU).
				FontSize(tileTitleFontSize).
				Bold().
				Color(theme.TextPrimary)

			ui.Spacer(c)

			ui.Text(c, p.gpuPercentText).
				FontSize(midMetricFontSize).
				Bold().
				Mono().
				Color(p.gpuHeroColor)
		})

		var barFrac float32
		if p.gpuAvailable {
			if p.gpuHasDedicatedVRAM {
				barFrac = p.gpuVRAMPercent / 100
			} else {
				barFrac = p.gpuPercent / 100
			}
		}
		gpuProgressBar(c, cat.ProgressVRAMUsage, barFrac, p.gpuVRAMLevel)

		ui.Column(c).FillWidth().Gap(tightGap).Children(func() {
			nameCol := theme.TextSecondary
			if !p.gpuAvailable {
				nameCol = theme.TextMuted
			}
			ui.Text(c, p.gpuNameText).
				FontSize(theme.CaptionFontSize).
				Color(nameCol).
				Ellipsis()

			ui.Text(c, p.gpuVRAMShortText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(theme.TextMuted).
				Ellipsis()
		})
	}).Clicked() {
		p.SetTab(TabGPU)
	}
}

func (p *Panel) renderOverviewNetworkTile(c ui.C) {
	cat := p.catalog()
	if clickableDualTile(c, cat.OpenNetTab, func() {
		ui.Row(c).FillWidth().Items(ui.Center).Gap(compactGap).Children(func() {
			ui.Text(c, cat.MetricNetwork).
				FontSize(tileTitleFontSize).
				Bold().
				Color(theme.TextPrimary).
				Shrink(0)

			ui.Spacer(c)

			if p.netIfaceText != "" {
				ui.Text(c, p.netIfaceText).
					FontSize(theme.CaptionFontSize).
					Color(theme.TextMuted).
					Shrink(1).
					Ellipsis()
			}
		})

		ui.Column(c).FillWidth().Gap(compactGap).Children(func() {
			ui.Text(c, p.netDownText).
				FontSize(theme.TitleFontSize).
				Bold().
				Mono().
				Color(theme.AccentDownload).
				Ellipsis()

			ui.Text(c, p.netUpText).
				FontSize(theme.BodyFontSize).
				Bold().
				Mono().
				Color(theme.AccentUpload).
				Ellipsis()
		})

		ui.Spacer(c)
		renderHairline(c)

		ipColor := theme.TextSecondary
		if !p.netOnline {
			ipColor = theme.TextMuted
		}
		ui.Text(c, p.netIPText).
			FontSize(theme.CaptionFontSize).
			Mono().
			Color(ipColor).
			Ellipsis()
	}).Clicked() {
		p.SetTab(TabNet)
	}
}

func (p *Panel) renderOverviewDiskTile(c ui.C) {
	cat := p.catalog()
	if clickableDualTile(c, cat.OpenDiskTab, func() {
		ui.Row(c).FillWidth().Items(ui.Baseline).Children(func() {
			ui.Text(c, cat.MetricDisk).
				FontSize(tileTitleFontSize).
				Bold().
				Color(theme.TextPrimary)

			ui.Spacer(c)

			ui.Text(c, p.diskPercentText).
				FontSize(theme.TitleFontSize).
				Bold().
				Mono().
				Color(p.diskHeroColor)
		})

		ui.Column(c).FillWidth().Gap(compactGap).Children(func() {
			diskProgressBar(c, cat.ProgressDiskUsage, p.diskPercent/100, p.diskLevel)
			ui.Text(c, p.diskFreeShortText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(theme.TextMuted).
				Ellipsis()
		})

		ui.Spacer(c)
		renderHairline(c)

		ui.Column(c).FillWidth().Gap(tightGap).Children(func() {
			ui.Text(c, p.diskReadText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(theme.TextSecondary).
				Ellipsis()

			ui.Text(c, p.diskWriteText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(theme.TextMuted).
				Ellipsis()
		})
	}).Clicked() {
		p.SetTab(TabDisk)
	}
}

func (p *Panel) renderCPUTab(c ui.C) {
	cat := p.catalog()
	panelCard(c, func() {
		ui.Row(c).FillWidth().Items(ui.Baseline).Gap(theme.ItemGap).Children(func() {
			ui.Text(c, cat.MetricCPU).
				FontSize(tileTitleFontSize).
				Bold().
				Color(theme.TextPrimary)

			if p.cpuCoresText != "" {
				ui.Text(c, p.cpuCoresText).
					FontSize(theme.CaptionFontSize).
					Color(theme.TextMuted).
					Mono()
			}

			ui.Spacer(c)

			ui.Text(c, p.cpuPercent1DP).
				FontSize(theme.MetricFontSize).
				Bold().
				Mono().
				Color(p.cpuHeroColor1DP)
		})

		chart.View(c, cat.ChartCPUHistory, p.cpuChart).
			FillWidth().
			Height(cpuDetailChartHeight)

		if p.coreBarCount > 0 {
			p.renderCoreBars(c, coreBarTallHeight)
		}
	})

	p.renderProcessTile(c, cat.ProcessUnitCPU, p.cpuProcs[:p.cpuProcCount], theme.LoadNormalColor, theme.AccentUpload, true)
}

func (p *Panel) renderGPUTab(c ui.C) {
	cat := p.catalog()
	if !p.gpuAvailable {
		growingCard(c, func() {
			ui.Text(c, cat.MetricGPU).
				FontSize(tileTitleFontSize).
				Bold().
				Color(theme.TextPrimary)

			ui.Column(c).FillWidth().Grow(1).Justify(ui.Center).Items(ui.Center).Children(func() {
				ui.Text(c, cat.GPUUnavailable).
					FontSize(rowTextFontSize).
					Color(theme.TextMuted)
			})
		})
		return
	}

	panelCard(c, func() {
		ui.Row(c).FillWidth().Items(ui.Baseline).Gap(compactGap).Children(func() {
			ui.Text(c, cat.MetricGPU).
				FontSize(tileTitleFontSize).
				Bold().
				Color(theme.TextPrimary).
				Shrink(0)

			if p.gpuTypeText != "" {
				ui.Text(c, p.gpuTypeText).
					FontSize(theme.CaptionFontSize).
					Color(theme.TextMuted).
					Shrink(1).
					Ellipsis()
			}

			ui.Spacer(c)

			ui.Text(c, p.gpuPercent1DP).
				FontSize(theme.MetricFontSize).
				Bold().
				Mono().
				Color(p.gpuHeroColor1DP).
				Shrink(0)
		})

		if p.gpuAdapterCount > 1 || p.pinnedGPU != "" {
			prevGPU := p.selectedGPU
			changed := ui.Select(
				c.Key("gpu-adapter"),
				&p.selectedGPU,
				p.gpuChoicesBuf[:p.gpuChoiceCount],
				p.gpuLabelFn,
			).
				FillWidth().
				Label(cat.SettingsGPUAdapterLabel).
				Changed()
			if changed || p.selectedGPU != prevGPU {
				p.selectGPUFromUI(p.selectedGPU)
			}
		} else {
			ui.Text(c, p.gpuNameText).
				FontSize(theme.CaptionFontSize).
				Color(theme.TextSecondary).
				Ellipsis()
		}

		chart.View(c, cat.ChartGPUHistory, p.gpuChart).
			FillWidth().
			Height(gpuDetailChartHeight)
	})

	growingCard(c, func() {
		ui.Text(c, cat.SectionGPUDetails).
			FontSize(tileTitleFontSize).
			Bold().
			Color(theme.TextPrimary)

		if p.gpuHasDedicatedVRAM {
			gpuProgressBar(c, cat.ProgressVRAMUsage, p.gpuVRAMPercent/100, p.gpuVRAMLevel)
		}

		ui.Column(c).FillWidth().Children(func() {
			renderDetailRow(c, cat.RowGPUAdapter, p.gpuNameText, true)
			memLabel := cat.RowGPUMemory
			if p.gpuHasDedicatedVRAM {
				memLabel = cat.RowVRAM
			}
			renderDetailRow(c, memLabel, p.gpuVRAMText, p.gpuHasShared)
			if p.gpuHasShared {
				renderDetailRow(c, cat.RowSharedMemory, p.gpuSharedText, false)
			}
		})
	})
}

func (p *Panel) renderMemTab(c ui.C) {
	cat := p.catalog()
	panelCard(c, func() {
		ui.Row(c).FillWidth().Items(ui.Baseline).Children(func() {
			ui.Text(c, cat.MetricMemory).
				FontSize(tileTitleFontSize).
				Bold().
				Color(theme.TextPrimary)

			ui.Spacer(c)

			ui.Text(c, p.memPercent1DP).
				FontSize(theme.MetricFontSize).
				Bold().
				Mono().
				Color(p.memHeroColor1DP)
		})

		chart.View(c, cat.ChartMemoryHistory, p.memChart).
			FillWidth().
			Height(memDetailChartHeight)

		ui.Row(c).FillWidth().Items(ui.Center).Gap(theme.ItemGap).Children(func() {
			ui.Text(c, p.memOfText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(theme.TextSecondary).
				Shrink(0).
				Ellipsis()

			ui.Spacer(c)

			ui.Text(c, p.memFreeSwapText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(theme.TextMuted).
				Shrink(1).
				Ellipsis()
		})
	})

	p.renderProcessTile(c, cat.ProcessUnitMemory, p.memProcs[:p.memProcCount], theme.AccentMemory, theme.AccentMemory, false)
}

func (p *Panel) renderNetTab(c ui.C) {
	cat := p.catalog()
	panelCard(c, func() {
		ui.Row(c).FillWidth().Items(ui.Center).Gap(compactGap).Children(func() {
			ui.Text(c, cat.MetricNetwork).
				FontSize(tileTitleFontSize).
				Bold().
				Color(theme.TextPrimary).
				Shrink(0)

			ui.Spacer(c)

			statusCol := theme.TextMuted
			if p.netOnline {
				statusCol = theme.AccentDownload
			} else if p.netPinnedOffline {
				statusCol = theme.LoadWarningColor
			}
			ui.Text(c, p.netStatusText).
				FontSize(theme.CaptionFontSize).
				Color(statusCol).
				Shrink(1).
				Ellipsis()
		})

		// Compact inline adapter selector + B/s | bps toggle.
		ui.Row(c).FillWidth().Items(ui.Center).Gap(compactGap).Children(func() {
			prevNIC := p.selectedNIC
			changed := ui.Select(
				c.Key("net-adapter"),
				&p.selectedNIC,
				p.netAdapterChoicesBuf[:p.netAdapterChoiceCount],
				p.adapterLabelFn,
			).
				Grow(1).
				Label(cat.SettingsNetAdapterLabel).
				Changed()
			if changed || p.selectedNIC != prevNIC {
				p.selectNICFromUI(p.selectedNIC)
			}

			p.renderNetUnitToggle(c)
		})

		if p.netPinnedOffline {
			ui.Row(c).
				FillWidth().
				PadX(8).
				PadY(5).
				Gap(compactGap).
				Items(ui.Center).
				Radius(segItemRadius).
				Background(warnBannerBg).
				Border(theme.BorderWidth, warnBannerBdr).
				Children(func() {
					ui.Text(c, cat.NetPinnedOffline).
						FontSize(theme.CaptionFontSize).
						Color(theme.LoadWarningColor).
						Grow(1).
						Shrink(1).
						Ellipsis()

					if pillGhostButton(c, cat.NetSwitchToAuto, cat.NetSwitchToAuto).Clicked() {
						p.selectNICFromUI("")
					}
				})
		}

		ui.Row(c).FillWidth().Items(ui.Baseline).Gap(theme.SectionGap).Children(func() {
			ui.Column(c).Basis(0).Grow(1).Gap(tightGap).Children(func() {
				ui.Text(c, cat.SeriesDownload).
					FontSize(theme.CaptionFontSize).
					Color(theme.TextMuted)
				ui.Text(c, p.netDownText).
					FontSize(midMetricFontSize).
					Bold().
					Mono().
					Color(theme.AccentDownload).
					Ellipsis()
			})

			ui.Column(c).Basis(0).Grow(1).Items(ui.End).Gap(tightGap).Children(func() {
				ui.Text(c, cat.SeriesUpload).
					FontSize(theme.CaptionFontSize).
					Color(theme.TextMuted)
				ui.Text(c, p.netUpText).
					FontSize(midMetricFontSize).
					Bold().
					Mono().
					Color(theme.AccentUpload).
					Ellipsis()
			})
		})

		chart.View(c, cat.ChartNetworkHistory, p.netChart).
			FillWidth().
			Height(netDetailChartH)
	})

	growingCard(c, func() {
		ui.Text(c, cat.SectionConnection).
			FontSize(tileTitleFontSize).
			Bold().
			Color(theme.TextPrimary)

		ui.Column(c).FillWidth().Children(func() {
			renderCompactDetailRow(c, cat.RowLANAddress, p.netIPText, true)
			renderCompactDetailRow(c, cat.RowInterface, p.netIfaceRowText, true)
			renderCompactDetailRow(c, cat.RowDownloaded, p.netTotalRecvText, true)
			renderCompactDetailRow(c, cat.RowUploaded, p.netTotalSentText, false)
		})
	})
}

func (p *Panel) renderNetUnitToggle(c ui.C) {
	cat := p.catalog()
	activeUnit := p.effectiveNetUnit()
	ui.Row(c).
		Shrink(0).
		Pad(2).
		Gap(2).
		Radius(segTrackRadius).
		Background(segTrackBg).
		Border(theme.BorderWidth, segTrackBorder).
		Children(func() {
			if p.renderNetUnitPill(c, "unit-bytes", cat.NetUnitBytes, activeUnit == model.NetUnitBytes) {
				p.selectNetUnitFromUI(model.NetUnitBytes)
			}
			if p.renderNetUnitPill(c, "unit-bits", cat.NetUnitBits, activeUnit == model.NetUnitBits) {
				p.selectNetUnitFromUI(model.NetUnitBits)
			}
		})
}

func (p *Panel) renderNetUnitPill(c ui.C, key, label string, active bool) bool {
	btn := ui.ButtonBase(c.Key(key), label).
		PadX(7).
		PadY(3).
		Radius(segItemRadius).
		Tooltip(p.catalog().NetUnitToggleTooltip)
	if active {
		btn = btn.Background(segActiveBg)
	} else {
		btn = btn.Hover(ui.Look{}.Background(segHoverBg))
	}
	return btn.Children(func() {
		txt := ui.Text(c, label).FontSize(theme.CaptionFontSize).Mono()
		if active {
			txt.Bold().Color(whiteActive)
		} else {
			txt.Color(theme.TextSecondary)
		}
	}).Clicked()
}

func (p *Panel) renderDiskTab(c ui.C) {
	cat := p.catalog()
	panelCard(c, func() {
		ui.Row(c).FillWidth().Items(ui.Baseline).Gap(compactGap).Children(func() {
			ui.Text(c, cat.MetricDisk).
				FontSize(tileTitleFontSize).
				Bold().
				Color(theme.TextPrimary).
				Shrink(0)

			if p.diskPrimaryMount != "" {
				ui.Text(c, p.diskPrimaryMount).
					FontSize(theme.CaptionFontSize).
					Mono().
					Color(theme.TextMuted).
					Shrink(1).
					Ellipsis()
			}

			ui.Spacer(c)

			ui.Text(c, p.diskPercentText).
				FontSize(theme.MetricFontSize).
				Bold().
				Mono().
				Color(p.diskHeroColor).
				Shrink(0)
		})

		diskProgressBar(c, cat.ProgressDiskUsage, p.diskPercent/100, p.diskLevel)

		chartH := dualDetailChartH
		if p.diskVolumeCount > 0 {
			chartH = diskDetailChartH
		}
		chart.View(c, cat.ChartDiskHistory, p.diskChart).
			FillWidth().
			Height(chartH)

		if p.diskVolumeCount > 0 {
			ui.Column(c).FillWidth().Gap(tightGap).Children(func() {
				ui.Row(c).FillWidth().Items(ui.Center).Gap(theme.ItemGap).Children(func() {
					renderInlineStat(c, cat.RowUsed, p.diskUsedText)
					renderInlineStat(c, cat.RowFree, p.diskFreeText)
				})
				ui.Row(c).FillWidth().Items(ui.Center).Gap(theme.ItemGap).Children(func() {
					renderInlineStat(c, cat.RowRead, p.diskReadRateText)
					renderInlineStat(c, cat.RowWrite, p.diskWriteRateText)
				})
			})
		}
	})

	if p.diskVolumeCount == 0 {
		growingCard(c, func() {
			ui.Text(c, cat.SectionStorage).
				FontSize(tileTitleFontSize).
				Bold().
				Color(theme.TextPrimary)

			ui.Column(c).FillWidth().Children(func() {
				renderDetailRow(c, cat.RowUsed, p.diskUsedText, true)
				renderDetailRow(c, cat.RowFree, p.diskFreeText, true)
				renderDetailRow(c, cat.RowRead, p.diskReadRateText, true)
				renderDetailRow(c, cat.RowWrite, p.diskWriteRateText, false)
			})
		})
		return
	}

	growingCard(c, func() {
		ui.Row(c).FillWidth().Items(ui.Center).Gap(compactGap).Children(func() {
			ui.Text(c, cat.SectionVolumes).
				FontSize(tileTitleFontSize).
				Bold().
				Color(theme.TextPrimary).
				Shrink(0)

			ui.Spacer(c)

			ui.Text(c, cat.SectionStorage).
				FontSize(theme.CaptionFontSize).
				Color(theme.TextMuted).
				Shrink(1).
				Ellipsis()
		})

		if p.diskPinnedFallback {
			ui.Text(c, cat.VolumeFallbackHint).
				FontSize(theme.CaptionFontSize).
				Color(theme.LoadWarningColor).
				Ellipsis()
		}

		ui.Scroll(c).FillWidth().Grow(1).Children(func() {
			ui.Column(c).FillWidth().Gap(compactGap).Children(func() {
				for i := range p.diskVolumeCount {
					row := &p.diskVolumes[i]
					p.renderVolumeRow(c, i, row)
				}
			})
		})
	})
}

func (p *Panel) renderVolumeRow(c ui.C, idx int, row *volumeRowCache) {
	cat := p.catalog()
	btn := ui.ButtonBase(c.KeyInt(idx), row.mount).
		FillWidth().
		PadX(8).
		PadY(6).
		Radius(segTrackRadius).
		Tooltip(cat.VolumeClickHint)
	if row.isPrimary {
		btn = btn.Background(primaryRowBg).Border(theme.BorderWidth, primaryRowBdr)
	} else {
		btn = btn.Background(segHoverBg).
			Border(theme.BorderWidth, hairlineDivider).
			Hover(ui.Look{}.Background(theme.CardHoverBackground))
	}
	if btn.Children(func() {
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Row(c).FillWidth().Items(ui.Center).Gap(compactGap).Children(func() {
				ui.Text(c, row.mount).
					FontSize(rowTextFontSize).
					Bold().
					Mono().
					Color(theme.TextPrimary).
					Shrink(1).
					Ellipsis()

				if row.isPrimary {
					ui.Container(c).
						PadX(5).
						PadY(1).
						Radius(pillRadius).
						Background(primaryBadgeBg).
						Shrink(0).
						Children(func() {
							ui.Text(c, cat.VolumePrimaryBadge).
								FontSize(10).
								Bold().
								Color(whiteActive)
						})
				}

				ui.Spacer(c)

				ui.Text(c, row.percentText).
					FontSize(rowTextFontSize).
					Bold().
					Mono().
					Color(theme.HeroColorForDisplayed(row.usedPercent, 0)).
					Shrink(0)
			})

			ui.Row(c).
				FillWidth().
				Height(procBarHeight).
				Radius(pillRadius).
				Background(procBarTrackBg).
				Clip().
				Children(func() {
					if row.usedPercent > 0 {
						ui.Container(c).
							FillHeight().
							WidthPercent(row.usedPercent).
							Radius(pillRadius).
							Background(diskVolumeBarColor(row.level))
					}
				})

			ui.Text(c, row.detailText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(theme.TextMuted).
				Ellipsis()
		})
	}).Clicked() {
		p.selectPrimaryVolumeFromUI(row.mount)
	}
}

func diskVolumeBarColor(level theme.LoadLevel) ui.Color {
	switch level {
	case theme.LoadWarning:
		return theme.LoadWarningColor
	case theme.LoadCritical:
		return theme.LoadCriticalColor
	default:
		return theme.AccentDisk
	}
}

func renderInlineStat(c ui.C, key, val string) {
	ui.Row(c).Basis(0).Grow(1).Items(ui.Center).Gap(4).Children(func() {
		ui.Text(c, key).
			FontSize(theme.CaptionFontSize).
			Color(theme.TextMuted).
			Shrink(0)

		ui.Spacer(c)

		ui.Text(c, val).
			FontSize(theme.CaptionFontSize).
			Mono().
			Color(theme.TextSecondary).
			Shrink(1).
			Ellipsis()
	})
}

func renderCompactDetailRow(c ui.C, key, val string, withDivider bool) {
	ui.Row(c).FillWidth().Items(ui.Center).Gap(theme.ItemGap).PadY(4).Children(func() {
		ui.Text(c, key).
			FontSize(rowTextFontSize).
			Color(theme.TextSecondary).
			Shrink(0)

		ui.Spacer(c)

		ui.Text(c, val).
			FontSize(rowTextFontSize).
			Mono().
			Color(theme.TextPrimary).
			Shrink(1).
			Ellipsis()
	})
	if withDivider {
		renderHairline(c)
	}
}

func (p *Panel) renderProcessTile(c ui.C, unitLabel string, rows []processRowCache, barColor, topValColor ui.Color, forCPU bool) {
	cat := p.catalog()
	growingCard(c, func() {
		ui.Row(c).FillWidth().Items(ui.Center).Children(func() {
			ui.Text(c, cat.SectionTopProcesses).
				FontSize(tileTitleFontSize).
				Bold().
				Color(theme.TextPrimary)

			ui.Spacer(c)

			ui.Text(c, unitLabel).
				FontSize(theme.CaptionFontSize).
				Color(theme.TextMuted)
		})

		if p.procUnavailable || !p.hasProcesses || (forCPU && !p.procCPUReady) || len(rows) == 0 {
			var msg string
			switch {
			case p.procUnavailable:
				msg = cat.ProcessUnavailable
			case !p.hasProcesses:
				msg = cat.ProcessLoading
			case forCPU && !p.procCPUReady:
				msg = cat.ProcessMeasuring
			default:
				msg = cat.ProcessEmpty
			}
			ui.Column(c).FillWidth().Grow(1).Justify(ui.Center).Items(ui.Center).Children(func() {
				ui.Text(c, msg).
					FontSize(rowTextFontSize).
					Color(theme.TextMuted)
			})
			return
		}

		ui.Column(c).FillWidth().Children(func() {
			for i := range rows {
				row := &rows[i]
				valColor := theme.TextPrimary
				if i < 2 {
					valColor = topValColor
				} else if i == len(rows)-1 {
					valColor = theme.TextSecondary
				}

				ui.Column(c.KeyInt(i)).FillWidth().PadY(5).Gap(4).Children(func() {
					ui.Row(c).FillWidth().Items(ui.Center).Gap(theme.ItemGap).Children(func() {
						ui.Text(c, row.name).
							FontSize(rowTextFontSize).
							Color(theme.TextPrimary).
							Grow(1).
							Ellipsis()

						ui.Text(c, row.valText).
							FontSize(rowTextFontSize).
							Bold().
							Mono().
							Color(valColor)
					})

					ui.Row(c).
						FillWidth().
						Height(procBarHeight).
						Radius(pillRadius).
						Background(procBarTrackBg).
						Clip().
						Children(func() {
							if row.barPercent > 0 {
								ui.Container(c).
									FillHeight().
									WidthPercent(row.barPercent).
									Radius(pillRadius).
									Background(barColor)
							}
						})
				})

				if i < len(rows)-1 {
					renderHairline(c)
				}
			}
		})
	})
}

func renderDetailRow(c ui.C, key, val string, withDivider bool) {
	ui.Row(c).FillWidth().Items(ui.Center).Gap(theme.ItemGap).PadY(7).Children(func() {
		ui.Text(c, key).
			FontSize(rowTextFontSize).
			Color(theme.TextSecondary).
			Shrink(0)

		ui.Spacer(c)

		ui.Text(c, val).
			FontSize(rowTextFontSize).
			Mono().
			Color(theme.TextPrimary).
			Shrink(1).
			Ellipsis()
	})
	if withDivider {
		renderHairline(c)
	}
}

func diskProgressBar(c ui.C, label string, fraction float32, level theme.LoadLevel) ui.Box {
	bar := ui.Progress(c, fraction).
		Label(label).
		FillWidth().
		Height(theme.ProgressTrackHeight)
	switch level {
	case theme.LoadWarning:
		return bar.Status(ui.StatusWarning)
	case theme.LoadCritical:
		return bar.Status(ui.StatusDanger)
	default:
		return bar.Status(ui.StatusDefault)
	}
}

func gpuProgressBar(c ui.C, label string, fraction float32, level theme.LoadLevel) ui.Box {
	bar := ui.Progress(c, fraction).
		Label(label).
		FillWidth().
		Height(theme.ProgressTrackHeight)
	switch level {
	case theme.LoadWarning:
		return bar.Status(ui.StatusWarning)
	case theme.LoadCritical:
		return bar.Status(ui.StatusDanger)
	default:
		return bar.Status(ui.StatusDefault)
	}
}

func renderHairline(c ui.C) {
	ui.Container(c).FillWidth().Height(1).Background(hairlineDivider)
}

func (p *Panel) renderCoreBars(c ui.C, barHeight float32) {
	n := p.coreBarCount
	gap := coreBarGapNormal
	if n >= coreBarDenseFrom {
		gap = coreBarGapDense
	}

	ui.Row(c).FillWidth().Height(barHeight).Gap(gap).Items(ui.End).Children(func() {
		for i := range n {
			pct := p.coreBars[i]
			fillH := coreBarFillHeight(pct, barHeight)
			ui.Column(c.KeyInt(i)).
				Basis(0).
				Grow(1).
				Height(barHeight).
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

func panelCard(c ui.C, body func()) ui.Box {
	return ui.Column(c).
		FillWidth().
		PadX(tilePadX).
		PadY(tilePadY).
		Gap(theme.ItemGap).
		Radius(theme.CardRadius).
		Background(theme.CardBackground).
		Border(theme.BorderWidth, theme.BorderSubtle).
		Children(body)
}

func growingCard(c ui.C, body func()) ui.Box {
	return ui.Column(c).
		FillWidth().
		Grow(1).
		PadX(tilePadX).
		PadY(tilePadY).
		Gap(theme.ItemGap).
		Radius(theme.CardRadius).
		Background(theme.CardBackground).
		Border(theme.BorderWidth, theme.BorderSubtle).
		Clip().
		Children(body)
}

func clickableTile(c ui.C, label string, body func()) ui.Box {
	var hit ui.Box
	ui.Stack(c).FillWidth().Children(func() {
		panelCard(c, body)
		hit = ui.ButtonBase(c, label).
			Fill().
			Radius(theme.CardRadius).
			Hover(ui.Look{}.Background(ui.RGBA(255, 255, 255, 0.045)))
	})
	return hit
}

func clickableHalfTile(c ui.C, label string, body func()) ui.Box {
	var hit ui.Box
	ui.Stack(c).Basis(0).Grow(1).Children(func() {
		ui.Column(c).
			FillWidth().
			PadX(tilePadX).
			PadY(8).
			Gap(4).
			Radius(theme.CardRadius).
			Background(theme.CardBackground).
			Border(theme.BorderWidth, theme.BorderSubtle).
			Children(body)
		hit = ui.ButtonBase(c, label).
			Fill().
			Radius(theme.CardRadius).
			Hover(ui.Look{}.Background(ui.RGBA(255, 255, 255, 0.045)))
	})
	return hit
}

func clickableDualTile(c ui.C, label string, body func()) ui.Box {
	var hit ui.Box
	ui.Stack(c).Basis(0).Grow(1).FillHeight().Children(func() {
		ui.Column(c).
			Fill().
			PadX(tilePadX).
			PadY(tilePadY).
			Gap(theme.ItemGap).
			Radius(theme.CardRadius).
			Background(theme.CardBackground).
			Border(theme.BorderWidth, theme.BorderSubtle).
			Clip().
			Children(body)
		hit = ui.ButtonBase(c, label).
			Fill().
			Radius(theme.CardRadius).
			Hover(ui.Look{}.Background(ui.RGBA(255, 255, 255, 0.045)))
	})
	return hit
}

func memProgressStatus(level theme.LoadLevel) ui.Status {
	switch level {
	case theme.LoadWarning:
		return ui.StatusWarning
	case theme.LoadCritical:
		return ui.StatusDanger
	default:
		return ui.StatusSuccess
	}
}

// aggregateCoreBars populates dst with up to maxDisplayedCores bar percentages
// and returns the active bar count.
func aggregateCoreBars(dst *[maxDisplayedCores]float32, cores []float32) int {
	n := len(cores)
	if n == 0 {
		return 0
	}
	if n <= maxDisplayedCores {
		for i, pct := range cores {
			dst[i] = collector.ClampPercent(pct)
		}
		return n
	}
	for b := range maxDisplayedCores {
		start := (b * n) / maxDisplayedCores
		end := ((b + 1) * n) / maxDisplayedCores
		peak := collector.ClampPercent(cores[start])
		for i := start + 1; i < end; i++ {
			peak = max(peak, collector.ClampPercent(cores[i]))
		}
		dst[b] = peak
	}
	return maxDisplayedCores
}

func coreBarFillHeight(pct, maxHeight float32) float32 {
	clamped := collector.ClampPercent(pct)
	if clamped <= 0 {
		return 0
	}
	return max(coreBarMinFill, maxHeight*(clamped/100))
}
