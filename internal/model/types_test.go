package model_test

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"murmur/internal/model"
)

func TestTrayStyle_ValidAndString(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		style     model.TrayStyle
		wantValid bool
		wantStr   string
	}{
		{name: "zero value invalid", style: 0, wantValid: false, wantStr: "unknown"},
		{name: "bars", style: model.StyleBars, wantValid: true, wantStr: "bars"},
		{name: "ring", style: model.StyleRing, wantValid: true, wantStr: "ring"},
		{name: "text load", style: model.StyleTextLoad, wantValid: true, wantStr: "text_load"},
		{name: "text net", style: model.StyleTextNet, wantValid: true, wantStr: "text_net"},
		{name: "out of range", style: model.TrayStyle(99), wantValid: false, wantStr: "unknown"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.style.Valid(); got != tc.wantValid {
				t.Fatalf("TrayStyle(%d).Valid() = %v, want %v", tc.style, got, tc.wantValid)
			}
			if got := tc.style.String(); got != tc.wantStr {
				t.Fatalf("TrayStyle(%d).String() = %q, want %q", tc.style, got, tc.wantStr)
			}
		})
	}
}

func TestParseTrayStyle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		want    model.TrayStyle
		wantErr bool
	}{
		{name: "canonical bars", input: "bars", want: model.StyleBars},
		{name: "canonical ring", input: "ring", want: model.StyleRing},
		{name: "canonical text_load", input: "text_load", want: model.StyleTextLoad},
		{name: "canonical text_net", input: "text_net", want: model.StyleTextNet},
		{name: "trimmed uppercase", input: "  TEXT_NET\n", want: model.StyleTextNet},
		{name: "mixed case ring", input: "Ring", want: model.StyleRing},
		{name: "empty string", input: "", wantErr: true},
		{name: "unknown token", input: "unknown", wantErr: true},
		{name: "unsupported style", input: "sparkline", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := model.ParseTrayStyle(tc.input)
			if tc.wantErr {
				if !errors.Is(err, model.ErrInvalidTrayStyle) {
					t.Fatalf("ParseTrayStyle(%q) error = %v, want ErrInvalidTrayStyle", tc.input, err)
				}
				if got != 0 {
					t.Fatalf("ParseTrayStyle(%q) = %v on error, want 0", tc.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseTrayStyle(%q) unexpected error: %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("ParseTrayStyle(%q) = %v, want %v", tc.input, got, tc.want)
			}
		})
	}
}

func TestParseTrayStyle_CanonicalZeroAllocs(t *testing.T) {
	allocs := testing.AllocsPerRun(1000, func() {
		_, _ = model.ParseTrayStyle("bars")
		_, _ = model.ParseTrayStyle("ring")
		_, _ = model.ParseTrayStyle("text_load")
		_, _ = model.ParseTrayStyle("text_net")
	})
	if allocs != 0 {
		t.Fatalf("ParseTrayStyle canonical allocs = %v, want 0", allocs)
	}
}

func TestTrayStyle_TextAndJSONRoundTrip(t *testing.T) {
	t.Parallel()

	type sampleConfig struct {
		Style model.TrayStyle `json:"style"`
	}

	for _, style := range model.AllTrayStyles() {
		text, err := style.MarshalText()
		if err != nil {
			t.Fatalf("%v.MarshalText() unexpected error: %v", style, err)
		}

		var decoded model.TrayStyle
		if err := decoded.UnmarshalText(text); err != nil {
			t.Fatalf("UnmarshalText(%q) unexpected error: %v", text, err)
		}
		if decoded != style {
			t.Fatalf("round-trip style = %v, want %v", decoded, style)
		}

		rawJSON, err := json.Marshal(sampleConfig{Style: style})
		if err != nil {
			t.Fatalf("json.Marshal(%v) unexpected error: %v", style, err)
		}
		var parsed sampleConfig
		if err := json.Unmarshal(rawJSON, &parsed); err != nil {
			t.Fatalf("json.Unmarshal(%s) unexpected error: %v", rawJSON, err)
		}
		if parsed.Style != style {
			t.Fatalf("JSON round-trip style = %v, want %v", parsed.Style, style)
		}
	}

	t.Run("marshal rejects invalid style", func(t *testing.T) {
		t.Parallel()
		var zero model.TrayStyle
		if _, err := zero.MarshalText(); !errors.Is(err, model.ErrInvalidTrayStyle) {
			t.Fatalf("zero.MarshalText() error = %v, want ErrInvalidTrayStyle", err)
		}
	})

	t.Run("unmarshal preserves receiver on error and guards nil", func(t *testing.T) {
		t.Parallel()
		existing := model.StyleRing
		if err := existing.UnmarshalText([]byte("bogus")); !errors.Is(err, model.ErrInvalidTrayStyle) {
			t.Fatalf("UnmarshalText(bogus) error = %v, want ErrInvalidTrayStyle", err)
		}
		if existing != model.StyleRing {
			t.Fatalf("receiver mutated on error: got %v, want %v", existing, model.StyleRing)
		}

		var nilPtr *model.TrayStyle
		if err := nilPtr.UnmarshalText([]byte("bars")); !errors.Is(err, model.ErrInvalidTrayStyle) {
			t.Fatalf("nilPtr.UnmarshalText error = %v, want ErrInvalidTrayStyle", err)
		}
	})
}

