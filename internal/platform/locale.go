package platform

import (
	"strings"
	"sync"

	"murmur/internal/model"
)

const (
	winPrimaryLangMask    uint16 = 0x03FF
	winPrimaryLangChinese uint16 = 0x04
)

var cachedSystemLanguage = sync.OnceValue(detectSystemLanguage)

// DetectSystemLanguage returns the host operating system's UI display language
// mapped to Murmur's supported concrete languages ([model.LangZH] or
// [model.LangEN]).
//
// Detection runs at most once per process and is cached via [sync.OnceValue] so
// callers never trigger repeated syscalls or subprocesses on hot paths.
func DetectSystemLanguage() model.Language {
	return cachedSystemLanguage()
}

// languageFromWindowsLangID maps a Win32 LANGID returned by
// kernel32!GetUserDefaultUILanguage to a concrete [model.Language]. Any
// Chinese primary language ID (PRIMARYLANGID == 0x04) resolves to
// [model.LangZH]; all other languages fall back to [model.LangEN].
func languageFromWindowsLangID(langID uint16) model.Language {
	if langID&winPrimaryLangMask == winPrimaryLangChinese {
		return model.LangZH
	}
	return model.LangEN
}

// detectLanguageFromEnv inspects POSIX locale environment variables in standard
// precedence order (LC_ALL, LC_MESSAGES, LANG).
func detectLanguageFromEnv(getenv func(string) string) (model.Language, bool) {
	if getenv == nil {
		return 0, false
	}
	for _, key := range [...]string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if lang, ok := parseLocaleTag(getenv(key)); ok {
			return lang, true
		}
	}
	return 0, false
}

// parseLocaleTag parses a POSIX or BCP 47 locale tag (such as "zh_CN.UTF-8",
// "zh-Hans-CN", "en_US.UTF-8", or "ja-JP") into a concrete [model.Language].
// Empty, malformed, charset-only ("UTF-8", "ISO-8859-1", "ASCII"), or neutral
// POSIX ("C", "POSIX") tags return (0, false) so callers can try lower-priority
// fallbacks.
func parseLocaleTag(raw string) (model.Language, bool) {
	tag := strings.TrimSpace(raw)
	tag = strings.Trim(tag, `"'`)
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return 0, false
	}

	tag, _, _ = strings.Cut(tag, ".")
	tag, _, _ = strings.Cut(tag, "@")
	if tag == "" || strings.EqualFold(tag, "c") || strings.EqualFold(tag, "posix") {
		return 0, false
	}

	primary := tag
	if idx := strings.IndexAny(tag, "-_"); idx >= 0 {
		primary = tag[:idx]
	}
	if (len(primary) != 2 && len(primary) != 3) || !isAllASCIIAlpha(primary) {
		return 0, false
	}
	if isNonLanguageLocaleToken(primary) {
		return 0, false
	}
	if isChinesePrimarySubtag(primary) {
		return model.LangZH, true
	}
	return model.LangEN, true
}

func isNonLanguageLocaleToken(primary string) bool {
	return strings.EqualFold(primary, "utf") ||
		strings.EqualFold(primary, "ucs") ||
		strings.EqualFold(primary, "iso")
}

func isChinesePrimarySubtag(primary string) bool {
	return strings.EqualFold(primary, "zh") ||
		strings.EqualFold(primary, "zho") ||
		strings.EqualFold(primary, "cmn") ||
		strings.EqualFold(primary, "yue") ||
		strings.EqualFold(primary, "wuu")
}

// parseAppleLanguagesOutput parses the plist array output of
// `defaults read -g AppleLanguages` in pure Go without regular expressions and
// returns the first recognized preferred language.
func parseAppleLanguagesOutput(raw string) (model.Language, bool) {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.TrimPrefix(trimmed, "(")
	trimmed = strings.TrimSuffix(trimmed, ")")
	for item := range strings.SplitSeq(trimmed, ",") {
		if lang, ok := parseLocaleTag(item); ok {
			return lang, true
		}
	}
	return 0, false
}

func isAllASCIIAlpha(s string) bool {
	for i := range len(s) {
		if !isASCIIAlpha(s[i]) {
			return false
		}
	}
	return true
}
