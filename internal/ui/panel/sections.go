package panel

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/chart"

	"murmur/internal/collector"
	"murmur/internal/model"
	"murmur/internal/ui/theme"
)

const (
	coreBarOverviewHeight  float32 = 12
	coreBarTallHeight      float32 = 20
	coreBarMinFill         float32 = 2
	coreBarRadius          float32 = 3
	coreBarDenseFrom               = 17
	coreBarGapNormal       float32 = 3
	coreBarGapDense        float32 = 2
	compactGap             float32 = 5
	tightGap               float32 = 3
	tilePadX               float32 = 13
	tilePadY               float32 = 10
	overviewTilePadY       float32 = 7
	overviewTileGap        float32 = 4
	stripPadY              float32 = 5
	segTrackRadius         float32 = 10
	netUnitTrackRadius     float32 = 9
	segItemRadius          float32 = 6
	pillRadius             float32 = 999
	overviewChartHeight    float32 = 34
	overviewChartCompactH  float32 = 26
	cpuDetailChartHeight   float32 = 78
	gpuDetailChartHeight   float32 = 78
	gpuDetailCompactChartH float32 = 46
	memDetailChartHeight   float32 = 64
	dualDetailChartH       float32 = 92
	netDetailChartH        float32 = 68
	diskDetailChartH       float32 = 64
	procBarHeight          float32 = 3
	engineBarHeight        float32 = 3
	midMetricFontSize      float32 = 18
	tileTitleFontSize      float32 = 13
	rowTextFontSize        float32 = 12
)

func (p *Panel) renderHeader(c ui.C) {
	cat := p.catalog()
	ui.Row(c).FillWidth().Items(ui.Center).Gap(compactGap).Children(func() {
		ui.Row(c).Grow(1).Items(ui.Center).Gap(6).Clip().Children(func() {
			if p.appIcon.Width > 0 && len(p.appIcon.Pix) > 0 {
				ui.Image(c, p.appIcon).
					Size(20, 20).
					Radius(5).
					Shrink(0)
			}

			ui.Text(c, cat.AppName).
				FontSize(theme.TitleFontSize).
				Bold().
				Color(p.pal.TextPrimary).
				Shrink(0)

			ui.Container(c).
				Size(6, 6).
				Radius(3).
				Background(p.pal.OnlineDot).
				Shrink(0)

			ui.Text(c, p.uptimeText).
				FontSize(theme.CaptionFontSize).
				Color(p.pal.TextMuted).
				Mono().
				Grow(1).
				Shrink(1).
				Ellipsis()
		})

		if p.pillGhostButtonWithIcon(c, theme.IconSettings, cat.PanelSettingsButton, cat.PanelSettingsTooltip).Clicked() {
			if p.actions.OnOpenSettings != nil {
				p.actions.OnOpenSettings()
			}
		}
	})
}

func (p *Panel) pillGhostButton(c ui.C, label, tooltip string) ui.Box {
	return ui.ButtonBase(c, label).
		MinHeight(24).
		PadX(9).
		PadY(3).
		Radius(pillRadius).
		Background(p.pal.PillButtonBg).
		Border(theme.BorderWidth, p.pal.BorderSubtle).
		Hover(ui.Look{}.Background(p.pal.CardHoverBackground).Border(p.pal.BorderStrong)).
		Pressed(ui.Look{}.Background(p.pal.PressedBg).Border(p.pal.BorderStrong)).
		Focus(ui.Look{}.Ring(2, p.pal.LoadNormal)).
		Transition().
		Tooltip(tooltip).
		Children(func() {
			ui.Text(c, label).
				FontSize(theme.CaptionFontSize).
				Color(p.pal.TextPrimary)
		})
}

func (p *Panel) pillGhostButtonWithIcon(c ui.C, icon gfx.Icon, label, tooltip string) ui.Box {
	return ui.ButtonBase(c, label).
		MinHeight(24).
		PadX(9).
		PadY(3).
		Radius(pillRadius).
		Background(p.pal.PillButtonBg).
		Border(theme.BorderWidth, p.pal.BorderSubtle).
		Hover(ui.Look{}.Background(p.pal.CardHoverBackground).Border(p.pal.BorderStrong)).
		Pressed(ui.Look{}.Background(p.pal.PressedBg).Border(p.pal.BorderStrong)).
		Focus(ui.Look{}.Ring(2, p.pal.LoadNormal)).
		Transition().
		Tooltip(tooltip).
		Children(func() {
			ui.Row(c).Items(ui.Center).Gap(4).Children(func() {
				ui.Icon(c, icon).
					Size(12, 12).
					Color(p.pal.TextSecondary).
					Shrink(0)
				ui.Text(c, label).
					FontSize(theme.CaptionFontSize).
					Color(p.pal.TextPrimary)
			})
		})
}

func (p *Panel) renderSegmentedBar(c ui.C) {
	prevTab := p.activeTab
	anyFocused := false
	ui.Row(c).
		FillWidth().
		Pad(3).
		Gap(2).
		Radius(segTrackRadius).
		Background(p.pal.SegTrackBg).
		Border(theme.BorderWidth, p.pal.SegTrackBorder).
		FocusGroup(ui.FocusHorizontal).
		Children(func() {
			var tabBoxes [len(allTabs)]ui.Box
			var ids [len(allTabs)]gfx.ID
			for i, tab := range allTabs {
				id := ui.ID(c.KeyInt(int(tab)))
				ids[i] = id
				label := p.tabLabel(tab)
				active := p.activeTab == tab
				btn := ui.Row(c).
					Center().
					Basis(0).
					Grow(1).
					PadY(4).
					Radius(segItemRadius).
					HitWith(id, label, gfx.HitOptions{
						Role:     gfx.RoleTab,
						Value:    label,
						Selected: active,
					}).
					Focus(ui.Look{}.Ring(2, p.pal.LoadNormal)).
					Transition()
				tabBoxes[i] = btn
				if btn.Clicked() {
					p.activeTab = tab
				}
				if st := btn.State(); st.Focused {
					anyFocused = true
					if !p.hasFocusedTab || p.lastFocusedTab != tab {
						p.hasFocusedTab = true
						p.lastFocusedTab = tab
						if st.FocusVisible {
							p.activeTab = tab
						}
					}
				}
				active = p.activeTab == tab
				if active {
					btn = btn.
						Gradient(ui.ToBottom, p.pal.SegActiveSheenTop, p.pal.SegActiveSheenBottom).
						Shadow(gfx.ShadowXS)
				} else {
					btn = btn.Hover(ui.Look{}.Background(p.pal.SegHoverBg)).
						Pressed(ui.Look{}.Background(p.pal.PressedBg))
				}
				btn.Children(func() {
					txt := ui.Text(c, label).FontSize(theme.CaptionFontSize)
					if active {
						txt.Bold().Color(p.pal.SegActiveText)
					} else {
						txt.Color(p.pal.TextSecondary)
					}
				})
			}
			for i, tab := range allTabs {
				active := tab == p.activeTab
				label := p.tabLabel(tab)
				tabBoxes[i].HitWith(ids[i], label, gfx.HitOptions{
					Role:     gfx.RoleTab,
					Value:    label,
					Selected: active,
					SkipTab:  !anyFocused && !active,
				})
			}
		})
	p.tabStripFocused = anyFocused
	if !anyFocused {
		p.hasFocusedTab = false
	}
	if p.activeTab != prevTab {
		if canvas := c.Canvas(); canvas != nil {
			canvas.RequestFrame()
		}
		if p.actions.OnTabChange != nil {
			p.actions.OnTabChange(p.activeTab)
		}
	}
}

