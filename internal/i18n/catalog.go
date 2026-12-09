// Package i18n provides zero-allocation static bilingual UI catalogs (English
// and Simplified Chinese) and language resolution for Murmur's tray, detail
// panel, desktop widgets, and preferences window.
//
// All exported [Catalog] singletons ([EN] and [ZH]) are immutable compile-time
// structs so UI paint frames and 1 Hz metric formatters read localized strings
// directly with 0 B/op and 0 allocs/op.
package i18n

import "murmur/internal/model"

// Catalog holds all localized human-facing strings for Murmur's UI surfaces.
// Treat every [*Catalog] singleton as strictly read-only.
type Catalog struct {
	Lang model.Language
	Code string

	// Shared application and metric names.
	AppName       string
	MetricCPU     string
	MetricGPU     string
	MetricMemory  string
	MetricNetwork string
	MetricDisk    string
	MetricSwap    string
	MetricBattery string

	// Taskbar icon styles (shared by tray context menu and preferences).
	StyleBars     string
	StyleRing     string
	StyleTextLoad string
	StyleTextNet  string

	// Taskbar status item context menu and hover tooltip.
	MenuShowPanel      string
	MenuLockWidgets    string
	MenuPreferences    string
	MenuQuit           string
	TooltipCPULabel    string
	TooltipMemoryLabel string

	// Details panel header and action pill.
	UptimePrefix         string
	PanelSettingsButton  string
	PanelSettingsTooltip string

	// Details panel segmented tabs and clickable overview tile labels.
	TabAll      string
	TabCPU      string
	TabGPU      string
	TabMem      string
	TabNet      string
	TabDisk     string
	OpenCPUTab  string
	OpenGPUTab  string
	OpenMemTab  string
	OpenNetTab  string
	OpenDiskTab string

	// Inline metric suffixes, prefixes, and status words.
	UnitCoreSuffix        string
	UnitCoresSuffix       string
	WidgetCoreUnit        string
	WidgetFreeShortSuffix string
	SwapPrefix            string
	FreeSuffix            string
	Online                string
	Offline               string
	DiskReadPrefix        string
	DiskWritePrefix       string
	NetUnitBytes          string
	NetUnitBits           string
	SelectionAuto         string

	// Area charts and progress bar labels.
	ChartCPUHistory      string
	ChartGPUHistory      string
	ChartMemoryHistory   string
	ChartNetworkHistory  string
	ChartDiskHistory     string
	SeriesDownload       string
	SeriesUpload         string
	SeriesRead           string
	SeriesWrite          string
	ProgressMemoryUsage  string
	ProgressVRAMUsage    string
	ProgressDiskUsage    string
	ProgressDiskCapacity string
	ProgressBatteryLevel string

	// Battery status and remaining time labels.
	BatteryCharging       string
	BatteryOnBattery      string
	BatteryPluggedIn      string
	BatteryFull           string
	BatteryRemainingLabel string

	// GPU detail labels and status text.
	SectionGPUDetails       string
	RowGPUAdapter           string
	RowVRAM                 string
	RowDedicatedVRAM        string
	RowGPUMemory            string
	RowUnifiedGPUMem        string
	RowSharedMemory         string
	VRAMShortLabel          string
	GPUUnavailable          string
	GPUAuto                 string
	GPUDiscrete             string
	GPUIntegrated           string
	GPUUnifiedMemory        string
	GPUUnifiedShort         string
	GPUEngine3D             string
	GPUEngineCompute        string
	GPUEngineDecode         string
	GPUEngineCopy           string
	GPUEngineRender         string
	GPUEngineTiler          string
	SectionTopVRAMProcesses string
	ProcessUnitVRAM         string

	// Details panel sections, detail rows, and top-process states.
	SectionConnection    string
	RowLANAddress        string
	RowInterface         string
	RowDownloaded        string
	RowUploaded          string
	NetPinnedOffline     string
	NetSwitchToAuto      string
	NetUnitToggleTooltip string
	SectionStorage       string
	SectionVolumes       string
	VolumePrimaryBadge   string
	VolumeFallbackHint   string
	VolumeClickHint      string
	RowUsed              string
	RowFree              string
	RowRead              string
	RowWrite             string
	SectionTopProcesses  string
	ProcessUnitCPU       string
	ProcessUnitMemory    string
	ProcessLoading       string
	ProcessMeasuring     string
	ProcessUnavailable   string
	ProcessEmpty         string

	// Preferences window.
	SettingsWindowTitle            string
	WindowMinimize                 string
	WindowMaximize                 string
	WindowRestore                  string
	WindowClose                    string
	SettingsSectionTray            string
	SettingsLiveApplyHint          string
	SettingsSectionSampling        string
	SettingsIntervalCustom         string
	SettingsSectionNetworkDisk     string
	SettingsNetUnitLabel           string
	SettingsNetAdapterLabel        string
	SettingsPrimaryVolumeLabel     string
	SettingsGPUAdapterLabel        string
	SettingsSectionWidgets         string
	SettingsResetPositions         string
	SettingsShowWidget             string
	SettingsWidgetPositionLabel    string
	WidgetPositionDefault          string
	WidgetPositionCustom           string
	WidgetCornerTopLeft            string
	WidgetCornerTopRight           string
	WidgetCornerBottomLeft         string
	WidgetCornerBottomRight        string
	SettingsWidgetLayoutLabel      string
	SettingsWidgetMetricsLabel     string
	WidgetLayoutCardLabel          string
	WidgetLayoutBarLabel           string
	SettingsLockWidgets            string
	SettingsSectionGeneral         string
	SettingsThemeLabel             string
	ThemeAutoLabel                 string
	ThemeDarkLabel                 string
	ThemeLightLabel                string
	SettingsLanguageLabel          string
	SettingsLanguageAutoHit        string
	LangAutoLabel                  string
	LangZHLabel                    string
	LangENLabel                    string
	SettingsLaunchAtLogin          string
	SettingsAutoStartStatusLabel   string
	SettingsAutoStartPreview       string
	SettingsAutoStartSupported     string
	SettingsAutoStartErrorPrefix   string
	SettingsAutoStartErrorRecovery string
}

