// Package model defines shared, zero-dependency domain enums and identifiers
// used across configuration, tray rendering, and desktop widget subsystems.
package model

import (
	"encoding"
	"errors"
	"fmt"
	"strings"
)

// ErrInvalidTrayStyle indicates an unrecognized or uninitialized [TrayStyle].
var ErrInvalidTrayStyle = errors.New("model: invalid tray style")

// ErrInvalidLanguage indicates an unrecognized or uninitialized [Language].
var ErrInvalidLanguage = errors.New("model: invalid language")

// ErrInvalidNetUnit indicates an unrecognized or uninitialized [NetUnit].
var ErrInvalidNetUnit = errors.New("model: invalid network unit")

// ErrInvalidThemeMode indicates an unrecognized or uninitialized [ThemeMode].
var ErrInvalidThemeMode = errors.New("model: invalid theme mode")

// ErrInvalidWidgetID indicates an unrecognized or empty [WidgetID].
var ErrInvalidWidgetID = errors.New("model: invalid widget ID")

// ErrInvalidWidgetLayout indicates an unrecognized or uninitialized [WidgetLayout].
var ErrInvalidWidgetLayout = errors.New("model: invalid widget layout")

// TrayStyle selects which compact visualization Murmur renders inside its
// single 32x32 taskbar status icon.
//
// The zero value is invalid so uninitialized configuration structs and omitted
// JSON fields can be distinguished from an explicit user selection.
type TrayStyle uint8

const (
	_ TrayStyle = iota
	StyleBars
	StyleRing
	StyleTextLoad
	StyleTextNet
)

var (
	_ encoding.TextMarshaler   = TrayStyle(0)
	_ encoding.TextUnmarshaler = (*TrayStyle)(nil)
)

// Valid reports whether s is one of the supported taskbar icon styles.
func (s TrayStyle) Valid() bool {
	return s >= StyleBars && s <= StyleTextNet
}

// String returns the canonical configuration token for s, or "unknown" when s
// is invalid.
func (s TrayStyle) String() string {
	switch s {
	case StyleBars:
		return "bars"
	case StyleRing:
		return "ring"
	case StyleTextLoad:
		return "text_load"
	case StyleTextNet:
		return "text_net"
	default:
		return "unknown"
	}
}

// ParseTrayStyle parses a canonical style token ("bars", "ring", "text_load",
// or "text_net"), ignoring surrounding whitespace and ASCII case.
func ParseTrayStyle(s string) (TrayStyle, error) {
	if style, ok := matchTrayStyle(s); ok {
		return style, nil
	}
	if style, ok := matchTrayStyle(strings.ToLower(strings.TrimSpace(s))); ok {
		return style, nil
	}
	return 0, fmt.Errorf("%w: %q", ErrInvalidTrayStyle, s)
}

func matchTrayStyle(s string) (TrayStyle, bool) {
	switch s {
	case "bars":
		return StyleBars, true
	case "ring":
		return StyleRing, true
	case "text_load":
		return StyleTextLoad, true
	case "text_net":
		return StyleTextNet, true
	default:
		return 0, false
	}
}

// MarshalText implements [encoding.TextMarshaler].
func (s TrayStyle) MarshalText() ([]byte, error) {
	switch s {
	case StyleBars:
		return []byte("bars"), nil
	case StyleRing:
		return []byte("ring"), nil
	case StyleTextLoad:
		return []byte("text_load"), nil
	case StyleTextNet:
		return []byte("text_net"), nil
	default:
		return nil, fmt.Errorf("%w: %d", ErrInvalidTrayStyle, uint8(s))
	}
}

// UnmarshalText implements [encoding.TextUnmarshaler].
func (s *TrayStyle) UnmarshalText(text []byte) error {
	if s == nil {
		return fmt.Errorf("%w: nil receiver", ErrInvalidTrayStyle)
	}
	parsed, err := ParseTrayStyle(string(text))
	if err != nil {
		return err
	}
	*s = parsed
	return nil
}

// AllTrayStyles returns all supported taskbar icon styles in canonical display
// order. A fresh slice is returned on each call so callers cannot mutate shared
// package state.
func AllTrayStyles() []TrayStyle {
	return []TrayStyle{
		StyleBars,
		StyleRing,
		StyleTextLoad,
		StyleTextNet,
	}
}

// Language selects Murmur's UI display language preference.
//
// The zero value is invalid so uninitialized configuration structs and omitted
// JSON fields can be distinguished from an explicit user selection.
type Language uint8

const (
	_ Language = iota
	LangAuto
	LangZH
	LangEN
)

var (
	_ encoding.TextMarshaler   = Language(0)
	_ encoding.TextUnmarshaler = (*Language)(nil)
)

