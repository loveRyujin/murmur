// Package config manages Murmur's persistent user configuration, schema
// defaults, bounds normalization, and atomic JSON file storage.
package config

import (
	"maps"
	"time"

	"murmur/internal/model"
)

const (
	// FileName is the canonical configuration file name inside a Murmur config
	// directory.
	FileName = "config.json"

	// AppDirName is the per-user subdirectory created under [os.UserConfigDir].
	AppDirName = "Murmur"

	// DefaultSampleIntervalMS is the default metrics sampling interval in
	// milliseconds (1 Hz).
	DefaultSampleIntervalMS = 1000

	// MinSampleIntervalMS is the minimum allowed sampling interval in
	// milliseconds (4 Hz max).
	MinSampleIntervalMS = 250

	// MaxSampleIntervalMS is the maximum allowed sampling interval in
	// milliseconds (0.1 Hz min).
	MaxSampleIntervalMS = 10000

	// MinWidgetCoord is the minimum allowed desktop widget coordinate in screen
	// pixels.
	MinWidgetCoord = -32768

	// MaxWidgetCoord is the maximum allowed desktop widget coordinate in screen
	// pixels.
	MaxWidgetCoord = 32767
)

// WidgetPlacement stores the visibility and desktop screen coordinates of a
// single floating widget.
//
// When HasPosition is false, X and Y have not been explicitly positioned by the
// user and the widget manager places the card at its default screen anchor.
type WidgetPlacement struct {
	Enabled     bool `json:"enabled"`
	X           int  `json:"x"`
	Y           int  `json:"y"`
	HasPosition bool `json:"has_position"`
}

// Config holds all persistent user preferences for Murmur.
type Config struct {
	SampleIntervalMS int                                `json:"sample_interval_ms"`
	TrayStyle        model.TrayStyle                    `json:"tray_style"`
	WidgetsLocked    bool                               `json:"widgets_locked"`
	AutoStart        bool                               `json:"auto_start"`
	Widgets          map[model.WidgetID]WidgetPlacement `json:"widgets"`
}

// Default returns a fresh, normalized [Config] populated with Murmur's
// out-of-the-box settings: 1000 ms sampling, [model.StyleBars] tray icon,
// unlocked widgets, auto-start disabled, and CPU + Memory desktop widgets
// enabled (Network + Disk disabled).
func Default() Config {
	allIDs := model.AllWidgetIDs()
	widgets := make(map[model.WidgetID]WidgetPlacement, len(allIDs))
	for _, id := range allIDs {
		widgets[id] = defaultWidgetPlacement(id)
	}
	return Config{
		SampleIntervalMS: DefaultSampleIntervalMS,
		TrayStyle:        model.StyleBars,
		WidgetsLocked:    false,
		AutoStart:        false,
		Widgets:          widgets,
	}
}

func defaultWidgetPlacement(id model.WidgetID) WidgetPlacement {
	switch id {
	case model.WidgetCPU, model.WidgetMemory:
		return WidgetPlacement{Enabled: true}
	default:
		return WidgetPlacement{Enabled: false}
	}
}

// SampleInterval returns the sampling period as a [time.Duration], clamped to
// [[MinSampleIntervalMS], [MaxSampleIntervalMS]] so callers passing the result
// to [time.NewTicker] never observe a non-positive or unbounded duration even
// on an unnormalized [Config].
func (c Config) SampleInterval() time.Duration {
	ms := clampInt(c.SampleIntervalMS, MinSampleIntervalMS, MaxSampleIntervalMS)
	return time.Duration(ms) * time.Millisecond
}

// Normalize clamps out-of-range fields, resets an invalid [model.TrayStyle] to
// [model.StyleBars], prunes unrecognized widget identifiers, ensures all four
// canonical [model.WidgetID] entries exist in Widgets, and clamps widget
// coordinates to [[MinWidgetCoord], [MaxWidgetCoord]].
func (c *Config) Normalize() {
	if c == nil {
		return
	}

	c.SampleIntervalMS = clampInt(c.SampleIntervalMS, MinSampleIntervalMS, MaxSampleIntervalMS)
	if !c.TrayStyle.Valid() {
		c.TrayStyle = model.StyleBars
	}

	allIDs := model.AllWidgetIDs()
	if c.Widgets == nil {
		c.Widgets = make(map[model.WidgetID]WidgetPlacement, len(allIDs))
	} else {
		maps.DeleteFunc(c.Widgets, func(id model.WidgetID, _ WidgetPlacement) bool {
			return !id.Valid()
		})
	}

	for _, id := range allIDs {
		placement, ok := c.Widgets[id]
		if !ok {
			c.Widgets[id] = defaultWidgetPlacement(id)
			continue
		}
		placement.X = clampInt(placement.X, MinWidgetCoord, MaxWidgetCoord)
		placement.Y = clampInt(placement.Y, MinWidgetCoord, MaxWidgetCoord)
		c.Widgets[id] = placement
	}
}

// Clone returns a deep copy of c with an independent Widgets map.
func (c Config) Clone() Config {
	out := c
	if c.Widgets != nil {
		out.Widgets = maps.Clone(c.Widgets)
	}
	return out
}

// Equal reports whether c and other contain identical configuration values.
func (c Config) Equal(other Config) bool {
	return c.SampleIntervalMS == other.SampleIntervalMS &&
		c.TrayStyle == other.TrayStyle &&
		c.WidgetsLocked == other.WidgetsLocked &&
		c.AutoStart == other.AutoStart &&
		maps.Equal(c.Widgets, other.Widgets)
}

func clampInt(v, low, high int) int {
	return min(max(v, low), high)
}