func TestAllTrayStyles(t *testing.T) {
	t.Parallel()

	all := model.AllTrayStyles()
	want := []model.TrayStyle{
		model.StyleBars,
		model.StyleRing,
		model.StyleTextLoad,
		model.StyleTextNet,
	}
	if !slices.Equal(all, want) {
		t.Fatalf("AllTrayStyles() = %v, want %v", all, want)
	}
	for _, s := range all {
		if !s.Valid() {
			t.Fatalf("AllTrayStyles() element %v is not valid", s)
		}
	}

	all[0] = 0
	if got := model.AllTrayStyles(); got[0] != model.StyleBars {
		t.Fatalf("AllTrayStyles() aliased internal backing slice: got %v", got)
	}
}

func TestWidgetID_ValidAndAllWidgetIDs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		id        model.WidgetID
		wantValid bool
		wantStr   string
	}{
		{name: "empty invalid", id: "", wantValid: false, wantStr: ""},
		{name: "cpu", id: model.WidgetCPU, wantValid: true, wantStr: "cpu"},
		{name: "memory", id: model.WidgetMemory, wantValid: true, wantStr: "memory"},
		{name: "network", id: model.WidgetNetwork, wantValid: true, wantStr: "network"},
		{name: "disk", id: model.WidgetDisk, wantValid: true, wantStr: "disk"},
		{name: "gpu", id: model.WidgetGPU, wantValid: true, wantStr: "gpu"},
		{name: "uppercase rejected", id: "CPU", wantValid: false, wantStr: "CPU"},
		{name: "unknown rejected", id: "temp", wantValid: false, wantStr: "temp"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.id.Valid(); got != tc.wantValid {
				t.Fatalf("WidgetID(%q).Valid() = %v, want %v", tc.id, got, tc.wantValid)
			}
			if got := tc.id.String(); got != tc.wantStr {
				t.Fatalf("WidgetID(%q).String() = %q, want %q", tc.id, got, tc.wantStr)
			}
		})
	}

	all := model.AllWidgetIDs()
	want := []model.WidgetID{
		model.WidgetCPU,
		model.WidgetMemory,
		model.WidgetNetwork,
		model.WidgetDisk,
		model.WidgetGPU,
	}
	if !slices.Equal(all, want) {
		t.Fatalf("AllWidgetIDs() = %v, want %v", all, want)
	}

	all[0] = "tampered"
	if got := model.AllWidgetIDs(); got[0] != model.WidgetCPU {
		t.Fatalf("AllWidgetIDs() aliased internal backing slice: got %v", got)
	}
}

