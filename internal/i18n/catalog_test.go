package i18n_test

import (
	"reflect"
	"testing"
	"unicode/utf8"

	"murmur/internal/i18n"
	"murmur/internal/model"
)

func TestCatalogs_AllStringFieldsNonEmptyAndValidUTF8(t *testing.T) {
	t.Parallel()

	catalogs := []struct {
		name string
		cat  *i18n.Catalog
		lang model.Language
	}{
		{name: "EN", cat: i18n.EN, lang: model.LangEN},
		{name: "ZH", cat: i18n.ZH, lang: model.LangZH},
	}

	for _, tc := range catalogs {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.cat == nil {
				t.Fatalf("%s catalog is nil", tc.name)
			}
			if tc.cat.Lang != tc.lang {
				t.Fatalf("%s.Lang = %v, want %v", tc.name, tc.cat.Lang, tc.lang)
			}

			val := reflect.ValueOf(*tc.cat)
			typ := val.Type()
			stringCount := 0
			for i := range val.NumField() {
				field := typ.Field(i)
				if !field.IsExported() || field.Type.Kind() != reflect.String {
					continue
				}
				stringCount++
				s := val.Field(i).String()
				if s == "" {
					t.Errorf("%s.%s is empty", tc.name, field.Name)
				}
				if !utf8.ValidString(s) {
					t.Errorf("%s.%s is invalid UTF-8: %q", tc.name, field.Name, s)
				}
			}
			if stringCount == 0 {
				t.Fatalf("expected exported string fields on Catalog")
			}
		})
	}
}

func TestResolveAndDefault(t *testing.T) {
	t.Parallel()

	if got := i18n.Default(); got != i18n.EN {
		t.Fatalf("Default() = %p, want EN (%p)", got, i18n.EN)
	}

	tests := []struct {
		name   string
		pref   model.Language
		system model.Language
		want   *i18n.Catalog
	}{
		{name: "auto with ZH system", pref: model.LangAuto, system: model.LangZH, want: i18n.ZH},
		{name: "auto with EN system", pref: model.LangAuto, system: model.LangEN, want: i18n.EN},
		{name: "auto with unknown system defaults EN", pref: model.LangAuto, system: 0, want: i18n.EN},
		{name: "explicit ZH overrides EN system", pref: model.LangZH, system: model.LangEN, want: i18n.ZH},
		{name: "explicit EN overrides ZH system", pref: model.LangEN, system: model.LangZH, want: i18n.EN},
		{name: "zero pref follows ZH system", pref: 0, system: model.LangZH, want: i18n.ZH},
		{name: "invalid pref follows EN fallback", pref: model.Language(99), system: model.LangEN, want: i18n.EN},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := i18n.Resolve(tc.pref, tc.system); got != tc.want {
				t.Fatalf("Resolve(%v, %v) = %v, want %v", tc.pref, tc.system, got.Code, tc.want.Code)
			}
		})
	}
}