func (p *Panel) renderAllTab(c ui.C) {
	gap := theme.SectionGap
	if p.batteryPresent {
		gap = 6
	}
	ui.Column(c).FillWidth().Grow(1).Gap(gap).Children(func() {
		p.renderOverviewCPUTile(c)
		p.renderOverviewGPUTile(c)
		p.renderOverviewMemoryStrip(c)
		ui.Row(c).FillWidth().Grow(1).Gap(theme.SectionGap).Children(func() {
			p.renderOverviewNetworkTile(c)
			p.renderOverviewDiskTile(c)
		})
		if p.batteryPresent {
			p.renderOverviewBatteryStrip(c)
		}
	})
}

func (p *Panel) overviewChartH() float32 {
	if p.batteryPresent {
		return overviewChartCompactH
	}
	return overviewChartHeight
}

func (p *Panel) renderOverviewBatteryStrip(c ui.C) {
	cat := p.catalog()
	p.applyCardSurface(
		ui.Row(c).
			FillWidth().
			PadX(tilePadX).
			PadY(stripPadY).
			Gap(8).
			Items(ui.Center).
			Radius(theme.CardRadius).
			Border(theme.BorderWidth, p.pal.BorderSubtle),
	).Children(func() {
		p.renderMetricBadge(c, theme.IconBattery, p.pal.BatteryColor(p.batteryPercent, p.batteryGreen), 22, 13)

		ui.Column(c).Shrink(0).Gap(1).Children(func() {
			ui.Text(c, cat.MetricBattery).
				FontSize(tileTitleFontSize).
				Bold().
				Color(p.pal.TextPrimary)

			ui.Text(c, p.batteryStatusText).
				FontSize(theme.CaptionFontSize).
				Color(p.batteryStatusColor)
		})

		ui.Progress(c, p.batteryPercent/100).
			Status(memProgressStatus(p.batteryLevel)).
			Basis(0).
			Grow(1).
			MinWidth(20).
			Height(theme.ProgressTrackHeight).
			Label(cat.ProgressBatteryLevel)

		ui.Column(c).Shrink(0).Items(ui.End).Gap(1).Children(func() {
			ui.Text(c, p.batteryPercentText).
				FontSize(theme.TitleFontSize).
				Bold().
				Mono().
				Color(p.batteryHeroColor)

			if p.batteryMetaText != "" {
				ui.Text(c, p.batteryMetaText).
					FontSize(theme.CaptionFontSize).
					Mono().
					Color(p.pal.TextMuted).
					Ellipsis()
			}
		})
	})
}

func (p *Panel) renderOverviewCPUTile(c ui.C) {
	cat := p.catalog()
	if p.clickableOverviewTile(c, cat.OpenCPUTab, func() {
		ui.Row(c).FillWidth().Items(ui.Center).Gap(theme.ItemGap).Children(func() {
			p.renderMetricBadge(c, theme.IconCPU, p.cpuChartColor, 22, 13)

			ui.Text(c, cat.MetricCPU).
				FontSize(tileTitleFontSize).
				Bold().
				Color(p.pal.TextPrimary)

			if p.cpuCoresText != "" {
				ui.Text(c, p.cpuCoresText).
					FontSize(theme.CaptionFontSize).
					Color(p.pal.TextMuted).
					Mono()
			}

			ui.Spacer(c)

			ui.Text(c, p.cpuPercentText).
				FontSize(theme.MetricFontSize).
				Bold().
				Mono().
				Color(p.cpuHeroColor)

			p.renderChevron(c)
		})

		ui.Slot(c).
			FillWidth().
			Height(p.overviewChartH()).
			Draw(p.drawCPUChartFn)

		if p.coreBarCount > 0 {
			p.renderCoreBars(c, coreBarOverviewHeight)
		}
	}).Clicked() {
		p.SetTab(TabCPU)
	}
}