func TestParseWidgetID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		want    model.WidgetID
		wantErr bool
	}{
		{name: "canonical cpu", input: "cpu", want: model.WidgetCPU},
		{name: "canonical memory", input: "memory", want: model.WidgetMemory},
		{name: "canonical network", input: "network", want: model.WidgetNetwork},
		{name: "canonical disk", input: "disk", want: model.WidgetDisk},
		{name: "canonical gpu", input: "gpu", want: model.WidgetGPU},
		{name: "trimmed uppercase gpu", input: "  GPU\n", want: model.WidgetGPU},
		{name: "mixed case memory", input: " Memory ", want: model.WidgetMemory},
		{name: "empty string", input: "", wantErr: true},
		{name: "unknown token", input: "temp", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := model.ParseWidgetID(tc.input)
			if tc.wantErr {
				if !errors.Is(err, model.ErrInvalidWidgetID) {
					t.Fatalf("ParseWidgetID(%q) error = %v, want ErrInvalidWidgetID", tc.input, err)
				}
				if got != "" {
					t.Fatalf("ParseWidgetID(%q) = %q on error, want empty", tc.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseWidgetID(%q) unexpected error: %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("ParseWidgetID(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestParseWidgetID_CanonicalZeroAllocs(t *testing.T) {
	allocs := testing.AllocsPerRun(1000, func() {
		_, _ = model.ParseWidgetID("cpu")
		_, _ = model.ParseWidgetID("memory")
		_, _ = model.ParseWidgetID("network")
		_, _ = model.ParseWidgetID("disk")
		_, _ = model.ParseWidgetID("gpu")
	})
	if allocs != 0 {
		t.Fatalf("ParseWidgetID canonical allocs = %v, want 0", allocs)
	}
}

func TestLanguage_ValidAndString(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		lang      model.Language
		wantValid bool
		wantStr   string
	}{
		{name: "zero value invalid", lang: 0, wantValid: false, wantStr: "unknown"},
		{name: "auto", lang: model.LangAuto, wantValid: true, wantStr: "auto"},
		{name: "zh-CN", lang: model.LangZH, wantValid: true, wantStr: "zh-CN"},
		{name: "en", lang: model.LangEN, wantValid: true, wantStr: "en"},
		{name: "out of range", lang: model.Language(99), wantValid: false, wantStr: "unknown"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.lang.Valid(); got != tc.wantValid {
				t.Fatalf("Language(%d).Valid() = %v, want %v", tc.lang, got, tc.wantValid)
			}
			if got := tc.lang.String(); got != tc.wantStr {
				t.Fatalf("Language(%d).String() = %q, want %q", tc.lang, got, tc.wantStr)
			}
		})
	}
}

func TestParseLanguage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		want    model.Language
		wantErr bool
	}{
		{name: "canonical auto", input: "auto", want: model.LangAuto},
		{name: "canonical zh-CN", input: "zh-CN", want: model.LangZH},
		{name: "canonical en", input: "en", want: model.LangEN},
		{name: "trimmed uppercase auto", input: "  AUTO\n", want: model.LangAuto},
		{name: "lowercase zh-cn", input: "zh-cn", want: model.LangZH},
		{name: "uppercase ZH-CN", input: " ZH-CN ", want: model.LangZH},
		{name: "uppercase EN", input: "EN", want: model.LangEN},
		{name: "empty string", input: "", wantErr: true},
		{name: "unknown token", input: "unknown", wantErr: true},
		{name: "unsupported locale", input: "ja-JP", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := model.ParseLanguage(tc.input)
			if tc.wantErr {
				if !errors.Is(err, model.ErrInvalidLanguage) {
					t.Fatalf("ParseLanguage(%q) error = %v, want ErrInvalidLanguage", tc.input, err)
				}
				if got != 0 {
					t.Fatalf("ParseLanguage(%q) = %v on error, want 0", tc.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseLanguage(%q) unexpected error: %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("ParseLanguage(%q) = %v, want %v", tc.input, got, tc.want)
			}
		})
	}
}

func TestParseLanguage_CanonicalZeroAllocs(t *testing.T) {
	allocs := testing.AllocsPerRun(1000, func() {
		_, _ = model.ParseLanguage("auto")
		_, _ = model.ParseLanguage("zh-CN")
		_, _ = model.ParseLanguage("en")
	})
	if allocs != 0 {
		t.Fatalf("ParseLanguage canonical allocs = %v, want 0", allocs)
	}
}

func TestLanguage_TextAndJSONRoundTrip(t *testing.T) {
	t.Parallel()

	type sampleConfig struct {
		Language model.Language `json:"language"`
	}

	for _, lang := range model.AllLanguages() {
		text, err := lang.MarshalText()
		if err != nil {
			t.Fatalf("%v.MarshalText() unexpected error: %v", lang, err)
		}

		var decoded model.Language
		if err := decoded.UnmarshalText(text); err != nil {
			t.Fatalf("UnmarshalText(%q) unexpected error: %v", text, err)
		}
		if decoded != lang {
			t.Fatalf("round-trip language = %v, want %v", decoded, lang)
		}

		rawJSON, err := json.Marshal(sampleConfig{Language: lang})
		if err != nil {
			t.Fatalf("json.Marshal(%v) unexpected error: %v", lang, err)
		}
		var parsed sampleConfig
		if err := json.Unmarshal(rawJSON, &parsed); err != nil {
			t.Fatalf("json.Unmarshal(%s) unexpected error: %v", rawJSON, err)
		}
		if parsed.Language != lang {
			t.Fatalf("JSON round-trip language = %v, want %v", parsed.Language, lang)
		}
	}

	t.Run("marshal rejects invalid language", func(t *testing.T) {
		t.Parallel()
		var zero model.Language
		if _, err := zero.MarshalText(); !errors.Is(err, model.ErrInvalidLanguage) {
			t.Fatalf("zero.MarshalText() error = %v, want ErrInvalidLanguage", err)
		}
	})

	t.Run("unmarshal preserves receiver on error and guards nil", func(t *testing.T) {
		t.Parallel()
		existing := model.LangZH
		if err := existing.UnmarshalText([]byte("bogus")); !errors.Is(err, model.ErrInvalidLanguage) {
			t.Fatalf("UnmarshalText(bogus) error = %v, want ErrInvalidLanguage", err)
		}
		if existing != model.LangZH {
			t.Fatalf("receiver mutated on error: got %v, want %v", existing, model.LangZH)
		}

		var nilPtr *model.Language
		if err := nilPtr.UnmarshalText([]byte("en")); !errors.Is(err, model.ErrInvalidLanguage) {
			t.Fatalf("nilPtr.UnmarshalText error = %v, want ErrInvalidLanguage", err)
		}
	})
}

func TestAllLanguages(t *testing.T) {
	t.Parallel()

	all := model.AllLanguages()
	want := []model.Language{
		model.LangAuto,
		model.LangZH,
		model.LangEN,
	}
	if !slices.Equal(all, want) {
		t.Fatalf("AllLanguages() = %v, want %v", all, want)
	}
	for _, l := range all {
		if !l.Valid() {
			t.Fatalf("AllLanguages() element %v is not valid", l)
		}
	}

	all[0] = 0
	if got := model.AllLanguages(); got[0] != model.LangAuto {
		t.Fatalf("AllLanguages() aliased internal backing slice: got %v", got)
	}
}

func TestNetUnit_ValidAndString(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		unit      model.NetUnit
		wantValid bool
		wantStr   string
	}{
		{name: "zero value invalid", unit: 0, wantValid: false, wantStr: "unknown"},
		{name: "bytes", unit: model.NetUnitBytes, wantValid: true, wantStr: "bytes"},
		{name: "bits", unit: model.NetUnitBits, wantValid: true, wantStr: "bits"},
		{name: "out of range", unit: model.NetUnit(99), wantValid: false, wantStr: "unknown"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.unit.Valid(); got != tc.wantValid {
				t.Fatalf("NetUnit(%d).Valid() = %v, want %v", tc.unit, got, tc.wantValid)
			}
			if got := tc.unit.String(); got != tc.wantStr {
				t.Fatalf("NetUnit(%d).String() = %q, want %q", tc.unit, got, tc.wantStr)
			}
		})
	}
}