var enCatalog = Catalog{
	Lang: model.LangEN,
	Code: "en",

	AppName:       "Murmur",
	MetricCPU:     "CPU",
	MetricGPU:     "GPU",
	MetricMemory:  "Memory",
	MetricNetwork: "Network",
	MetricDisk:    "Disk",
	MetricSwap:    "Swap",
	MetricBattery: "Battery",

	StyleBars:     "Dual Bars",
	StyleRing:     "Concentric Rings",
	StyleTextLoad: "CPU / Memory %",
	StyleTextNet:  "Network Speed",

	MenuShowPanel:      "Show Details Panel",
	MenuLockWidgets:    "Lock Desktop Widget",
	MenuPreferences:    "Preferences…",
	MenuQuit:           "Quit Murmur",
	TooltipCPULabel:    "CPU",
	TooltipMemoryLabel: "MEM",

	UptimePrefix:         "Up ",
	PanelSettingsButton:  "Settings",
	PanelSettingsTooltip: "Open preferences",

	TabAll:      "All",
	TabCPU:      "CPU",
	TabGPU:      "GPU",
	TabMem:      "Mem",
	TabNet:      "Net",
	TabDisk:     "Disk",
	OpenCPUTab:  "Open CPU tab",
	OpenGPUTab:  "Open GPU tab",
	OpenMemTab:  "Open Memory tab",
	OpenNetTab:  "Open Network tab",
	OpenDiskTab: "Open Disk tab",

	UnitCoreSuffix:        " core",
	UnitCoresSuffix:       " cores",
	WidgetCoreUnit:        "C",
	WidgetFreeShortSuffix: " free",
	SwapPrefix:            "Swap ",
	FreeSuffix:            " free",
	Online:                "Online",
	Offline:               "Offline",
	DiskReadPrefix:        "R ",
	DiskWritePrefix:       "W ",
	NetUnitBytes:          "B/s",
	NetUnitBits:           "bps",
	SelectionAuto:         "Auto",

	ChartCPUHistory:      "CPU History",
	ChartGPUHistory:      "GPU History",
	ChartMemoryHistory:   "Memory History",
	ChartNetworkHistory:  "Network History",
	ChartDiskHistory:     "Disk History",
	SeriesDownload:       "Download",
	SeriesUpload:         "Upload",
	SeriesRead:           "Read",
	SeriesWrite:          "Write",
	ProgressMemoryUsage:  "Memory Usage",
	ProgressVRAMUsage:    "VRAM Usage",
	ProgressDiskUsage:    "Disk Usage",
	ProgressDiskCapacity: "Disk Capacity",
	ProgressBatteryLevel: "Battery Level",

	BatteryCharging:       "Charging",
	BatteryOnBattery:      "On Battery",
	BatteryPluggedIn:      "Plugged In",
	BatteryFull:           "Full",
	BatteryRemainingLabel: "left",

	SectionGPUDetails:       "Graphics",
	RowGPUAdapter:           "Adapter",
	RowVRAM:                 "VRAM",
	RowDedicatedVRAM:        "Dedicated VRAM",
	RowGPUMemory:            "GPU Memory",
	RowUnifiedGPUMem:        "Active Unified",
	RowSharedMemory:         "Shared Memory",
	VRAMShortLabel:          "VRAM",
	GPUUnavailable:          "No supported GPU detected",
	GPUAuto:                 "Auto",
	GPUDiscrete:             "Discrete",
	GPUIntegrated:           "Integrated",
	GPUUnifiedMemory:        "Unified",
	GPUUnifiedShort:         "Unified",
	GPUEngine3D:             "3D",
	GPUEngineCompute:        "Compute",
	GPUEngineDecode:         "Decode",
	GPUEngineCopy:           "Copy",
	GPUEngineRender:         "Render",
	GPUEngineTiler:          "Tiler",
	SectionTopVRAMProcesses: "Top VRAM Processes",
	ProcessUnitVRAM:         "VRAM",

	SectionConnection:    "Connection",
	RowLANAddress:        "LAN Address",
	RowInterface:         "Interface",
	RowDownloaded:        "Downloaded",
	RowUploaded:          "Uploaded",
	NetPinnedOffline:     "Pinned adapter offline",
	NetSwitchToAuto:      "Switch to Auto",
	NetUnitToggleTooltip: "Switch network speed unit",
	SectionStorage:       "Storage",
	SectionVolumes:       "Volumes",
	VolumePrimaryBadge:   "Primary",
	VolumeFallbackHint:   "Pinned volume unavailable; showing default",
	VolumeClickHint:      "Click a volume to pin as primary",
	RowUsed:              "Used",
	RowFree:              "Free",
	RowRead:              "Read",
	RowWrite:             "Write",
	SectionTopProcesses:  "Top Processes",
	ProcessUnitCPU:       "CPU %",
	ProcessUnitMemory:    "Memory",
	ProcessLoading:       "Sampling top processes…",
	ProcessMeasuring:     "Measuring CPU activity…",
	ProcessUnavailable:   "Process telemetry unavailable",
	ProcessEmpty:         "No active processes",

	SettingsWindowTitle:            "Murmur Preferences",
	WindowMinimize:                 "Minimize",
	WindowMaximize:                 "Maximize",
	WindowRestore:                  "Restore",
	WindowClose:                    "Close",
	SettingsSectionTray:            "Menu Bar & Tray Icon",
	SettingsLiveApplyHint:          "Changes apply immediately",
	SettingsSectionSampling:        "Sampling",
	SettingsIntervalCustom:         "Custom",
	SettingsSectionNetworkDisk:     "Network & Disk",
	SettingsNetUnitLabel:           "Speed Unit",
	SettingsNetAdapterLabel:        "Network Adapter",
	SettingsPrimaryVolumeLabel:     "Primary Volume",
	SettingsGPUAdapterLabel:        "GPU Adapter",
	SettingsSectionWidgets:         "Desktop Widget",
	SettingsResetPositions:         "Reset Position",
	SettingsShowWidget:             "Show Desktop Widget",
	SettingsWidgetPositionLabel:    "Position",
	WidgetPositionDefault:          "Default",
	WidgetPositionCustom:           "Custom",
	WidgetCornerTopLeft:            "Top-Left",
	WidgetCornerTopRight:           "Top-Right",
	WidgetCornerBottomLeft:         "Bottom-Left",
	WidgetCornerBottomRight:        "Bottom-Right",
	SettingsWidgetLayoutLabel:      "Layout",
	SettingsWidgetMetricsLabel:     "Visible Metrics",
	WidgetLayoutCardLabel:          "Compact Card",
	WidgetLayoutBarLabel:           "Slim Bar",
	SettingsLockWidgets:            "Lock Desktop Widget (Click-Through)",
	SettingsSectionGeneral:         "General",
	SettingsThemeLabel:             "Theme",
	ThemeAutoLabel:                 "System",
	ThemeDarkLabel:                 "Dark",
	ThemeLightLabel:                "Light",
	SettingsLanguageLabel:          "Language",
	SettingsLanguageAutoHit:        "System (Language)",
	LangAutoLabel:                  "System",
	LangZHLabel:                    "简体中文",
	LangENLabel:                    "English",
	SettingsLaunchAtLogin:          "Launch at Login",
	SettingsAutoStartStatusLabel:   "Startup status",
	SettingsAutoStartPreview:       "Preview mode: saved to config; Windows HKCU startup applies on Windows.",
	SettingsAutoStartSupported:     "User-mode Windows startup (HKCU Run, no admin rights required).",
	SettingsAutoStartErrorPrefix:   "Error: Couldn't update startup",
	SettingsAutoStartErrorRecovery: "Try again or check Startup Apps permissions.",
}