func (p *Panel) renderOverviewMemoryStrip(c ui.C) {
	cat := p.catalog()
	if p.clickableStrip(c, cat.OpenMemTab, func() {
		ringCtx := c.Key("overview-mem-ring")
		ui.Stack(ringCtx).
			Size(36, 36).
			Shrink(0).
			HitWith(ui.ID(ringCtx), cat.ProgressMemoryUsage, gfx.HitOptions{
				Role:      gfx.RoleProgressBar,
				SkipFocus: true,
				Range:     gfx.ValueRange{Min: 0, Max: 100, Set: true, Now: float64(p.memPercent)},
			}).
			Children(func() {
				ui.Slot(ringCtx).Fill().Draw(p.drawOverviewMemRingFn)
				ui.Row(ringCtx).Fill().Items(ui.Center).Justify(ui.Center).Children(func() {
					ui.Icon(ringCtx, theme.IconMemory).
						Size(14, 14).
						Color(p.memAccentColor)
				})
			})

		ui.Column(c).Grow(1).Shrink(1).Gap(1).Children(func() {
			ui.Text(c, cat.MetricMemory).
				FontSize(tileTitleFontSize).
				Bold().
				Color(p.pal.TextPrimary)

			ui.Text(c, p.memMetaText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(p.pal.TextMuted).
				Ellipsis()
		})

		ui.Row(c).Items(ui.Center).Gap(4).Shrink(0).Children(func() {
			ui.Text(c, p.memPercentText).
				FontSize(theme.TitleFontSize).
				Bold().
				Mono().
				Color(p.memHeroColor).
				Shrink(0)

			p.renderChevron(c)
		})
	}).Clicked() {
		p.SetTab(TabMem)
	}
}

func (p *Panel) renderOverviewGPUTile(c ui.C) {
	cat := p.catalog()
	if p.clickableOverviewTile(c, cat.OpenGPUTab, func() {
		ui.Row(c).FillWidth().Items(ui.Center).Gap(theme.ItemGap).Children(func() {
			p.renderMetricBadge(c, theme.IconGPU, p.gpuChartColor, 22, 13)

			ui.Text(c, cat.MetricGPU).
				FontSize(tileTitleFontSize).
				Bold().
				Color(p.pal.TextPrimary).
				Shrink(0)

			if p.gpuCoresShortText != "" {
				ui.Text(c, p.gpuCoresShortText).
					FontSize(theme.CaptionFontSize).
					Color(p.pal.TextMuted).
					Mono().
					Shrink(0)
			}

			nameCol := p.pal.TextSecondary
			if !p.gpuAvailable {
				nameCol = p.pal.TextMuted
			}
			ui.Text(c, p.gpuNameText).
				FontSize(theme.CaptionFontSize).
				Color(nameCol).
				Grow(1).
				Shrink(1).
				Ellipsis()

			ui.Text(c, p.gpuPercentText).
				FontSize(theme.MetricFontSize).
				Bold().
				Mono().
				Color(p.gpuHeroColor).
				Shrink(0)

			p.renderChevron(c)
		})

		ui.Slot(c).
			FillWidth().
			Height(p.overviewChartH()).
			Draw(p.drawGPUChartFn)

		if p.gpuEngineCount > 0 {
			p.renderGPUEngineBars(c)
		}

		p.renderHairline(c)

		ui.Row(c).FillWidth().Items(ui.Center).Gap(theme.ItemGap).Children(func() {
			switch {
			case p.gpuAvailable && p.gpuHasDedicatedVRAM:
				ui.Text(c, p.gpuVRAMBadgeText).
					FontSize(theme.CaptionFontSize).
					Bold().
					Mono().
					Color(p.gpuVRAMBarColor).
					Shrink(0)

				p.renderVRAMTrackBar(c, cat.ProgressVRAMUsage, p.gpuVRAMPercent, p.gpuVRAMBarColor, true)

				ui.Text(c, p.gpuVRAMText).
					FontSize(theme.CaptionFontSize).
					Mono().
					Color(p.pal.TextSecondary).
					Shrink(0)

			case p.gpuAvailable:
				ui.Text(c, cat.RowUnifiedGPUMem).
					FontSize(theme.CaptionFontSize).
					Color(p.pal.TextMuted).
					Shrink(0)

				ui.Spacer(c)

				ui.Text(c, p.gpuVRAMText).
					FontSize(theme.CaptionFontSize).
					Mono().
					Color(p.pal.TextSecondary).
					Shrink(0)

			default:
				ui.Text(c, cat.RowVRAM).
					FontSize(theme.CaptionFontSize).
					Color(p.pal.TextMuted).
					Shrink(0)

				ui.Spacer(c)

				ui.Text(c, dashPlaceholder).
					FontSize(theme.CaptionFontSize).
					Mono().
					Color(p.pal.TextMuted).
					Shrink(0)
			}
		})
	}).Clicked() {
		p.SetTab(TabGPU)
	}
}

func (p *Panel) renderGPUEngineBars(c ui.C) {
	ui.Row(c).FillWidth().Gap(theme.ItemGap).Children(func() {
		for i := range p.gpuEngineCount {
			eng := &p.gpuEngines[i]
			ui.Column(c.KeyInt(i)).Basis(0).Grow(1).Gap(2).Children(func() {
				ui.Row(c).FillWidth().Items(ui.Center).Gap(2).Children(func() {
					ui.Text(c, eng.label).
						FontSize(theme.CaptionFontSize).
						Color(p.pal.TextMuted).
						Shrink(1).
						Ellipsis()

					ui.Spacer(c)

					ui.Text(c, eng.pctText).
						FontSize(theme.CaptionFontSize).
						Mono().
						Color(p.pal.TextSecondary).
						Shrink(0)
				})

				ui.Row(c).
					FillWidth().
					Height(engineBarHeight).
					Radius(pillRadius).
					Background(p.pal.TrackBackground).
					Clip().
					Children(func() {
						if eng.percent >= 0.5 {
							ui.Container(c).
								FillHeight().
								WidthPercent(max(eng.percent, 2)).
								Radius(pillRadius).
								Background(eng.color)
						}
					})
			})
		}
	})
}

func (p *Panel) renderVRAMTrackBar(c ui.C, label string, pct float32, fillColor ui.Color, grow bool) {
	barCtx := c.Key("vram-bar")
	track := ui.Row(barCtx).
		Height(theme.ProgressTrackHeight).
		Radius(pillRadius).
		Background(p.pal.TrackBackground).
		Clip().
		HitWith(ui.ID(barCtx), label, gfx.HitOptions{
			Role:      gfx.RoleProgressBar,
			SkipFocus: true,
			Range:     gfx.ValueRange{Min: 0, Max: 100, Set: true, Now: float64(pct)},
		})
	if grow {
		track = track.Grow(1).MinWidth(32)
	} else {
		track = track.FillWidth()
	}
	track.Children(func() {
		if pct >= 0.5 {
			ui.Container(barCtx).
				FillHeight().
				WidthPercent(max(pct, 2)).
				Radius(pillRadius).
				Background(fillColor)
		}
	})
}

func (p *Panel) renderOverviewNetworkTile(c ui.C) {
	cat := p.catalog()
	if p.clickableDualTile(c, cat.OpenNetTab, func() {
		ui.Row(c).FillWidth().Items(ui.Center).Gap(compactGap).Children(func() {
			p.renderMetricBadge(c, theme.IconNetwork, p.pal.AccentDownload, 20, 12)

			ui.Text(c, cat.MetricNetwork).
				FontSize(tileTitleFontSize).
				Bold().
				Color(p.pal.TextPrimary).
				Shrink(0)

			ui.Spacer(c)

			if p.netIfaceText != "" {
				ui.Text(c, p.netIfaceText).
					FontSize(theme.CaptionFontSize).
					Color(p.pal.TextMuted).
					Shrink(1).
					Ellipsis()
			}

			p.renderChevron(c)
		})

		ui.Column(c).FillWidth().Gap(compactGap).Children(func() {
			ui.Row(c).
				FillWidth().
				PadX(7).
				PadY(3).
				Radius(7).
				Background(p.pal.PillDownloadBg).
				Items(ui.Center).
				Children(func() {
					ui.Text(c, p.netDownText).
						FontSize(theme.BodyFontSize).
						Bold().
						Mono().
						Color(p.pal.AccentDownload).
						Ellipsis()
				})

			ui.Row(c).
				FillWidth().
				PadX(7).
				PadY(3).
				Radius(7).
				Background(p.pal.PillUploadBg).
				Items(ui.Center).
				Children(func() {
					ui.Text(c, p.netUpText).
						FontSize(theme.CaptionFontSize).
						Bold().
						Mono().
						Color(p.pal.AccentUpload).
						Ellipsis()
				})
		})

		ui.Spacer(c)
		p.renderHairline(c)

		ipColor := p.pal.TextSecondary
		if !p.netOnline {
			ipColor = p.pal.TextMuted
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
	diskAccent := p.diskVolumeBarColor(p.diskLevel)
	if p.clickableDualTile(c, cat.OpenDiskTab, func() {
		ui.Row(c).FillWidth().Items(ui.Center).Gap(compactGap).Children(func() {
			p.renderMetricBadge(c, theme.IconDisk, diskAccent, 20, 12)

			ui.Text(c, cat.MetricDisk).
				FontSize(tileTitleFontSize).
				Bold().
				Color(p.pal.TextPrimary).
				Shrink(0)

			ui.Spacer(c)

			p.renderChevron(c)
		})

		ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
			ringCtx := c.Key("overview-disk-ring")
			ui.Stack(ringCtx).
				Size(32, 32).
				Shrink(0).
				HitWith(ui.ID(ringCtx), cat.ProgressDiskUsage, gfx.HitOptions{
					Role:      gfx.RoleProgressBar,
					SkipFocus: true,
					Range:     gfx.ValueRange{Min: 0, Max: 100, Set: true, Now: float64(p.diskPercent)},
				}).
				Children(func() {
					ui.Slot(ringCtx).Fill().Draw(p.drawOverviewDiskRingFn)
					ui.Row(ringCtx).Fill().Items(ui.Center).Justify(ui.Center).Children(func() {
						ui.Icon(ringCtx, theme.IconDisk).
							Size(12, 12).
							Color(diskAccent)
					})
				})

			ui.Column(c).Grow(1).Shrink(1).Gap(1).Children(func() {
				ui.Text(c, p.diskPercentText).
					FontSize(theme.TitleFontSize).
					Bold().
					Mono().
					Color(p.diskHeroColor).
					Shrink(0)

				ui.Text(c, p.diskFreeShortText).
					FontSize(theme.CaptionFontSize).
					Mono().
					Color(p.pal.TextMuted).
					Ellipsis()
			})
		})

		ui.Spacer(c)
		p.renderHairline(c)

		ui.Column(c).FillWidth().Gap(tightGap).Children(func() {
			ui.Text(c, p.diskReadText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(p.pal.TextSecondary).
				Ellipsis()

			ui.Text(c, p.diskWriteText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(p.pal.TextMuted).
				Ellipsis()
		})
	}).Clicked() {
		p.SetTab(TabDisk)
	}
}

func (p *Panel) renderCPUTab(c ui.C) {
	cat := p.catalog()
	p.panelCard(c, func() {
		ui.Row(c).FillWidth().Items(ui.Center).Gap(theme.ItemGap).Children(func() {
			p.renderMetricBadge(c, theme.IconCPU, p.cpuChartColor, 22, 13)

			ui.Text(c, cat.MetricCPU).
				FontSize(tileTitleFontSize).
				Bold().
				Color(p.pal.TextPrimary)

			if p.cpuCoresText != "" {
				ui.Text(c, p.cpuCoresText).
					FontSize(theme.CaptionFontSize).
					Color(p.pal.TextMuted).
					Mono()
			}

			ui.Spacer(c)

			ui.Text(c, p.cpuPercent1DP).
				FontSize(theme.MetricFontSize).
				Bold().
				Mono().
				Color(p.cpuHeroColor1DP)
		})

		p.renderDetailChart(c, cat.ChartCPUHistory, p.cpuChart, cpuDetailChartHeight)

		if p.coreBarCount > 0 {
			p.renderCoreBars(c, coreBarTallHeight)
		}
	})

	p.renderProcessTile(c, cat.ProcessUnitCPU, p.cpuProcs[:p.cpuProcCount], p.pal.LoadNormal, p.pal.AccentUpload, true)
}

func (p *Panel) renderGPUTab(c ui.C) {
	cat := p.catalog()
	if !p.gpuAvailable {
		p.growingCard(c, func() {
			ui.Row(c).FillWidth().Items(ui.Center).Gap(compactGap).Children(func() {
				p.renderMetricBadge(c, theme.IconGPU, p.gpuChartColor, 22, 13)

				ui.Text(c, cat.MetricGPU).
					FontSize(tileTitleFontSize).
					Bold().
					Color(p.pal.TextPrimary)
			})

			ui.Column(c).FillWidth().Grow(1).Justify(ui.Center).Items(ui.Center).Children(func() {
				ui.Text(c, cat.GPUUnavailable).
					FontSize(rowTextFontSize).
					Color(p.pal.TextMuted)
			})
		})
		return
	}

	showProcs := p.gpuProcSupported || p.gpuProcCount > 0

	p.panelCard(c, func() {
		ui.Row(c).FillWidth().Items(ui.Center).Gap(compactGap).Children(func() {
			p.renderMetricBadge(c, theme.IconGPU, p.gpuChartColor, 22, 13)

			ui.Text(c, cat.MetricGPU).
				FontSize(tileTitleFontSize).
				Bold().
				Color(p.pal.TextPrimary).
				Shrink(0)

			if p.gpuCoresText != "" {
				ui.Text(c, p.gpuCoresText).
					FontSize(theme.CaptionFontSize).
					Mono().
					Color(p.pal.TextMuted).
					Shrink(0)
			}

			if p.gpuTypeText != "" {
				ui.Text(c, p.gpuTypeText).
					FontSize(theme.CaptionFontSize).
					Color(p.pal.TextMuted).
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
				Color(p.pal.TextSecondary).
				Ellipsis()
		}

		chartH := gpuDetailChartHeight
		if showProcs {
			chartH = gpuDetailCompactChartH
		}
		p.renderDetailChart(c, cat.ChartGPUHistory, p.gpuChart, chartH)

		if p.gpuEngineCount > 0 {
			p.renderGPUEngineBars(c)
		}
	})

	renderMemCardBody := func() {
		if p.gpuHasDedicatedVRAM {
			ui.Row(c).FillWidth().Items(ui.Center).Gap(compactGap).Children(func() {
				ui.Text(c, cat.RowDedicatedVRAM).
					FontSize(tileTitleFontSize).
					Bold().
					Color(p.pal.TextPrimary).
					Shrink(0)

				ui.Spacer(c)

				ui.Text(c, p.gpuVRAMText).
					FontSize(rowTextFontSize).
					Mono().
					Color(p.pal.TextSecondary).
					Shrink(1).
					Ellipsis()

				ui.Container(c).
					PadX(6).
					PadY(1).
					Radius(pillRadius).
					Background(p.pal.VRAMBadgeBg(p.gpuVRAMLevel)).
					Shrink(0).
					Children(func() {
						ui.Text(c, p.gpuVRAMPercentText).
							FontSize(theme.CaptionFontSize).
							Bold().
							Mono().
							Color(p.gpuVRAMBarColor)
					})
			})

			p.renderVRAMTrackBar(c, cat.ProgressVRAMUsage, p.gpuVRAMPercent, p.gpuVRAMBarColor, false)

			ui.Column(c).FillWidth().Children(func() {
				if p.gpuHasShared {
					p.renderCompactDetailRow(c, cat.RowSharedMemory, p.gpuSharedText, !showProcs)
				}
				if !showProcs || !p.gpuHasShared {
					p.renderCompactDetailRow(c, cat.RowGPUAdapter, p.gpuNameText, false)
				}
			})
			return
		}

		// Unified memory (e.g. Apple Silicon): show clean Adapter + Active Unified
		// detail rows without a misleading VRAM % bar or Shared Memory row.
		ui.Text(c, cat.SectionGPUDetails).
			FontSize(tileTitleFontSize).
			Bold().
			Color(p.pal.TextPrimary)

		ui.Column(c).FillWidth().Children(func() {
			if showProcs {
				p.renderCompactDetailRow(c, cat.RowGPUAdapter, p.gpuNameText, true)
				p.renderCompactDetailRow(c, cat.RowUnifiedGPUMem, p.gpuVRAMText, false)
			} else {
				p.renderDetailRow(c, cat.RowGPUAdapter, p.gpuNameText, true)
				p.renderDetailRow(c, cat.RowUnifiedGPUMem, p.gpuVRAMText, false)
			}
		})
	}

	if showProcs {
		p.compactCard(c, renderMemCardBody)
		p.renderProcessTileWithTitle(c, cat.SectionTopVRAMProcesses, cat.ProcessUnitVRAM, p.gpuProcs[:p.gpuProcCount], p.pal.AccentVRAM, p.pal.AccentVRAM, false, true)
	} else {
		p.growingCard(c, renderMemCardBody)
	}
}

func (p *Panel) renderMemTab(c ui.C) {
	cat := p.catalog()
	p.panelCard(c, func() {
		ui.Row(c).FillWidth().Items(ui.Center).Gap(theme.ItemGap).Children(func() {
			p.renderMetricBadge(c, theme.IconMemory, p.memAccentColor, 22, 13)

			ui.Text(c, cat.MetricMemory).
				FontSize(tileTitleFontSize).
				Bold().
				Color(p.pal.TextPrimary)

			ui.Spacer(c)

			ui.Text(c, p.memPercent1DP).
				FontSize(theme.MetricFontSize).
				Bold().
				Mono().
				Color(p.memHeroColor1DP)
		})

		p.renderDetailChart(c, cat.ChartMemoryHistory, p.memChart, memDetailChartHeight)

		ui.Row(c).FillWidth().Items(ui.Center).Gap(theme.ItemGap).Children(func() {
			ui.Text(c, p.memOfText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(p.pal.TextSecondary).
				Shrink(0).
				Ellipsis()

			ui.Spacer(c)

			ui.Text(c, p.memFreeSwapText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(p.pal.TextMuted).
				Shrink(1).
				Ellipsis()
		})
	})

	p.renderProcessTile(c, cat.ProcessUnitMemory, p.memProcs[:p.memProcCount], p.pal.AccentMemory, p.pal.AccentMemory, false)
}

func (p *Panel) renderNetTab(c ui.C) {
	cat := p.catalog()
	p.panelCard(c, func() {
		ui.Row(c).FillWidth().Items(ui.Center).Gap(compactGap).Children(func() {
			p.renderMetricBadge(c, theme.IconNetwork, p.pal.AccentDownload, 22, 13)

			ui.Text(c, cat.MetricNetwork).
				FontSize(tileTitleFontSize).
				Bold().
				Color(p.pal.TextPrimary).
				Shrink(0)

			ui.Spacer(c)

			statusCol := p.pal.TextMuted
			if p.netOnline {
				statusCol = p.pal.AccentDownload
			} else if p.netPinnedOffline {
				statusCol = p.pal.LoadWarning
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
				Background(p.pal.WarnBannerBg).
				Border(theme.BorderWidth, p.pal.WarnBannerBorder).
				Children(func() {
					ui.Text(c, cat.NetPinnedOffline).
						FontSize(theme.CaptionFontSize).
						Color(p.pal.LoadWarning).
						Grow(1).
						Shrink(1).
						Ellipsis()

					if p.pillGhostButton(c, cat.NetSwitchToAuto, cat.NetSwitchToAuto).Clicked() {
						p.selectNICFromUI("")
					}
				})
		}

		ui.Row(c).FillWidth().Items(ui.Baseline).Gap(theme.SectionGap).Children(func() {
			ui.Column(c).Basis(0).Grow(1).Gap(tightGap).Children(func() {
				ui.Text(c, cat.SeriesDownload).
					FontSize(theme.CaptionFontSize).
					Color(p.pal.TextMuted)
				ui.Text(c, p.netDownText).
					FontSize(midMetricFontSize).
					Bold().
					Mono().
					Color(p.pal.AccentDownload).
					Ellipsis()
			})

			ui.Column(c).Basis(0).Grow(1).Items(ui.End).Gap(tightGap).Children(func() {
				ui.Text(c, cat.SeriesUpload).
					FontSize(theme.CaptionFontSize).
					Color(p.pal.TextMuted)
				ui.Text(c, p.netUpText).
					FontSize(midMetricFontSize).
					Bold().
					Mono().
					Color(p.pal.AccentUpload).
					Ellipsis()
			})
		})

		p.renderDetailChart(c, cat.ChartNetworkHistory, p.netChart, netDetailChartH)
	})

	p.growingCard(c, func() {
		ui.Text(c, cat.SectionConnection).
			FontSize(tileTitleFontSize).
			Bold().
			Color(p.pal.TextPrimary)

		ui.Column(c).FillWidth().Children(func() {
			p.renderCompactDetailRow(c, cat.RowLANAddress, p.netIPText, true)
			p.renderCompactDetailRow(c, cat.RowInterface, p.netIfaceRowText, true)
			p.renderCompactDetailRow(c, cat.RowDownloaded, p.netTotalRecvText, true)
			p.renderCompactDetailRow(c, cat.RowUploaded, p.netTotalSentText, false)
		})
	})
}

func (p *Panel) renderNetUnitToggle(c ui.C) {
	cat := p.catalog()
	activeUnit := p.effectiveNetUnit()
	focusedIdx := -1
	ui.Row(c).
		Shrink(0).
		Pad(2).
		Gap(2).
		Radius(netUnitTrackRadius).
		Background(p.pal.SegTrackBg).
		Border(theme.BorderWidth, p.pal.SegTrackBorder).
		FocusGroup(ui.FocusHorizontal).
		Children(func() {
			units := [2]struct {
				key   string
				label string
				unit  model.NetUnit
			}{
				{key: "unit-bytes", label: cat.NetUnitBytes, unit: model.NetUnitBytes},
				{key: "unit-bits", label: cat.NetUnitBits, unit: model.NetUnitBits},
			}
			var pills [2]ui.Box
			var ids [2]gfx.ID
			for i, item := range units {
				id := ui.ID(c.Key(item.key))
				ids[i] = id
				active := activeUnit == item.unit
				btn := ui.Row(c).
					Center().
					MinHeight(24).
					PadX(7).
					PadY(3).
					Radius(segItemRadius).
					HitWith(id, item.label, gfx.HitOptions{
						Role:     gfx.RoleRadio,
						Value:    item.label,
						Checked:  active,
						Selected: active,
					}).
					Focus(ui.Look{}.Ring(2, p.pal.LoadNormal)).
					Transition().
					Tooltip(cat.NetUnitToggleTooltip)
				if st := btn.State(); st.Focused {
					focusedIdx = i
					if st.FocusVisible && p.netUnitFocusIdx >= 0 && p.netUnitFocusIdx != i {
						p.selectNetUnitFromUI(item.unit)
						activeUnit = p.effectiveNetUnit()
						active = activeUnit == item.unit
						if canvas := c.Canvas(); canvas != nil {
							canvas.RequestFrame()
						}
					}
					p.netUnitFocusIdx = i
				}
				if btn.Clicked() {
					p.selectNetUnitFromUI(item.unit)
					activeUnit = p.effectiveNetUnit()
					active = activeUnit == item.unit
				}
				if active {
					btn = btn.
						Gradient(ui.ToBottom, p.pal.SegActiveSheenTop, p.pal.SegActiveSheenBottom).
						Shadow(gfx.ShadowXS)
				} else {
					btn = btn.Hover(ui.Look{}.Background(p.pal.SegHoverBg)).
						Pressed(ui.Look{}.Background(p.pal.PressedBg))
				}
				pills[i] = btn
				btn.Children(func() {
					txt := ui.Text(c, item.label).FontSize(theme.CaptionFontSize).Mono()
					if active {
						txt.Bold().Color(p.pal.SegActiveText)
					} else {
						txt.Color(p.pal.TextSecondary)
					}
				})
			}
			for i, item := range units {
				active := activeUnit == item.unit
				pills[i].HitWith(ids[i], item.label, gfx.HitOptions{
					Role:     gfx.RoleRadio,
					Value:    item.label,
					Checked:  active,
					Selected: active,
					SkipTab:  focusedIdx < 0 && !active,
				})
			}
		})
	if focusedIdx < 0 {
		p.netUnitFocusIdx = -1
	}
}

func (p *Panel) renderDiskTab(c ui.C) {
	cat := p.catalog()
	p.panelCard(c, func() {
		ui.Row(c).FillWidth().Items(ui.Center).Gap(compactGap).Children(func() {
			p.renderMetricBadge(c, theme.IconDisk, p.diskVolumeBarColor(p.diskLevel), 22, 13)

			ui.Text(c, cat.MetricDisk).
				FontSize(tileTitleFontSize).
				Bold().
				Color(p.pal.TextPrimary).
				Shrink(0)

			if p.diskPrimaryMount != "" {
				ui.Text(c, p.diskPrimaryMount).
					FontSize(theme.CaptionFontSize).
					Mono().
					Color(p.pal.TextMuted).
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
		p.renderDetailChart(c, cat.ChartDiskHistory, p.diskChart, chartH)

		if p.diskVolumeCount > 0 {
			ui.Column(c).FillWidth().Gap(tightGap).Children(func() {
				ui.Row(c).FillWidth().Items(ui.Center).Gap(theme.ItemGap).Children(func() {
					p.renderInlineStat(c, cat.RowUsed, p.diskUsedText)
					p.renderInlineStat(c, cat.RowFree, p.diskFreeText)
				})
				ui.Row(c).FillWidth().Items(ui.Center).Gap(theme.ItemGap).Children(func() {
					p.renderInlineStat(c, cat.RowRead, p.diskReadRateText)
					p.renderInlineStat(c, cat.RowWrite, p.diskWriteRateText)
				})
			})
		}
	})

	if p.diskVolumeCount == 0 {
		p.growingCard(c, func() {
			ui.Text(c, cat.SectionStorage).
				FontSize(tileTitleFontSize).
				Bold().
				Color(p.pal.TextPrimary)

			ui.Column(c).FillWidth().Children(func() {
				p.renderDetailRow(c, cat.RowUsed, p.diskUsedText, true)
				p.renderDetailRow(c, cat.RowFree, p.diskFreeText, true)
				p.renderDetailRow(c, cat.RowRead, p.diskReadRateText, true)
				p.renderDetailRow(c, cat.RowWrite, p.diskWriteRateText, false)
			})
		})
		return
	}

	p.growingCard(c, func() {
		ui.Row(c).FillWidth().Items(ui.Center).Gap(compactGap).Children(func() {
			ui.Text(c, cat.SectionVolumes).
				FontSize(tileTitleFontSize).
				Bold().
				Color(p.pal.TextPrimary).
				Shrink(0)

			ui.Spacer(c)

			ui.Text(c, cat.VolumeClickHint).
				FontSize(theme.CaptionFontSize).
				Color(p.pal.TextMuted).
				Shrink(1).
				Ellipsis()
		})

		if p.diskPinnedFallback {
			ui.Text(c, cat.VolumeFallbackHint).
				FontSize(theme.CaptionFontSize).
				Color(p.pal.LoadWarning).
				Ellipsis()
		}

		ui.Scroll(c).FillWidth().Basis(0).Grow(1).Scrollbars().Children(func() {
			ui.Column(c).FillWidth().Pad(2).Gap(compactGap).Children(func() {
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
	chosen := row.isPrimary
	btn := ui.RadioBase(c.KeyInt(idx), &chosen, true, row.mount).
		FillWidth().
		PadX(8).
		PadY(6).
		Radius(segTrackRadius).
		Focus(ui.Look{}.Border(p.pal.LoadNormal).Ring(2, p.pal.LoadNormal)).
		Transition().
		Tooltip(cat.VolumeClickHint)
	if row.isPrimary {
		btn = btn.Background(p.pal.PrimaryRowBg).
			Border(theme.BorderWidth, p.pal.PrimaryRowBorder).
			Pressed(ui.Look{}.Background(p.pal.PrimaryBadgeBg).Border(p.pal.PrimaryRowBorder))
	} else {
		btn = btn.Background(p.pal.SegHoverBg).
			Border(theme.BorderWidth, p.pal.HairlineDivider).
			Hover(ui.Look{}.Background(p.pal.CardHoverBackground).Border(p.pal.BorderStrong)).
			Pressed(ui.Look{}.Background(p.pal.PressedBg).Border(p.pal.BorderStrong))
	}
	if btn.Children(func() {
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Row(c).FillWidth().Items(ui.Center).Gap(compactGap).Children(func() {
				ui.Text(c, row.mount).
					FontSize(rowTextFontSize).
					Bold().
					Mono().
					Color(p.pal.TextPrimary).
					Shrink(1).
					Ellipsis()

				if row.isPrimary {
					ui.Container(c).
						PadX(5).
						PadY(1).
						Radius(pillRadius).
						Background(p.pal.PrimaryBadgeBg).
						Shrink(0).
						Children(func() {
							ui.Text(c, cat.VolumePrimaryBadge).
								FontSize(theme.CaptionFontSize).
								Bold().
								Color(p.pal.TextPrimary)
						})
				}

				ui.Spacer(c)

				ui.Text(c, row.percentText).
					FontSize(rowTextFontSize).
					Bold().
					Mono().
					Color(p.pal.HeroColorForDisplayed(row.usedPercent, 0)).
					Shrink(0)
			})

			ui.Row(c).
				FillWidth().
				Height(procBarHeight).
				Radius(pillRadius).
				Background(p.pal.ProcBarTrackBg).
				Clip().
				Children(func() {
					if row.usedPercent > 0 {
						ui.Container(c).
							FillHeight().
							WidthPercent(row.usedPercent).
							Radius(pillRadius).
							Background(p.diskVolumeBarColor(row.level))
					}
				})

			ui.Text(c, row.detailText).
				FontSize(theme.CaptionFontSize).
				Mono().
				Color(p.pal.TextSecondary).
				Ellipsis()
		})
	}).Clicked() {
		p.selectPrimaryVolumeFromUI(row.mount)
	}
}

func (p *Panel) diskVolumeBarColor(level theme.LoadLevel) ui.Color {
	switch level {
	case theme.LoadWarning:
		return p.pal.LoadWarning
	case theme.LoadCritical:
		return p.pal.LoadCritical
	default:
		return p.pal.AccentDisk
	}
}

func (p *Panel) renderInlineStat(c ui.C, key, val string) {
	ui.Row(c).Basis(0).Grow(1).Items(ui.Center).Gap(4).Children(func() {
		ui.Text(c, key).
			FontSize(theme.CaptionFontSize).
			Color(p.pal.TextMuted).
			Shrink(0)

		ui.Spacer(c)

		ui.Text(c, val).
			FontSize(theme.CaptionFontSize).
			Mono().
			Color(p.pal.TextSecondary).
			Shrink(1).
			Ellipsis()
	})
}

func (p *Panel) renderCompactDetailRow(c ui.C, key, val string, withDivider bool) {
	ui.Row(c).FillWidth().Items(ui.Center).Gap(theme.ItemGap).PadY(4).Children(func() {
		ui.Text(c, key).
			FontSize(rowTextFontSize).
			Color(p.pal.TextSecondary).
			Shrink(0)

		ui.Spacer(c)

		ui.Text(c, val).
			FontSize(rowTextFontSize).
			Mono().
			Color(p.pal.TextPrimary).
			Shrink(1).
			Ellipsis()
	})
	if withDivider {
		p.renderHairline(c)
	}
}

func (p *Panel) renderProcessTile(c ui.C, unitLabel string, rows []processRowCache, barColor, topValColor ui.Color, forCPU bool) {
	p.renderProcessTileWithTitle(c, p.catalog().SectionTopProcesses, unitLabel, rows, barColor, topValColor, forCPU, false)
}

func (p *Panel) renderProcessTileWithTitle(c ui.C, title, unitLabel string, rows []processRowCache, barColor, topValColor ui.Color, forCPU, compact bool) {
	cat := p.catalog()
	p.growingCard(c, func() {
		ui.Row(c).FillWidth().Items(ui.Center).Children(func() {
			ui.Text(c, title).
				FontSize(tileTitleFontSize).
				Bold().
				Color(p.pal.TextPrimary)

			ui.Spacer(c)

			ui.Text(c, unitLabel).
				FontSize(theme.CaptionFontSize).
				Color(p.pal.TextMuted)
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
					Color(p.pal.TextMuted)
			})
			return
		}

		rowPadY := float32(5)
		rowGap := float32(4)
		if compact {
			rowPadY = 3
			rowGap = 3
		}

		ui.Column(c).FillWidth().Children(func() {
			for i := range rows {
				row := &rows[i]
				valColor := p.pal.TextPrimary
				if i < 2 {
					valColor = topValColor
				} else if i == len(rows)-1 {
					valColor = p.pal.TextSecondary
				}

				ui.Column(c.KeyInt(i)).FillWidth().PadY(rowPadY).Gap(rowGap).Children(func() {
					ui.Row(c).FillWidth().Items(ui.Center).Gap(theme.ItemGap).Children(func() {
						ui.Text(c, row.name).
							FontSize(rowTextFontSize).
							Color(p.pal.TextPrimary).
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
						Background(p.pal.ProcBarTrackBg).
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
					p.renderHairline(c)
				}
			}
		})
	})
}

func (p *Panel) renderDetailRow(c ui.C, key, val string, withDivider bool) {
	ui.Row(c).FillWidth().Items(ui.Center).Gap(theme.ItemGap).PadY(7).Children(func() {
		ui.Text(c, key).
			FontSize(rowTextFontSize).
			Color(p.pal.TextSecondary).
			Shrink(0)

		ui.Spacer(c)

		ui.Text(c, val).
			FontSize(rowTextFontSize).
			Mono().
			Color(p.pal.TextPrimary).
			Shrink(1).
			Ellipsis()
	})
	if withDivider {
		p.renderHairline(c)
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

func (p *Panel) renderHairline(c ui.C) {
	ui.Container(c).FillWidth().Height(1).Background(p.pal.HairlineDivider)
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
				Background(p.pal.TrackBackground).
				Justify(ui.End).
				Clip().
				Children(func() {
					if fillH > 0 {
						ui.Container(c).
							FillWidth().
							Height(fillH).
							Radius(coreBarRadius).
							Background(p.pal.ColorForPercent(pct))
					}
				})
		}
	})
}

func (p *Panel) renderDetailChart(c ui.C, label string, v *chart.AreaChartView, height float32) {
	box := chart.View(c, label, v).
		FillWidth().
		Height(height).
		Focus(ui.Look{}.Ring(2, p.pal.LoadNormal))
	// chart.View wraps PaintAreaChart in ui.Control, which emits an outer slot hit
	// under the same ID as PaintAreaChart's inner plot hit. Marking the outer slot
	// hit presentational leaves the plot hit as the single focusable, value-bearing
	// accessibility node for that ID while keeping pointer tracking and focus rings.
	box.HitWith(box.N().ID, label, gfx.HitOptions{Role: gfx.RoleGroup, Presentational: true})
	if box.State().Focused {
		p.detailChartFocused = true
	}
}

func (p *Panel) renderMetricBadge(c ui.C, icon gfx.Icon, accent ui.Color, boxSize, iconSize float32) {
	ui.Row(c).
		Size(boxSize, boxSize).
		Radius(6).
		Background(p.pal.IconBadgeBg(accent)).
		Items(ui.Center).
		Justify(ui.Center).
		Shrink(0).
		Children(func() {
			ui.Icon(c, icon).
				Size(iconSize, iconSize).
				Color(accent)
		})
}

func (p *Panel) renderChevron(c ui.C) {
	ui.Icon(c, theme.IconChevronRight).
		Size(12, 12).
		Color(p.pal.TextMuted).
		Shrink(0)
}

func (p *Panel) applyCardSurface(box ui.Box) ui.Box {
	if p.backdropActive {
		return box.
			Gradient(ui.ToBottom, p.pal.CardSheenTop, p.pal.CardSheenBottom).
			Shadow(gfx.ShadowXS)
	}
	return box.
		Background(p.pal.CardBackgroundSolid).
		Shadow(gfx.ShadowXS)
}

func (p *Panel) panelCard(c ui.C, body func()) ui.Box {
	return p.applyCardSurface(
		ui.Column(c).
			FillWidth().
			PadX(tilePadX).
			PadY(tilePadY).
			Gap(theme.ItemGap).
			Radius(theme.CardRadius).
			Border(theme.BorderWidth, p.pal.BorderSubtle),
	).Children(body)
}

func (p *Panel) compactCard(c ui.C, body func()) ui.Box {
	return p.applyCardSurface(
		ui.Column(c).
			FillWidth().
			PadX(tilePadX).
			PadY(8).
			Gap(compactGap).
			Radius(theme.CardRadius).
			Border(theme.BorderWidth, p.pal.BorderSubtle),
	).Children(body)
}

func (p *Panel) growingCard(c ui.C, body func()) ui.Box {
	return p.applyCardSurface(
		ui.Column(c).
			FillWidth().
			Grow(1).
			PadX(tilePadX).
			PadY(tilePadY).
			Gap(theme.ItemGap).
			Radius(theme.CardRadius).
			Border(theme.BorderWidth, p.pal.BorderSubtle).
			Clip(),
	).Children(body)
}

func (p *Panel) clickableOverviewTile(c ui.C, label string, body func()) ui.Box {
	var hit ui.Box
	ui.Stack(c).FillWidth().Children(func() {
		p.applyCardSurface(
			ui.Column(c).
				FillWidth().
				PadX(tilePadX).
				PadY(overviewTilePadY).
				Gap(overviewTileGap).
				Radius(theme.CardRadius).
				Border(theme.BorderWidth, p.pal.BorderSubtle),
		).Children(body)
		hit = ui.ButtonBase(c, label).
			Fill().
			Radius(theme.CardRadius).
			Border(theme.BorderWidth, gfx.Color{}).
			Hover(ui.Look{}.Background(p.pal.RowHoverBg).Border(p.pal.BorderStrong)).
			Pressed(ui.Look{}.Border(p.pal.LoadNormal)).
			Focus(ui.Look{}.Border(p.pal.LoadNormal).Ring(2, p.pal.LoadNormal)).
			Transition()
	})
	return hit
}

func (p *Panel) clickableStrip(c ui.C, label string, body func()) ui.Box {
	var hit ui.Box
	ui.Stack(c).FillWidth().Children(func() {
		p.applyCardSurface(
			ui.Row(c).
				FillWidth().
				PadX(tilePadX).
				PadY(stripPadY).
				Gap(10).
				Items(ui.Center).
				Radius(theme.CardRadius).
				Border(theme.BorderWidth, p.pal.BorderSubtle),
		).Children(body)
		hit = ui.ButtonBase(c, label).
			Fill().
			Radius(theme.CardRadius).
			Border(theme.BorderWidth, gfx.Color{}).
			Hover(ui.Look{}.Background(p.pal.RowHoverBg).Border(p.pal.BorderStrong)).
			Pressed(ui.Look{}.Border(p.pal.LoadNormal)).
			Focus(ui.Look{}.Border(p.pal.LoadNormal).Ring(2, p.pal.LoadNormal)).
			Transition()
	})
	return hit
}

func (p *Panel) clickableDualTile(c ui.C, label string, body func()) ui.Box {
	var hit ui.Box
	ui.Stack(c).Basis(0).Grow(1).FillHeight().Children(func() {
		p.applyCardSurface(
			ui.Column(c).
				Fill().
				PadX(tilePadX).
				PadY(overviewTilePadY).
				Gap(overviewTileGap).
				Radius(theme.CardRadius).
				Border(theme.BorderWidth, p.pal.BorderSubtle).
				Clip(),
		).Children(body)
		hit = ui.ButtonBase(c, label).
			Fill().
			Radius(theme.CardRadius).
			Border(theme.BorderWidth, gfx.Color{}).
			Hover(ui.Look{}.Background(p.pal.RowHoverBg).Border(p.pal.BorderStrong)).
			Pressed(ui.Look{}.Border(p.pal.LoadNormal)).
			Focus(ui.Look{}.Border(p.pal.LoadNormal).Ring(2, p.pal.LoadNormal)).
			Transition()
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