func TestParseNetUnit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		want    model.NetUnit
		wantErr bool
	}{
		{name: "canonical bytes", input: "bytes", want: model.NetUnitBytes},
		{name: "canonical bits", input: "bits", want: model.NetUnitBits},
		{name: "trimmed uppercase bytes", input: "  BYTES\n", want: model.NetUnitBytes},
		{name: "mixed case bits", input: " Bits ", want: model.NetUnitBits},
		{name: "empty string", input: "", wantErr: true},
		{name: "unknown token", input: "unknown", wantErr: true},
		{name: "display suffix rejected", input: "bps", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := model.ParseNetUnit(tc.input)
			if tc.wantErr {
				if !errors.Is(err, model.ErrInvalidNetUnit) {
					t.Fatalf("ParseNetUnit(%q) error = %v, want ErrInvalidNetUnit", tc.input, err)
				}
				if got != 0 {
					t.Fatalf("ParseNetUnit(%q) = %v on error, want 0", tc.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseNetUnit(%q) unexpected error: %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("ParseNetUnit(%q) = %v, want %v", tc.input, got, tc.want)
			}
		})
	}
}

func TestParseNetUnit_CanonicalZeroAllocs(t *testing.T) {
	allocs := testing.AllocsPerRun(1000, func() {
		_, _ = model.ParseNetUnit("bytes")
		_, _ = model.ParseNetUnit("bits")
	})
	if allocs != 0 {
		t.Fatalf("ParseNetUnit canonical allocs = %v, want 0", allocs)
	}
}