func TestCatalogHelpers_NilSafeAndComplete(t *testing.T) {
	t.Parallel()

	var nilCat *i18n.Catalog

	for _, style := range model.AllTrayStyles() {
		if got := i18n.EN.TrayStyleLabel(style); got == "" {
			t.Errorf("EN.TrayStyleLabel(%v) is empty", style)
		}
		if got := i18n.ZH.TrayStyleLabel(style); got == "" {
			t.Errorf("ZH.TrayStyleLabel(%v) is empty", style)
		}
		if got := nilCat.TrayStyleLabel(style); got != i18n.EN.TrayStyleLabel(style) {
			t.Errorf("nil.TrayStyleLabel(%v) = %q, want %q", style, got, i18n.EN.TrayStyleLabel(style))
		}
	}
	if got := i18n.EN.TrayStyleLabel(0); got != "" {
		t.Errorf("EN.TrayStyleLabel(0) = %q, want empty", got)
	}

	for _, id := range model.AllWidgetIDs() {
		if got := i18n.EN.WidgetLabel(id); got == "" {
			t.Errorf("EN.WidgetLabel(%v) is empty", id)
		}
		if got := i18n.ZH.WidgetLabel(id); got == "" {
			t.Errorf("ZH.WidgetLabel(%v) is empty", id)
		}
		if got := nilCat.WidgetLabel(id); got != i18n.EN.WidgetLabel(id) {
			t.Errorf("nil.WidgetLabel(%v) = %q, want %q", id, got, i18n.EN.WidgetLabel(id))
		}
	}
	if got := i18n.EN.WidgetLabel("unknown"); got != "" {
		t.Errorf("EN.WidgetLabel(unknown) = %q, want empty", got)
	}

	for _, lang := range model.AllLanguages() {
		if got := i18n.EN.LanguageLabel(lang); got == "" {
			t.Errorf("EN.LanguageLabel(%v) is empty", lang)
		}
		if got := i18n.ZH.LanguageLabel(lang); got == "" {
			t.Errorf("ZH.LanguageLabel(%v) is empty", lang)
		}
		if got := nilCat.LanguageLabel(lang); got != i18n.EN.LanguageLabel(lang) {
			t.Errorf("nil.LanguageLabel(%v) = %q, want %q", lang, got, i18n.EN.LanguageLabel(lang))
		}
	}
	if got := i18n.EN.LanguageLabel(0); got != "" {
		t.Errorf("EN.LanguageLabel(0) = %q, want empty", got)
	}

	for _, unit := range model.AllNetUnits() {
		if got := i18n.EN.NetUnitLabel(unit); got == "" {
			t.Errorf("EN.NetUnitLabel(%v) is empty", unit)
		}
		if got := i18n.ZH.NetUnitLabel(unit); got == "" {
			t.Errorf("ZH.NetUnitLabel(%v) is empty", unit)
		}
		if got := nilCat.NetUnitLabel(unit); got != i18n.EN.NetUnitLabel(unit) {
			t.Errorf("nil.NetUnitLabel(%v) = %q, want %q", unit, got, i18n.EN.NetUnitLabel(unit))
		}
	}
	if got := i18n.EN.NetUnitLabel(0); got != "" {
		t.Errorf("EN.NetUnitLabel(0) = %q, want empty", got)
	}

	for _, mode := range model.AllThemeModes() {
		if got := i18n.EN.ThemeModeLabel(mode); got == "" {
			t.Errorf("EN.ThemeModeLabel(%v) is empty", mode)
		}
		if got := i18n.ZH.ThemeModeLabel(mode); got == "" {
			t.Errorf("ZH.ThemeModeLabel(%v) is empty", mode)
		}
		if got := nilCat.ThemeModeLabel(mode); got != i18n.EN.ThemeModeLabel(mode) {
			t.Errorf("nil.ThemeModeLabel(%v) = %q, want %q", mode, got, i18n.EN.ThemeModeLabel(mode))
		}
	}
	if got := i18n.EN.ThemeModeLabel(0); got != "" {
		t.Errorf("EN.ThemeModeLabel(0) = %q, want empty", got)
	}
	if i18n.EN.SettingsThemeLabel != "Theme" ||
		i18n.EN.ThemeAutoLabel != "System" ||
		i18n.EN.ThemeDarkLabel != "Dark" ||
		i18n.EN.ThemeLightLabel != "Light" {
		t.Errorf("unexpected EN theme labels: %q %q %q %q",
			i18n.EN.SettingsThemeLabel, i18n.EN.ThemeAutoLabel, i18n.EN.ThemeDarkLabel, i18n.EN.ThemeLightLabel)
	}
	if i18n.ZH.SettingsThemeLabel != "主题" ||
		i18n.ZH.ThemeAutoLabel != "跟随系统" ||
		i18n.ZH.ThemeDarkLabel != "深色" ||
		i18n.ZH.ThemeLightLabel != "浅色" {
		t.Errorf("unexpected ZH theme labels: %q %q %q %q",
			i18n.ZH.SettingsThemeLabel, i18n.ZH.ThemeAutoLabel, i18n.ZH.ThemeDarkLabel, i18n.ZH.ThemeLightLabel)
	}
	if i18n.EN.ThemeAutoLabel != i18n.EN.LangAutoLabel || i18n.ZH.ThemeAutoLabel != i18n.ZH.LangAutoLabel {
		t.Errorf("ThemeAutoLabel and LangAutoLabel should match: EN=(%q,%q) ZH=(%q,%q)",
			i18n.EN.ThemeAutoLabel, i18n.EN.LangAutoLabel, i18n.ZH.ThemeAutoLabel, i18n.ZH.LangAutoLabel)
	}
	if i18n.EN.MenuPreferences != "Preferences…" || i18n.ZH.MenuPreferences != "偏好设置…" {
		t.Errorf("unexpected MenuPreferences ellipsis labels: EN=%q ZH=%q",
			i18n.EN.MenuPreferences, i18n.ZH.MenuPreferences)
	}
	if i18n.EN.MenuLockWidgets != "Lock Desktop Widget" ||
		i18n.EN.SettingsSectionWidgets != "Desktop Widget" ||
		i18n.EN.SettingsResetPositions != "Reset Position" ||
		i18n.EN.SettingsLockWidgets != "Lock Desktop Widget (Click-Through)" ||
		i18n.EN.ProgressDiskCapacity != "Disk Capacity" {
		t.Errorf("unexpected EN unified widget/disk labels: %q %q %q %q %q",
			i18n.EN.MenuLockWidgets, i18n.EN.SettingsSectionWidgets, i18n.EN.SettingsResetPositions,
			i18n.EN.SettingsLockWidgets, i18n.EN.ProgressDiskCapacity)
	}

	for _, layout := range model.AllWidgetLayouts() {
		if got := i18n.EN.WidgetLayoutLabel(layout); got == "" {
			t.Errorf("EN.WidgetLayoutLabel(%v) is empty", layout)
		}
		if got := i18n.ZH.WidgetLayoutLabel(layout); got == "" {
			t.Errorf("ZH.WidgetLayoutLabel(%v) is empty", layout)
		}
		if got := nilCat.WidgetLayoutLabel(layout); got != i18n.EN.WidgetLayoutLabel(layout) {
			t.Errorf("nil.WidgetLayoutLabel(%v) = %q, want %q", layout, got, i18n.EN.WidgetLayoutLabel(layout))
		}
	}
	if got := i18n.EN.WidgetLayoutLabel(0); got != "" {
		t.Errorf("EN.WidgetLayoutLabel(0) = %q, want empty", got)
	}
	if i18n.EN.SettingsShowWidget != "Show Desktop Widget" ||
		i18n.EN.SettingsWidgetLayoutLabel != "Layout" ||
		i18n.EN.SettingsWidgetMetricsLabel != "Visible Metrics" ||
		i18n.EN.WidgetLayoutCardLabel != "Compact Card" ||
		i18n.EN.WidgetLayoutBarLabel != "Slim Bar" ||
		i18n.EN.WidgetFreeShortSuffix != " free" {
		t.Errorf("unexpected EN summary widget labels: %q %q %q %q %q %q",
			i18n.EN.SettingsShowWidget, i18n.EN.SettingsWidgetLayoutLabel, i18n.EN.SettingsWidgetMetricsLabel,
			i18n.EN.WidgetLayoutCardLabel, i18n.EN.WidgetLayoutBarLabel, i18n.EN.WidgetFreeShortSuffix)
	}
	if i18n.ZH.SettingsShowWidget != "显示桌面挂件" ||
		i18n.ZH.SettingsWidgetLayoutLabel != "挂件形态" ||
		i18n.ZH.SettingsWidgetMetricsLabel != "显示指标" ||
		i18n.ZH.WidgetLayoutCardLabel != "紧凑竖卡" ||
		i18n.ZH.WidgetLayoutBarLabel != "超薄横条" ||
		i18n.ZH.WidgetFreeShortSuffix != " 余" {
		t.Errorf("unexpected ZH summary widget labels: %q %q %q %q %q %q",
			i18n.ZH.SettingsShowWidget, i18n.ZH.SettingsWidgetLayoutLabel, i18n.ZH.SettingsWidgetMetricsLabel,
			i18n.ZH.WidgetLayoutCardLabel, i18n.ZH.WidgetLayoutBarLabel, i18n.ZH.WidgetFreeShortSuffix)
	}

	corners := []model.WidgetCorner{
		model.WidgetCornerTopLeft,
		model.WidgetCornerTopRight,
		model.WidgetCornerBottomLeft,
		model.WidgetCornerBottomRight,
	}
	for _, corner := range corners {
		if got := i18n.EN.WidgetCornerLabel(corner); got == "" {
			t.Errorf("EN.WidgetCornerLabel(%v) is empty", corner)
		}
		if got := i18n.ZH.WidgetCornerLabel(corner); got == "" {
			t.Errorf("ZH.WidgetCornerLabel(%v) is empty", corner)
		}
		if got := nilCat.WidgetCornerLabel(corner); got != i18n.EN.WidgetCornerLabel(corner) {
			t.Errorf("nil.WidgetCornerLabel(%v) = %q, want %q", corner, got, i18n.EN.WidgetCornerLabel(corner))
		}
	}
	if got := i18n.EN.WidgetCornerLabel(0); got != "" {
		t.Errorf("EN.WidgetCornerLabel(0) = %q, want empty", got)
	}
	if i18n.EN.SettingsWidgetPositionLabel != "Position" ||
		i18n.EN.WidgetPositionDefault != "Default" ||
		i18n.EN.WidgetPositionCustom != "Custom" ||
		i18n.EN.SettingsLanguageAutoHit != "System (Language)" ||
		i18n.EN.SettingsAutoStartStatusLabel != "Startup status" ||
		i18n.EN.SettingsAutoStartErrorPrefix != "Error: Couldn't update startup" ||
		i18n.EN.SettingsAutoStartErrorRecovery != "Try again or check Startup Apps permissions." {
		t.Errorf("unexpected EN widget corner / a11y labels: %+v", i18n.EN)
	}
	if i18n.ZH.SettingsWidgetPositionLabel != "挂件位置" ||
		i18n.ZH.WidgetPositionDefault != "默认位置" ||
		i18n.ZH.WidgetPositionCustom != "自定义" ||
		i18n.ZH.SettingsLanguageAutoHit != "跟随系统（界面语言）" ||
		i18n.ZH.SettingsAutoStartStatusLabel != "开机自启状态" ||
		i18n.ZH.SettingsAutoStartErrorPrefix != "错误：无法更新开机自启" ||
		i18n.ZH.SettingsAutoStartErrorRecovery != "请重试或检查系统启动应用权限。" {
		t.Errorf("unexpected ZH widget corner / a11y labels: %+v", i18n.ZH)
	}
}