var zhCatalog = Catalog{
	Lang: model.LangZH,
	Code: "zh-CN",

	AppName:       "Murmur",
	MetricCPU:     "CPU",
	MetricGPU:     "显卡",
	MetricMemory:  "内存",
	MetricNetwork: "网络",
	MetricDisk:    "磁盘",
	MetricSwap:    "Swap",
	MetricBattery: "电池",

	StyleBars:     "双柱",
	StyleRing:     "同心环",
	StyleTextLoad: "负载数字",
	StyleTextNet:  "实时网速",

	MenuShowPanel:      "显示详情面板",
	MenuLockWidgets:    "锁定桌面挂件",
	MenuPreferences:    "偏好设置…",
	MenuQuit:           "退出 Murmur",
	TooltipCPULabel:    "CPU",
	TooltipMemoryLabel: "内存",

	UptimePrefix:         "运行 ",
	PanelSettingsButton:  "设置",
	PanelSettingsTooltip: "打开偏好设置",

	TabAll:      "总览",
	TabCPU:      "CPU",
	TabGPU:      "显卡",
	TabMem:      "内存",
	TabNet:      "网络",
	TabDisk:     "磁盘",
	OpenCPUTab:  "打开 CPU 标签页",
	OpenGPUTab:  "打开显卡标签页",
	OpenMemTab:  "打开内存标签页",
	OpenNetTab:  "打开网络标签页",
	OpenDiskTab: "打开磁盘标签页",

	UnitCoreSuffix:        " 核",
	UnitCoresSuffix:       " 核",
	WidgetCoreUnit:        "核",
	WidgetFreeShortSuffix: " 余",
	SwapPrefix:            "Swap ",
	FreeSuffix:            " 可用",
	Online:                "在线",
	Offline:               "离线",
	DiskReadPrefix:        "读 ",
	DiskWritePrefix:       "写 ",
	NetUnitBytes:          "B/s",
	NetUnitBits:           "bps",
	SelectionAuto:         "自动",

	ChartCPUHistory:      "CPU 历史",
	ChartGPUHistory:      "显卡历史",
	ChartMemoryHistory:   "内存历史",
	ChartNetworkHistory:  "网络历史",
	ChartDiskHistory:     "磁盘历史",
	SeriesDownload:       "下载",
	SeriesUpload:         "上传",
	SeriesRead:           "读取",
	SeriesWrite:          "写入",
	ProgressMemoryUsage:  "内存占用",
	ProgressVRAMUsage:    "显存占用",
	ProgressDiskUsage:    "磁盘占用",
	ProgressDiskCapacity: "磁盘容量",
	ProgressBatteryLevel: "电池电量",

	BatteryCharging:       "充电中",
	BatteryOnBattery:      "电池供电",
	BatteryPluggedIn:      "已接电源",
	BatteryFull:           "已充满",
	BatteryRemainingLabel: "剩余",

	SectionGPUDetails:       "显卡详情",
	RowGPUAdapter:           "显卡",
	RowVRAM:                 "显存",
	RowDedicatedVRAM:        "专用显存",
	RowGPUMemory:            "GPU 内存",
	RowUnifiedGPUMem:        "统一内存活跃",
	RowSharedMemory:         "共享显存",
	VRAMShortLabel:          "显存",
	GPUUnavailable:          "未检测到受支持的显卡",
	GPUAuto:                 "自动",
	GPUDiscrete:             "独显",
	GPUIntegrated:           "集显",
	GPUUnifiedMemory:        "统一内存",
	GPUUnifiedShort:         "统一",
	GPUEngine3D:             "3D",
	GPUEngineCompute:        "计算",
	GPUEngineDecode:         "解码",
	GPUEngineCopy:           "拷贝",
	GPUEngineRender:         "渲染",
	GPUEngineTiler:          "几何",
	SectionTopVRAMProcesses: "显存占用最高",
	ProcessUnitVRAM:         "显存",

	SectionConnection:    "连接信息",
	RowLANAddress:        "局域网 IP",
	RowInterface:         "网络接口",
	RowDownloaded:        "累计下载",
	RowUploaded:          "累计上传",
	NetPinnedOffline:     "已锁定网卡离线",
	NetSwitchToAuto:      "切回自动",
	NetUnitToggleTooltip: "切换网速单位",
	SectionStorage:       "存储详情",
	SectionVolumes:       "磁盘分区",
	VolumePrimaryBadge:   "主卷",
	VolumeFallbackHint:   "已锁定分区不可用，已回退默认主盘",
	VolumeClickHint:      "点击分区设为主监控卷",
	RowUsed:              "已用",
	RowFree:              "可用",
	RowRead:              "读取",
	RowWrite:             "写入",
	SectionTopProcesses:  "进程排行",
	ProcessUnitCPU:       "CPU %",
	ProcessUnitMemory:    "内存",
	ProcessLoading:       "正在采样进程…",
	ProcessMeasuring:     "正在测量 CPU 占用…",
	ProcessUnavailable:   "进程数据暂不可用",
	ProcessEmpty:         "暂无活跃进程",

	SettingsWindowTitle:            "Murmur 偏好设置",
	WindowMinimize:                 "最小化",
	WindowMaximize:                 "最大化",
	WindowRestore:                  "还原",
	WindowClose:                    "关闭",
	SettingsSectionTray:            "菜单栏与托盘图标",
	SettingsLiveApplyHint:          "修改即时生效",
	SettingsSectionSampling:        "采样频率",
	SettingsIntervalCustom:         "自定义",
	SettingsSectionNetworkDisk:     "网络与磁盘",
	SettingsNetUnitLabel:           "网速单位",
	SettingsNetAdapterLabel:        "监控网卡",
	SettingsPrimaryVolumeLabel:     "主监控磁盘",
	SettingsGPUAdapterLabel:        "监控显卡",
	SettingsSectionWidgets:         "桌面挂件",
	SettingsResetPositions:         "重置位置",
	SettingsShowWidget:             "显示桌面挂件",
	SettingsWidgetPositionLabel:    "挂件位置",
	WidgetPositionDefault:          "默认位置",
	WidgetPositionCustom:           "自定义",
	WidgetCornerTopLeft:            "左上角",
	WidgetCornerTopRight:           "右上角",
	WidgetCornerBottomLeft:         "左下角",
	WidgetCornerBottomRight:        "右下角",
	SettingsWidgetLayoutLabel:      "挂件形态",
	SettingsWidgetMetricsLabel:     "显示指标",
	WidgetLayoutCardLabel:          "紧凑竖卡",
	WidgetLayoutBarLabel:           "超薄横条",
	SettingsLockWidgets:            "锁定桌面挂件（鼠标穿透）",
	SettingsSectionGeneral:         "通用",
	SettingsThemeLabel:             "主题",
	ThemeAutoLabel:                 "跟随系统",
	ThemeDarkLabel:                 "深色",
	ThemeLightLabel:                "浅色",
	SettingsLanguageLabel:          "界面语言",
	SettingsLanguageAutoHit:        "跟随系统（界面语言）",
	LangAutoLabel:                  "跟随系统",
	LangZHLabel:                    "简体中文",
	LangENLabel:                    "English",
	SettingsLaunchAtLogin:          "开机自启动",
	SettingsAutoStartStatusLabel:   "开机自启状态",
	SettingsAutoStartPreview:       "预览模式：已写入配置；Windows HKCU 开机自启将在 Windows 上生效。",
	SettingsAutoStartSupported:     "用户态 Windows 开机自启（HKCU Run，无需管理员权限）。",
	SettingsAutoStartErrorPrefix:   "错误：无法更新开机自启",
	SettingsAutoStartErrorRecovery: "请重试或检查系统启动应用权限。",
}