func TestNetUnit_TextAndJSONRoundTrip(t *testing.T) {
	t.Parallel()

	type sampleConfig struct {
		NetUnit model.NetUnit `json:"net_unit"`
	}

	for _, unit := range model.AllNetUnits() {
		text, err := unit.MarshalText()
		if err != nil {
			t.Fatalf("%v.MarshalText() unexpected error: %v", unit, err)
		}

		var decoded model.NetUnit
		if err := decoded.UnmarshalText(text); err != nil {
			t.Fatalf("UnmarshalText(%q) unexpected error: %v", text, err)
		}
		if decoded != unit {
			t.Fatalf("round-trip net unit = %v, want %v", decoded, unit)
		}

		rawJSON, err := json.Marshal(sampleConfig{NetUnit: unit})
		if err != nil {
			t.Fatalf("json.Marshal(%v) unexpected error: %v", unit, err)
		}
		var parsed sampleConfig
		if err := json.Unmarshal(rawJSON, &parsed); err != nil {
			t.Fatalf("json.Unmarshal(%s) unexpected error: %v", rawJSON, err)
		}
		if parsed.NetUnit != unit {
			t.Fatalf("JSON round-trip net unit = %v, want %v", parsed.NetUnit, unit)
		}
	}

	t.Run("marshal rejects invalid net unit", func(t *testing.T) {
		t.Parallel()
		var zero model.NetUnit
		if _, err := zero.MarshalText(); !errors.Is(err, model.ErrInvalidNetUnit) {
			t.Fatalf("zero.MarshalText() error = %v, want ErrInvalidNetUnit", err)
		}
	})

	t.Run("unmarshal preserves receiver on error and guards nil", func(t *testing.T) {
		t.Parallel()
		existing := model.NetUnitBits
		if err := existing.UnmarshalText([]byte("bogus")); !errors.Is(err, model.ErrInvalidNetUnit) {
			t.Fatalf("UnmarshalText(bogus) error = %v, want ErrInvalidNetUnit", err)
		}
		if existing != model.NetUnitBits {
			t.Fatalf("receiver mutated on error: got %v, want %v", existing, model.NetUnitBits)
		}

		var nilPtr *model.NetUnit
		if err := nilPtr.UnmarshalText([]byte("bytes")); !errors.Is(err, model.ErrInvalidNetUnit) {
			t.Fatalf("nilPtr.UnmarshalText error = %v, want ErrInvalidNetUnit", err)
		}
	})
}

func TestAllNetUnits(t *testing.T) {
	t.Parallel()

	all := model.AllNetUnits()
	want := []model.NetUnit{
		model.NetUnitBytes,
		model.NetUnitBits,
	}
	if !slices.Equal(all, want) {
		t.Fatalf("AllNetUnits() = %v, want %v", all, want)
	}
	for _, u := range all {
		if !u.Valid() {
			t.Fatalf("AllNetUnits() element %v is not valid", u)
		}
	}

	all[0] = 0
	if got := model.AllNetUnits(); got[0] != model.NetUnitBytes {
		t.Fatalf("AllNetUnits() aliased internal backing slice: got %v", got)
	}
}

