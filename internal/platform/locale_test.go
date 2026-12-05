package platform

import (
	"testing"

	"murmur/internal/model"
)

func TestLanguageFromWindowsLangID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		langID uint16
		want   model.Language
	}{
		{name: "zh-CN Simplified PRC", langID: 0x0804, want: model.LangZH},
		{name: "zh-TW Traditional Taiwan", langID: 0x0404, want: model.LangZH},
		{name: "zh-HK Hong Kong", langID: 0x0C04, want: model.LangZH},
		{name: "zh-SG Singapore", langID: 0x1004, want: model.LangZH},
		{name: "zh-MO Macao", langID: 0x1404, want: model.LangZH},
		{name: "zh neutral", langID: 0x7804, want: model.LangZH},
		{name: "en-US", langID: 0x0409, want: model.LangEN},
		{name: "en-GB", langID: 0x0809, want: model.LangEN},
		{name: "ja-JP fallback to EN", langID: 0x0411, want: model.LangEN},
		{name: "zero fallback to EN", langID: 0x0000, want: model.LangEN},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := languageFromWindowsLangID(tc.langID); got != tc.want {
				t.Fatalf("languageFromWindowsLangID(%#04x) = %v, want %v", tc.langID, got, tc.want)
			}
		})
	}
}

func TestParseLocaleTag(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		raw    string
		want   model.Language
		wantOK bool
	}{
		{name: "POSIX zh_CN UTF-8", raw: "zh_CN.UTF-8", want: model.LangZH, wantOK: true},
		{name: "BCP47 zh-Hans-CN", raw: "zh-Hans-CN", want: model.LangZH, wantOK: true},
		{name: "BCP47 zh-Hant-TW", raw: "zh-Hant-TW", want: model.LangZH, wantOK: true},
		{name: "uppercase ZH-CN", raw: "  ZH-CN  ", want: model.LangZH, wantOK: true},
		{name: "quoted zh-Hans", raw: `"zh-Hans"`, want: model.LangZH, wantOK: true},
		{name: "bare zh", raw: "zh", want: model.LangZH, wantOK: true},
		{name: "ISO 639-3 zho", raw: "zho-CN", want: model.LangZH, wantOK: true},
		{name: "ISO 639-3 cmn", raw: "cmn-Hans-CN", want: model.LangZH, wantOK: true},
		{name: "ISO 639-3 yue", raw: "yue-Hant-HK", want: model.LangZH, wantOK: true},
		{name: "ISO 639-3 wuu", raw: "wuu", want: model.LangZH, wantOK: true},
		{name: "POSIX en_US UTF-8", raw: "en_US.UTF-8", want: model.LangEN, wantOK: true},
		{name: "BCP47 en-GB", raw: "en-GB", want: model.LangEN, wantOK: true},
		{name: "non-zh locale ja_JP maps to EN", raw: "ja_JP.UTF-8", want: model.LangEN, wantOK: true},
		{name: "modifier stripped", raw: "fr_FR@euro", want: model.LangEN, wantOK: true},
		{name: "empty ignored", raw: "", want: 0, wantOK: false},
		{name: "whitespace ignored", raw: "   \t\n", want: 0, wantOK: false},
		{name: "POSIX C ignored", raw: "C", want: 0, wantOK: false},
		{name: "POSIX C.UTF-8 ignored", raw: "C.UTF-8", want: 0, wantOK: false},
		{name: "POSIX ignored", raw: "POSIX", want: 0, wantOK: false},
		{name: "macOS UTF-8 encoding ignored", raw: "UTF-8", want: 0, wantOK: false},
		{name: "UTF8 encoding ignored", raw: "UTF8", want: 0, wantOK: false},
		{name: "ASCII encoding ignored", raw: "ASCII", want: 0, wantOK: false},
		{name: "ISO-8859-1 encoding ignored", raw: "ISO-8859-1", want: 0, wantOK: false},
		{name: "UCS-2 encoding ignored", raw: "UCS-2", want: 0, wantOK: false},
		{name: "arbitrary long token foobar ignored", raw: "foobar", want: 0, wantOK: false},
		{name: "numeric malformed ignored", raw: "123_45", want: 0, wantOK: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := parseLocaleTag(tc.raw)
			if ok != tc.wantOK || got != tc.want {
				t.Fatalf("parseLocaleTag(%q) = (%v, %v), want (%v, %v)", tc.raw, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestDetectLanguageFromEnv(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		env    map[string]string
		want   model.Language
		wantOK bool
	}{
		{
			name:   "LC_ALL takes precedence over LANG",
			env:    map[string]string{"LC_ALL": "en_US.UTF-8", "LANG": "zh_CN.UTF-8"},
			want:   model.LangEN,
			wantOK: true,
		},
		{
			name:   "LC_MESSAGES takes precedence over LANG",
			env:    map[string]string{"LC_MESSAGES": "zh_CN.UTF-8", "LANG": "en_US.UTF-8"},
			want:   model.LangZH,
			wantOK: true,
		},
		{
			name:   "neutral LC_ALL falls through to LANG",
			env:    map[string]string{"LC_ALL": "C.UTF-8", "LANG": "zh_CN.UTF-8"},
			want:   model.LangZH,
			wantOK: true,
		},
		{
			name:   "macOS LC_ALL=UTF-8 falls through to LANG=zh_CN.UTF-8",
			env:    map[string]string{"LC_ALL": "UTF-8", "LANG": "zh_CN.UTF-8"},
			want:   model.LangZH,
			wantOK: true,
		},
		{
			name:   "invalid LC_ALL=foobar falls through to LANG=zh_CN.UTF-8",
			env:    map[string]string{"LC_ALL": "foobar", "LANG": "zh_CN.UTF-8"},
			want:   model.LangZH,
			wantOK: true,
		},
		{
			name:   "charset LC_ALL=ASCII falls through to LANG=zh_CN.UTF-8",
			env:    map[string]string{"LC_ALL": "ASCII", "LANG": "zh_CN.UTF-8"},
			want:   model.LangZH,
			wantOK: true,
		},
		{
			name:   "empty env returns false",
			env:    map[string]string{},
			want:   0,
			wantOK: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := detectLanguageFromEnv(func(k string) string { return tc.env[k] })
			if ok != tc.wantOK || got != tc.want {
				t.Fatalf("detectLanguageFromEnv() = (%v, %v), want (%v, %v)", got, ok, tc.want, tc.wantOK)
			}
		})
	}

	if got, ok := detectLanguageFromEnv(nil); ok || got != 0 {
		t.Fatalf("detectLanguageFromEnv(nil) = (%v, %v), want (0, false)", got, ok)
	}
}

func TestParseAppleLanguagesOutput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		raw    string
		want   model.Language
		wantOK bool
	}{
		{
			name:   "multiline zh-Hans-CN first",
			raw:    "(\n    \"zh-Hans-CN\",\n    \"en-US\"\n)\n",
			want:   model.LangZH,
			wantOK: true,
		},
		{
			name:   "multiline en-US first",
			raw:    "(\n    \"en-US\",\n    \"zh-Hans-CN\"\n)\n",
			want:   model.LangEN,
			wantOK: true,
		},
		{
			name:   "single-line unquoted",
			raw:    `(zh-Hans, en)`,
			want:   model.LangZH,
			wantOK: true,
		},
		{
			name:   "empty plist array",
			raw:    "(\n)\n",
			want:   0,
			wantOK: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := parseAppleLanguagesOutput(tc.raw)
			if ok != tc.wantOK || got != tc.want {
				t.Fatalf("parseAppleLanguagesOutput(%q) = (%v, %v), want (%v, %v)", tc.raw, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestDetectSystemLanguage_ReturnsConcreteLanguage(t *testing.T) {
	t.Parallel()

	got := DetectSystemLanguage()
	if got != model.LangZH && got != model.LangEN {
		t.Fatalf("DetectSystemLanguage() = %v, want LangZH or LangEN", got)
	}
	if second := DetectSystemLanguage(); second != got {
		t.Fatalf("DetectSystemLanguage() not cached consistently: %v != %v", second, got)
	}
}