// Compile-time static catalog singletons.
var (
	EN = &enCatalog
	ZH = &zhCatalog
)

// Default returns Murmur's default fallback catalog ([EN]).
func Default() *Catalog {
	return EN
}

// Resolve selects the active static [*Catalog] for a user language preference
// and detected host OS language without allocating.
//
// Explicit [model.LangZH] and [model.LangEN] preferences override system;
// [model.LangAuto] (or any unrecognized preference) follows system and falls
// back to [EN] for non-Chinese host locales.
func Resolve(pref, system model.Language) *Catalog {
	switch pref {
	case model.LangZH:
		return ZH
	case model.LangEN:
		return EN
	default:
		if system == model.LangZH {
			return ZH
		}
		return EN
	}
}

// TrayStyleLabel returns the localized label for style, or "" when style is not
// a supported [model.TrayStyle]. A nil receiver falls back to [EN].
func (c *Catalog) TrayStyleLabel(style model.TrayStyle) string {
	if c == nil {
		c = EN
	}
	switch style {
	case model.StyleBars:
		return c.StyleBars
	case model.StyleRing:
		return c.StyleRing
	case model.StyleTextLoad:
		return c.StyleTextLoad
	case model.StyleTextNet:
		return c.StyleTextNet
	default:
		return ""
	}
}