func TestThemeMode_ValidAndString(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		mode      model.ThemeMode
		wantValid bool
		wantStr   string
	}{
		{name: "zero value invalid", mode: 0, wantValid: false, wantStr: "unknown"},
		{name: "auto", mode: model.ThemeAuto, wantValid: true, wantStr: "auto"},
		{name: "dark", mode: model.ThemeDark, wantValid: true, wantStr: "dark"},
		{name: "light", mode: model.ThemeLight, wantValid: true, wantStr: "light"},
		{name: "out of range", mode: model.ThemeMode(99), wantValid: false, wantStr: "unknown"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.mode.Valid(); got != tc.wantValid {
				t.Fatalf("ThemeMode(%d).Valid() = %v, want %v", tc.mode, got, tc.wantValid)
			}
			if got := tc.mode.String(); got != tc.wantStr {
				t.Fatalf("ThemeMode(%d).String() = %q, want %q", tc.mode, got, tc.wantStr)
			}
		})
	}
}

func TestParseThemeMode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		want    model.ThemeMode
		wantErr bool
	}{
		{name: "canonical auto", input: "auto", want: model.ThemeAuto},
		{name: "canonical system alias", input: "system", want: model.ThemeAuto},
		{name: "canonical dark", input: "dark", want: model.ThemeDark},
		{name: "canonical light", input: "light", want: model.ThemeLight},
		{name: "trimmed uppercase auto", input: "  AUTO\n", want: model.ThemeAuto},
		{name: "trimmed mixed case system", input: " System ", want: model.ThemeAuto},
		{name: "uppercase dark", input: "DARK", want: model.ThemeDark},
		{name: "mixed case light", input: " Light\t", want: model.ThemeLight},
		{name: "empty string", input: "", wantErr: true},
		{name: "unknown token", input: "unknown", wantErr: true},
		{name: "unsupported mode", input: "sepia", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := model.ParseThemeMode(tc.input)
			if tc.wantErr {
				if !errors.Is(err, model.ErrInvalidThemeMode) {
					t.Fatalf("ParseThemeMode(%q) error = %v, want ErrInvalidThemeMode", tc.input, err)
				}
				if got != 0 {
					t.Fatalf("ParseThemeMode(%q) = %v on error, want 0", tc.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseThemeMode(%q) unexpected error: %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("ParseThemeMode(%q) = %v, want %v", tc.input, got, tc.want)
			}
		})
	}
}

func TestParseThemeMode_CanonicalZeroAllocs(t *testing.T) {
	allocs := testing.AllocsPerRun(1000, func() {
		_, _ = model.ParseThemeMode("auto")
		_, _ = model.ParseThemeMode("system")
		_, _ = model.ParseThemeMode("dark")
		_, _ = model.ParseThemeMode("light")
	})
	if allocs != 0 {
		t.Fatalf("ParseThemeMode canonical allocs = %v, want 0", allocs)
	}
}

func TestThemeMode_TextAndJSONRoundTrip(t *testing.T) {
	t.Parallel()

	type sampleConfig struct {
		Theme model.ThemeMode `json:"theme"`
	}

	for _, mode := range model.AllThemeModes() {
		text, err := mode.MarshalText()
		if err != nil {
			t.Fatalf("%v.MarshalText() unexpected error: %v", mode, err)
		}

		var decoded model.ThemeMode
		if err := decoded.UnmarshalText(text); err != nil {
			t.Fatalf("UnmarshalText(%q) unexpected error: %v", text, err)
		}
		if decoded != mode {
			t.Fatalf("round-trip theme mode = %v, want %v", decoded, mode)
		}

		rawJSON, err := json.Marshal(sampleConfig{Theme: mode})
		if err != nil {
			t.Fatalf("json.Marshal(%v) unexpected error: %v", mode, err)
		}
		var parsed sampleConfig
		if err := json.Unmarshal(rawJSON, &parsed); err != nil {
			t.Fatalf("json.Unmarshal(%s) unexpected error: %v", rawJSON, err)
		}
		if parsed.Theme != mode {
			t.Fatalf("JSON round-trip theme mode = %v, want %v", parsed.Theme, mode)
		}
	}

	t.Run("marshal rejects invalid theme mode", func(t *testing.T) {
		t.Parallel()
		var zero model.ThemeMode
		if _, err := zero.MarshalText(); !errors.Is(err, model.ErrInvalidThemeMode) {
			t.Fatalf("zero.MarshalText() error = %v, want ErrInvalidThemeMode", err)
		}
	})

	t.Run("unmarshal preserves receiver on error and guards nil", func(t *testing.T) {
		t.Parallel()
		existing := model.ThemeDark
		if err := existing.UnmarshalText([]byte("bogus")); !errors.Is(err, model.ErrInvalidThemeMode) {
			t.Fatalf("UnmarshalText(bogus) error = %v, want ErrInvalidThemeMode", err)
		}
		if existing != model.ThemeDark {
			t.Fatalf("receiver mutated on error: got %v, want %v", existing, model.ThemeDark)
		}

		var nilPtr *model.ThemeMode
		if err := nilPtr.UnmarshalText([]byte("light")); !errors.Is(err, model.ErrInvalidThemeMode) {
			t.Fatalf("nilPtr.UnmarshalText error = %v, want ErrInvalidThemeMode", err)
		}
	})
}