// Valid reports whether l is one of the supported language preferences.
func (l Language) Valid() bool {
	return l >= LangAuto && l <= LangEN
}

// String returns the canonical configuration token for l ("auto", "zh-CN", or
// "en"), or "unknown" when l is invalid.
func (l Language) String() string {
	switch l {
	case LangAuto:
		return "auto"
	case LangZH:
		return "zh-CN"
	case LangEN:
		return "en"
	default:
		return "unknown"
	}
}

// ParseLanguage parses a canonical language token ("auto", "zh-CN", or "en"),
// ignoring surrounding whitespace and ASCII case.
func ParseLanguage(s string) (Language, error) {
	if lang, ok := matchLanguageCanonical(s); ok {
		return lang, nil
	}
	if lang, ok := matchLanguageLower(strings.ToLower(strings.TrimSpace(s))); ok {
		return lang, nil
	}
	return 0, fmt.Errorf("%w: %q", ErrInvalidLanguage, s)
}

func matchLanguageCanonical(s string) (Language, bool) {
	switch s {
	case "auto":
		return LangAuto, true
	case "zh-CN":
		return LangZH, true
	case "en":
		return LangEN, true
	default:
		return 0, false
	}
}

func matchLanguageLower(s string) (Language, bool) {
	switch s {
	case "auto":
		return LangAuto, true
	case "zh-cn":
		return LangZH, true
	case "en":
		return LangEN, true
	default:
		return 0, false
	}
}

// MarshalText implements [encoding.TextMarshaler].
func (l Language) MarshalText() ([]byte, error) {
	switch l {
	case LangAuto:
		return []byte("auto"), nil
	case LangZH:
		return []byte("zh-CN"), nil
	case LangEN:
		return []byte("en"), nil
	default:
		return nil, fmt.Errorf("%w: %d", ErrInvalidLanguage, uint8(l))
	}
}

// UnmarshalText implements [encoding.TextUnmarshaler].
func (l *Language) UnmarshalText(text []byte) error {
	if l == nil {
		return fmt.Errorf("%w: nil receiver", ErrInvalidLanguage)
	}
	parsed, err := ParseLanguage(string(text))
	if err != nil {
		return err
	}
	*l = parsed
	return nil
}

// AllLanguages returns all supported language preferences in canonical display
// order. A fresh slice is returned on each call so callers cannot mutate shared
// package state.
func AllLanguages() []Language {
	return []Language{
		LangAuto,
		LangZH,
		LangEN,
	}
}

// NetUnit selects whether Murmur formats network throughput rates in bytes per
// second (B/s) or bits per second (bps).
//
// The zero value is invalid so uninitialized configuration structs and omitted
// JSON fields can be distinguished from an explicit user selection.
type NetUnit uint8

const (
	_ NetUnit = iota
	NetUnitBytes
	NetUnitBits
)

var (
	_ encoding.TextMarshaler   = NetUnit(0)
	_ encoding.TextUnmarshaler = (*NetUnit)(nil)
)

// Valid reports whether u is one of the supported network throughput units.
func (u NetUnit) Valid() bool {
	return u >= NetUnitBytes && u <= NetUnitBits
}

// String returns the canonical configuration token for u ("bytes" or "bits"),
// or "unknown" when u is invalid.
func (u NetUnit) String() string {
	switch u {
	case NetUnitBytes:
		return "bytes"
	case NetUnitBits:
		return "bits"
	default:
		return "unknown"
	}
}

// ParseNetUnit parses a canonical network unit token ("bytes" or "bits"),
// ignoring surrounding whitespace and ASCII case.
func ParseNetUnit(s string) (NetUnit, error) {
	if unit, ok := matchNetUnit(s); ok {
		return unit, nil
	}
	if unit, ok := matchNetUnit(strings.ToLower(strings.TrimSpace(s))); ok {
		return unit, nil
	}
	return 0, fmt.Errorf("%w: %q", ErrInvalidNetUnit, s)
}

func matchNetUnit(s string) (NetUnit, bool) {
	switch s {
	case "bytes":
		return NetUnitBytes, true
	case "bits":
		return NetUnitBits, true
	default:
		return 0, false
	}
}

// MarshalText implements [encoding.TextMarshaler].
func (u NetUnit) MarshalText() ([]byte, error) {
	switch u {
	case NetUnitBytes:
		return []byte("bytes"), nil
	case NetUnitBits:
		return []byte("bits"), nil
	default:
		return nil, fmt.Errorf("%w: %d", ErrInvalidNetUnit, uint8(u))
	}
}

// UnmarshalText implements [encoding.TextUnmarshaler].
func (u *NetUnit) UnmarshalText(text []byte) error {
	if u == nil {
		return fmt.Errorf("%w: nil receiver", ErrInvalidNetUnit)
	}
	parsed, err := ParseNetUnit(string(text))
	if err != nil {
		return err
	}
	*u = parsed
	return nil
}

