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

// WidgetID uniquely identifies one of Murmur's desktop floating widgets.
//
// The zero value ("") is invalid.
type WidgetID string

const (
	WidgetCPU     WidgetID = "cpu"
	WidgetMemory  WidgetID = "memory"
	WidgetNetwork WidgetID = "network"
	WidgetDisk    WidgetID = "disk"
)

// Valid reports whether id is one of the supported desktop widget identifiers.
func (id WidgetID) Valid() bool {
	switch id {
	case WidgetCPU, WidgetMemory, WidgetNetwork, WidgetDisk:
		return true
	default:
		return false
	}
}

// String returns the canonical string identifier of id.
func (id WidgetID) String() string {
	return string(id)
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
	}
}