func TestAllThemeModes(t *testing.T) {
	t.Parallel()

	all := model.AllThemeModes()
	want := []model.ThemeMode{
		model.ThemeAuto,
		model.ThemeDark,
		model.ThemeLight,
	}
	if !slices.Equal(all, want) {
		t.Fatalf("AllThemeModes() = %v, want %v", all, want)
	}
	for _, m := range all {
		if !m.Valid() {
			t.Fatalf("AllThemeModes() element %v is not valid", m)
		}
	}

	all[0] = 0
	if got := model.AllThemeModes(); got[0] != model.ThemeAuto {
		t.Fatalf("AllThemeModes() aliased internal backing slice: got %v", got)
	}
}

func TestWidgetLayout_ValidAndString(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		layout    model.WidgetLayout
		wantValid bool
		wantStr   string
	}{
		{name: "zero value invalid", layout: 0, wantValid: false, wantStr: "unknown"},
		{name: "card", layout: model.WidgetLayoutCard, wantValid: true, wantStr: "card"},
		{name: "bar", layout: model.WidgetLayoutBar, wantValid: true, wantStr: "bar"},
		{name: "out of range", layout: model.WidgetLayout(99), wantValid: false, wantStr: "unknown"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.layout.Valid(); got != tc.wantValid {
				t.Fatalf("WidgetLayout(%d).Valid() = %v, want %v", tc.layout, got, tc.wantValid)
			}
			if got := tc.layout.String(); got != tc.wantStr {
				t.Fatalf("WidgetLayout(%d).String() = %q, want %q", tc.layout, got, tc.wantStr)
			}
		})
	}
}

func TestParseWidgetLayout(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		want    model.WidgetLayout
		wantErr bool
	}{
		{name: "canonical card", input: "card", want: model.WidgetLayoutCard},
		{name: "canonical bar", input: "bar", want: model.WidgetLayoutBar},
		{name: "trimmed uppercase card", input: "  CARD\n", want: model.WidgetLayoutCard},
		{name: "mixed case bar", input: " Bar\t", want: model.WidgetLayoutBar},
		{name: "empty string", input: "", wantErr: true},
		{name: "unknown token", input: "unknown", wantErr: true},
		{name: "unsupported layout", input: "grid", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := model.ParseWidgetLayout(tc.input)
			if tc.wantErr {
				if !errors.Is(err, model.ErrInvalidWidgetLayout) {
					t.Fatalf("ParseWidgetLayout(%q) error = %v, want ErrInvalidWidgetLayout", tc.input, err)
				}
				if got != 0 {
					t.Fatalf("ParseWidgetLayout(%q) = %v on error, want 0", tc.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseWidgetLayout(%q) unexpected error: %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("ParseWidgetLayout(%q) = %v, want %v", tc.input, got, tc.want)
			}
		})
	}
}

func TestParseWidgetLayout_CanonicalZeroAllocs(t *testing.T) {
	allocs := testing.AllocsPerRun(1000, func() {
		_, _ = model.ParseWidgetLayout("card")
		_, _ = model.ParseWidgetLayout("bar")
	})
	if allocs != 0 {
		t.Fatalf("ParseWidgetLayout canonical allocs = %v, want 0", allocs)
	}
}