// AllNetUnits returns all supported network throughput units in canonical
// display order. A fresh slice is returned on each call so callers cannot
// mutate shared package state.
func AllNetUnits() []NetUnit {
	return []NetUnit{
		NetUnitBytes,
		NetUnitBits,
	}
}

// ThemeMode selects Murmur's UI appearance preference across the details panel,
// desktop widgets, preferences window, and native OS controls.
//
// The zero value is invalid so uninitialized configuration structs and omitted
// JSON fields can be distinguished from an explicit user selection.
type ThemeMode uint8

const (
	_ ThemeMode = iota
	ThemeAuto
	ThemeDark
	ThemeLight
)

var (
	_ encoding.TextMarshaler   = ThemeMode(0)
	_ encoding.TextUnmarshaler = (*ThemeMode)(nil)
)

// Valid reports whether m is one of the supported theme modes.
func (m ThemeMode) Valid() bool {
	return m >= ThemeAuto && m <= ThemeLight
}

// String returns the canonical configuration token for m ("auto", "dark", or
// "light"), or "unknown" when m is invalid.
func (m ThemeMode) String() string {
	switch m {
	case ThemeAuto:
		return "auto"
	case ThemeDark:
		return "dark"
	case ThemeLight:
		return "light"
	default:
		return "unknown"
	}
}

// ParseThemeMode parses a theme mode token ("auto", "system", "dark", or
// "light"), ignoring surrounding whitespace and ASCII case.
func ParseThemeMode(s string) (ThemeMode, error) {
	if mode, ok := matchThemeMode(s); ok {
		return mode, nil
	}
	if mode, ok := matchThemeMode(strings.ToLower(strings.TrimSpace(s))); ok {
		return mode, nil
	}
	return 0, fmt.Errorf("%w: %q", ErrInvalidThemeMode, s)
}

func matchThemeMode(s string) (ThemeMode, bool) {
	switch s {
	case "auto", "system":
		return ThemeAuto, true
	case "dark":
		return ThemeDark, true
	case "light":
		return ThemeLight, true
	default:
		return 0, false
	}
}

// MarshalText implements [encoding.TextMarshaler].
func (m ThemeMode) MarshalText() ([]byte, error) {
	switch m {
	case ThemeAuto:
		return []byte("auto"), nil
	case ThemeDark:
		return []byte("dark"), nil
	case ThemeLight:
		return []byte("light"), nil
	default:
		return nil, fmt.Errorf("%w: %d", ErrInvalidThemeMode, uint8(m))
	}
}

// UnmarshalText implements [encoding.TextUnmarshaler].
func (m *ThemeMode) UnmarshalText(text []byte) error {
	if m == nil {
		return fmt.Errorf("%w: nil receiver", ErrInvalidThemeMode)
	}
	parsed, err := ParseThemeMode(string(text))
	if err != nil {
		return err
	}
	*m = parsed
	return nil
}

// AllThemeModes returns all supported theme modes in canonical display order.
// A fresh slice is returned on each call so callers cannot mutate shared
// package state.
func AllThemeModes() []ThemeMode {
	return []ThemeMode{
		ThemeAuto,
		ThemeDark,
		ThemeLight,
	}
}

// WidgetID uniquely identifies one of Murmur's desktop floating widgets.
//
// The zero value ("") is invalid.
type WidgetID string

const (
	WidgetCPU     WidgetID = "cpu"
	WidgetMemory  WidgetID = "memory"
	WidgetNetwork WidgetID = "network"
	WidgetDisk    WidgetID = "disk"
	WidgetGPU     WidgetID = "gpu"
)

// Valid reports whether id is one of the supported desktop widget identifiers.
func (id WidgetID) Valid() bool {
	switch id {
	case WidgetCPU, WidgetMemory, WidgetNetwork, WidgetDisk, WidgetGPU:
		return true
	default:
		return false
	}
}

// String returns the canonical string identifier of id.
func (id WidgetID) String() string {
	return string(id)
}

// ParseWidgetID parses a canonical widget identifier ("cpu", "memory",
// "network", "disk", or "gpu"), ignoring surrounding whitespace and ASCII case.
func ParseWidgetID(s string) (WidgetID, error) {
	if id, ok := matchWidgetID(s); ok {
		return id, nil
	}
	if id, ok := matchWidgetID(strings.ToLower(strings.TrimSpace(s))); ok {
		return id, nil
	}
	return "", fmt.Errorf("%w: %q", ErrInvalidWidgetID, s)
}