// WidgetLabel returns the localized label for id, or "" when id is not a
// supported [model.WidgetID]. A nil receiver falls back to [EN].
func (c *Catalog) WidgetLabel(id model.WidgetID) string {
	if c == nil {
		c = EN
	}
	switch id {
	case model.WidgetCPU:
		return c.MetricCPU
	case model.WidgetMemory:
		return c.MetricMemory
	case model.WidgetNetwork:
		return c.MetricNetwork
	case model.WidgetDisk:
		return c.MetricDisk
	case model.WidgetGPU:
		return c.MetricGPU
	default:
		return ""
	}
}

// LanguageLabel returns the localized selector label for lang, or "" when lang
// is not a supported [model.Language]. A nil receiver falls back to [EN].
func (c *Catalog) LanguageLabel(lang model.Language) string {
	if c == nil {
		c = EN
	}
	switch lang {
	case model.LangAuto:
		return c.LangAutoLabel
	case model.LangZH:
		return c.LangZHLabel
	case model.LangEN:
		return c.LangENLabel
	default:
		return ""
	}
}

// NetUnitLabel returns the localized display label for unit, or "" when unit
// is not a supported [model.NetUnit]. A nil receiver falls back to [EN].
func (c *Catalog) NetUnitLabel(unit model.NetUnit) string {
	if c == nil {
		c = EN
	}
	switch unit {
	case model.NetUnitBytes:
		return c.NetUnitBytes
	case model.NetUnitBits:
		return c.NetUnitBits
	default:
		return ""
	}
}