func TestWindowControlLabels(t *testing.T) {
	t.Parallel()

	if i18n.EN.WindowMinimize != "Minimize" ||
		i18n.EN.WindowMaximize != "Maximize" ||
		i18n.EN.WindowRestore != "Restore" ||
		i18n.EN.WindowClose != "Close" {
		t.Fatalf("unexpected EN window controls: %q %q %q %q",
			i18n.EN.WindowMinimize, i18n.EN.WindowMaximize, i18n.EN.WindowRestore, i18n.EN.WindowClose)
	}
	if i18n.ZH.WindowMinimize != "最小化" ||
		i18n.ZH.WindowMaximize != "最大化" ||
		i18n.ZH.WindowRestore != "还原" ||
		i18n.ZH.WindowClose != "关闭" {
		t.Fatalf("unexpected ZH window controls: %q %q %q %q",
			i18n.ZH.WindowMinimize, i18n.ZH.WindowMaximize, i18n.ZH.WindowRestore, i18n.ZH.WindowClose)
	}
}

func TestGPUEngineAndVRAMLabels(t *testing.T) {
	t.Parallel()

	if i18n.EN.GPUEngine3D != "3D" ||
		i18n.EN.GPUEngineCompute != "Compute" ||
		i18n.EN.GPUEngineDecode != "Decode" ||
		i18n.EN.GPUEngineCopy != "Copy" ||
		i18n.EN.GPUEngineRender != "Render" ||
		i18n.EN.GPUEngineTiler != "Tiler" ||
		i18n.EN.VRAMShortLabel != "VRAM" ||
		i18n.EN.RowDedicatedVRAM != "Dedicated VRAM" ||
		i18n.EN.RowUnifiedGPUMem != "Active Unified" ||
		i18n.EN.GPUUnifiedShort != "Unified" ||
		i18n.EN.SectionTopVRAMProcesses != "Top VRAM Processes" ||
		i18n.EN.ProcessUnitVRAM != "VRAM" {
		t.Fatalf("unexpected EN GPU engine/VRAM labels: %+v", i18n.EN)
	}
	if i18n.ZH.GPUEngine3D != "3D" ||
		i18n.ZH.GPUEngineCompute != "计算" ||
		i18n.ZH.GPUEngineDecode != "解码" ||
		i18n.ZH.GPUEngineCopy != "拷贝" ||
		i18n.ZH.GPUEngineRender != "渲染" ||
		i18n.ZH.GPUEngineTiler != "几何" ||
		i18n.ZH.VRAMShortLabel != "显存" ||
		i18n.ZH.RowDedicatedVRAM != "专用显存" ||
		i18n.ZH.RowUnifiedGPUMem != "统一内存活跃" ||
		i18n.ZH.GPUUnifiedShort != "统一" ||
		i18n.ZH.SectionTopVRAMProcesses != "显存占用最高" ||
		i18n.ZH.ProcessUnitVRAM != "显存" ||
		i18n.ZH.ChartGPUHistory != "显卡历史" {
		t.Fatalf("unexpected ZH GPU engine/VRAM labels: %+v", i18n.ZH)
	}
}

func TestResolve_ZeroAlloc(t *testing.T) {
	allocs := testing.AllocsPerRun(1000, func() {
		cat := i18n.Resolve(model.LangAuto, model.LangZH)
		_ = cat.TrayStyleLabel(model.StyleBars)
		_ = cat.WidgetLabel(model.WidgetCPU)
		_ = cat.WidgetLabel(model.WidgetGPU)
		_ = cat.LanguageLabel(model.LangAuto)
		_ = cat.ThemeModeLabel(model.ThemeAuto)
		_ = cat.WidgetLayoutLabel(model.WidgetLayoutCard)
		_ = cat.WidgetCornerLabel(model.WidgetCornerTopLeft)
		_ = cat.NetUnitLabel(model.NetUnitBits)

		cat = i18n.Resolve(model.LangEN, model.LangZH)
		_ = cat.TabAll
		_ = cat.MenuQuit
	})
	if allocs != 0 {
		t.Fatalf("i18n.Resolve + catalog lookups allocs = %v, want 0", allocs)
	}
}