func TestWidgetLayout_TextAndJSONRoundTrip(t *testing.T) {
	t.Parallel()

	type sampleConfig struct {
		Layout model.WidgetLayout `json:"widget_layout"`
	}

	for _, layout := range model.AllWidgetLayouts() {
		text, err := layout.MarshalText()
		if err != nil {
			t.Fatalf("%v.MarshalText() unexpected error: %v", layout, err)
		}

		var decoded model.WidgetLayout
		if err := decoded.UnmarshalText(text); err != nil {
			t.Fatalf("UnmarshalText(%q) unexpected error: %v", text, err)
		}
		if decoded != layout {
			t.Fatalf("round-trip layout = %v, want %v", decoded, layout)
		}

		rawJSON, err := json.Marshal(sampleConfig{Layout: layout})
		if err != nil {
			t.Fatalf("json.Marshal(%v) unexpected error: %v", layout, err)
		}
		var parsed sampleConfig
		if err := json.Unmarshal(rawJSON, &parsed); err != nil {
			t.Fatalf("json.Unmarshal(%s) unexpected error: %v", rawJSON, err)
		}
		if parsed.Layout != layout {
			t.Fatalf("JSON round-trip layout = %v, want %v", parsed.Layout, layout)
		}
	}

	t.Run("marshal rejects invalid widget layout", func(t *testing.T) {
		t.Parallel()
		var zero model.WidgetLayout
		if _, err := zero.MarshalText(); !errors.Is(err, model.ErrInvalidWidgetLayout) {
			t.Fatalf("zero.MarshalText() error = %v, want ErrInvalidWidgetLayout", err)
		}
	})

	t.Run("unmarshal preserves receiver on error and guards nil", func(t *testing.T) {
		t.Parallel()
		existing := model.WidgetLayoutBar
		if err := existing.UnmarshalText([]byte("bogus")); !errors.Is(err, model.ErrInvalidWidgetLayout) {
			t.Fatalf("UnmarshalText(bogus) error = %v, want ErrInvalidWidgetLayout", err)
		}
		if existing != model.WidgetLayoutBar {
			t.Fatalf("receiver mutated on error: got %v, want %v", existing, model.WidgetLayoutBar)
		}

		var nilPtr *model.WidgetLayout
		if err := nilPtr.UnmarshalText([]byte("card")); !errors.Is(err, model.ErrInvalidWidgetLayout) {
			t.Fatalf("nilPtr.UnmarshalText error = %v, want ErrInvalidWidgetLayout", err)
		}
	})
}

func TestAllWidgetLayouts(t *testing.T) {
	t.Parallel()

	all := model.AllWidgetLayouts()
	want := []model.WidgetLayout{
		model.WidgetLayoutCard,
		model.WidgetLayoutBar,
	}
	if !slices.Equal(all, want) {
		t.Fatalf("AllWidgetLayouts() = %v, want %v", all, want)
	}
	for _, l := range all {
		if !l.Valid() {
			t.Fatalf("AllWidgetLayouts() element %v is not valid", l)
		}
	}

	all[0] = 0
	if got := model.AllWidgetLayouts(); got[0] != model.WidgetLayoutCard {
		t.Fatalf("AllWidgetLayouts() aliased internal backing slice: got %v", got)
	}
}

func TestWidgetCorner_ValidAndString(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		corner    model.WidgetCorner
		wantValid bool
		wantStr   string
	}{
		{name: "zero value invalid", corner: 0, wantValid: false, wantStr: "unknown"},
		{name: "top_left", corner: model.WidgetCornerTopLeft, wantValid: true, wantStr: "top_left"},
		{name: "top_right", corner: model.WidgetCornerTopRight, wantValid: true, wantStr: "top_right"},
		{name: "bottom_left", corner: model.WidgetCornerBottomLeft, wantValid: true, wantStr: "bottom_left"},
		{name: "bottom_right", corner: model.WidgetCornerBottomRight, wantValid: true, wantStr: "bottom_right"},
		{name: "out of range", corner: model.WidgetCorner(99), wantValid: false, wantStr: "unknown"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.corner.Valid(); got != tc.wantValid {
				t.Fatalf("WidgetCorner(%d).Valid() = %v, want %v", tc.corner, got, tc.wantValid)
			}
			if got := tc.corner.String(); got != tc.wantStr {
				t.Fatalf("WidgetCorner(%d).String() = %q, want %q", tc.corner, got, tc.wantStr)
			}
		})
	}
}