// ThemeModeLabel returns the localized selector label for mode, or "" when mode
// is not a supported [model.ThemeMode]. A nil receiver falls back to [EN].
func (c *Catalog) ThemeModeLabel(mode model.ThemeMode) string {
	if c == nil {
		c = EN
	}
	switch mode {
	case model.ThemeAuto:
		return c.ThemeAutoLabel
	case model.ThemeDark:
		return c.ThemeDarkLabel
	case model.ThemeLight:
		return c.ThemeLightLabel
	default:
		return ""
	}
}

// WidgetLayoutLabel returns the localized selector label for layout, or "" when
// layout is not a supported [model.WidgetLayout]. A nil receiver falls back to
// [EN].
func (c *Catalog) WidgetLayoutLabel(layout model.WidgetLayout) string {
	if c == nil {
		c = EN
	}
	switch layout {
	case model.WidgetLayoutCard:
		return c.WidgetLayoutCardLabel
	case model.WidgetLayoutBar:
		return c.WidgetLayoutBarLabel
	default:
		return ""
	}
}

// WidgetCornerLabel returns the localized label for corner, or "" when corner
// is not a supported [model.WidgetCorner]. A nil receiver falls back to [EN].
func (c *Catalog) WidgetCornerLabel(corner model.WidgetCorner) string {
	if c == nil {
		c = EN
	}
	switch corner {
	case model.WidgetCornerTopLeft:
		return c.WidgetCornerTopLeft
	case model.WidgetCornerTopRight:
		return c.WidgetCornerTopRight
	case model.WidgetCornerBottomLeft:
		return c.WidgetCornerBottomLeft
	case model.WidgetCornerBottomRight:
		return c.WidgetCornerBottomRight
	default:
		return ""
	}
}