func matchWidgetID(s string) (WidgetID, bool) {
	switch s {
	case "cpu":
		return WidgetCPU, true
	case "memory":
		return WidgetMemory, true
	case "network":
		return WidgetNetwork, true
	case "disk":
		return WidgetDisk, true
	case "gpu":
		return WidgetGPU, true
	default:
		return "", false
	}
}

// AllWidgetIDs returns all supported desktop widget identifiers in canonical
// display order. A fresh slice is returned on each call so callers cannot
// mutate shared package state.
func AllWidgetIDs() []WidgetID {
	return []WidgetID{
		WidgetCPU,
		WidgetMemory,
		WidgetNetwork,
		WidgetDisk,
		WidgetGPU,
	}
}

// WidgetLayout selects the presentation form factor of Murmur's unified
// desktop summary widget.
//
// The zero value is invalid so uninitialized configuration structs and omitted
// JSON fields can be distinguished from an explicit user selection.
type WidgetLayout uint8

const (
	_ WidgetLayout = iota
	WidgetLayoutCard
	WidgetLayoutBar
)

var (
	_ encoding.TextMarshaler   = WidgetLayout(0)
	_ encoding.TextUnmarshaler = (*WidgetLayout)(nil)
)

// Valid reports whether l is one of the supported desktop widget layouts.
func (l WidgetLayout) Valid() bool {
	return l >= WidgetLayoutCard && l <= WidgetLayoutBar
}

// String returns the canonical configuration token for l ("card" or "bar"), or
// "unknown" when l is invalid.
func (l WidgetLayout) String() string {
	switch l {
	case WidgetLayoutCard:
		return "card"
	case WidgetLayoutBar:
		return "bar"
	default:
		return "unknown"
	}
}

// ParseWidgetLayout parses a canonical widget layout token ("card" or "bar"),
// ignoring surrounding whitespace and ASCII case.
func ParseWidgetLayout(s string) (WidgetLayout, error) {
	if layout, ok := matchWidgetLayout(s); ok {
		return layout, nil
	}
	if layout, ok := matchWidgetLayout(strings.ToLower(strings.TrimSpace(s))); ok {
		return layout, nil
	}
	return 0, fmt.Errorf("%w: %q", ErrInvalidWidgetLayout, s)
}

func matchWidgetLayout(s string) (WidgetLayout, bool) {
	switch s {
	case "card":
		return WidgetLayoutCard, true
	case "bar":
		return WidgetLayoutBar, true
	default:
		return 0, false
	}
}

// MarshalText implements [encoding.TextMarshaler].
func (l WidgetLayout) MarshalText() ([]byte, error) {
	switch l {
	case WidgetLayoutCard:
		return []byte("card"), nil
	case WidgetLayoutBar:
		return []byte("bar"), nil
	default:
		return nil, fmt.Errorf("%w: %d", ErrInvalidWidgetLayout, uint8(l))
	}
}

// UnmarshalText implements [encoding.TextUnmarshaler].
func (l *WidgetLayout) UnmarshalText(text []byte) error {
	if l == nil {
		return fmt.Errorf("%w: nil receiver", ErrInvalidWidgetLayout)
	}
	parsed, err := ParseWidgetLayout(string(text))
	if err != nil {
		return err
	}
	*l = parsed
	return nil
}

// AllWidgetLayouts returns all supported desktop widget layouts in canonical
// display order. A fresh slice is returned on each call so callers cannot
// mutate shared package state.
func AllWidgetLayouts() []WidgetLayout {
	return []WidgetLayout{
		WidgetLayoutCard,
		WidgetLayoutBar,
	}
}

// WidgetCorner selects a screen corner preset for snapping Murmur's desktop
// summary widget without pointer dragging (WCAG 2.5.7 dragging alternative).
//
// The zero value is invalid so callers can distinguish unset/custom placement
// from an explicit corner preset.
type WidgetCorner uint8

const (
	_ WidgetCorner = iota
	WidgetCornerTopLeft
	WidgetCornerTopRight
	WidgetCornerBottomLeft
	WidgetCornerBottomRight
)

// Valid reports whether c is one of the four supported desktop widget corner
// presets.
func (c WidgetCorner) Valid() bool {
	return c >= WidgetCornerTopLeft && c <= WidgetCornerBottomRight
}

// String returns the canonical token for c ("top_left", "top_right",
// "bottom_left", or "bottom_right"), or "unknown" when c is invalid.
func (c WidgetCorner) String() string {
	switch c {
	case WidgetCornerTopLeft:
		return "top_left"
	case WidgetCornerTopRight:
		return "top_right"
	case WidgetCornerBottomLeft:
		return "bottom_left"
	case WidgetCornerBottomRight:
		return "bottom_right"
	default:
		return "unknown"
	}
}
