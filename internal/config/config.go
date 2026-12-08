// Package config manages Murmur's persistent user configuration, schema
// defaults, bounds normalization, and atomic JSON file storage.
//
// Concurrency & UI-thread discipline: [Save] and [SaveDefault] perform
// synchronous filesystem I/O (including [os.File.Sync]) and MUST NOT be called
// on a steady-state hot path. When persisting changes asynchronously from the
// Viva UI main thread, call [Config.Clone] on the UI thread before handing the
// snapshot to a single background saver goroutine so the UI thread never races
// on the Widgets map.
package config

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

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

	// MaxConfigBytes caps the maximum size of config.json read into memory (1 MiB)
	// so corrupt or misdirected files cannot exhaust Murmur's RSS budget.
	MaxConfigBytes = 1 << 20

	// MaxSelectionBytes caps the UTF-8 byte length of user-selected device
	// identifiers such as [Config.PinnedNIC], [Config.PrimaryVolume], and
	// [Config.PinnedGPU].
	MaxSelectionBytes = 128

	staleTempMaxAge = time.Minute
)

var (
	// ErrEmptyDir indicates an empty directory path was supplied to [Load] or
	// [Save].
	ErrEmptyDir = errors.New("config: directory path must not be empty")

	// ErrConfigTooLarge indicates that config.json exceeds [MaxConfigBytes].
	ErrConfigTooLarge = errors.New("config: configuration file exceeds maximum size")

	// ErrCorrupt indicates that config.json contains malformed JSON syntax, a
	// non-object root value (such as top-level null), or an invalid field type.
	ErrCorrupt = errors.New("config: configuration file is corrupt")
)

var loadUnmarshalers = json.JoinUnmarshalers(
	json.UnmarshalFromFunc(func(dec *jsontext.Decoder, dst *model.TrayStyle) error {
		switch dec.PeekKind() {
		case 'n':
			if _, err := dec.ReadToken(); err != nil {
				return err
			}
			*dst = model.StyleBars
			return nil
		case '"':
			var raw string
			if err := json.UnmarshalDecode(dec, &raw); err != nil {
				return err
			}
			parsed, err := model.ParseTrayStyle(raw)
			if err != nil {
				// Unknown style token (e.g. downgraded from a newer Murmur
				// release): fall back to StyleBars without discarding other user
				// settings.
				*dst = model.StyleBars
				return nil
			}
			*dst = parsed
			return nil
		default:
			return errors.ErrUnsupported
		}
	}),
	json.UnmarshalFromFunc(func(dec *jsontext.Decoder, dst *model.Language) error {
		switch dec.PeekKind() {
		case 'n':
			if _, err := dec.ReadToken(); err != nil {
				return err
			}
			*dst = model.LangAuto
			return nil
		case '"':
			var raw string
			if err := json.UnmarshalDecode(dec, &raw); err != nil {
				return err
			}
			parsed, err := model.ParseLanguage(raw)
			if err != nil {
				// Unknown language token (e.g. downgraded from a newer Murmur
				// release): fall back to LangAuto without discarding other user
				// settings.
				*dst = model.LangAuto
				return nil
			}
			*dst = parsed
			return nil
		default:
			return errors.ErrUnsupported
		}
	}),
	json.UnmarshalFromFunc(func(dec *jsontext.Decoder, dst *model.NetUnit) error {
		switch dec.PeekKind() {
		case 'n':
			if _, err := dec.ReadToken(); err != nil {
				return err
			}
			*dst = model.NetUnitBytes
			return nil
		case '"':
			var raw string
			if err := json.UnmarshalDecode(dec, &raw); err != nil {
				return err
			}
			parsed, err := model.ParseNetUnit(raw)
			if err != nil {
				// Unknown net_unit token (e.g. downgraded from a newer Murmur
				// release): fall back to NetUnitBytes without discarding other
				// user settings.
				*dst = model.NetUnitBytes
				return nil
			}
			*dst = parsed
			return nil
		default:
			return errors.ErrUnsupported
		}
	}),
	json.UnmarshalFromFunc(func(dec *jsontext.Decoder, dst *model.ThemeMode) error {
		switch dec.PeekKind() {
		case 'n':
			if _, err := dec.ReadToken(); err != nil {
				return err
			}
			*dst = model.ThemeAuto
			return nil
		case '"':
			var raw string
			if err := json.UnmarshalDecode(dec, &raw); err != nil {
				return err
			}
			parsed, err := model.ParseThemeMode(raw)
			if err != nil {
				// Unknown theme token (e.g. downgraded from a newer Murmur
				// release): fall back to ThemeAuto without discarding other
				// user settings.
				*dst = model.ThemeAuto
				return nil
			}
			*dst = parsed
			return nil
		default:
			return errors.ErrUnsupported
		}
	}),
	json.UnmarshalFromFunc(func(dec *jsontext.Decoder, dst *model.WidgetLayout) error {
		switch dec.PeekKind() {
		case 'n':
			if _, err := dec.ReadToken(); err != nil {
				return err
			}
			*dst = model.WidgetLayoutCard
			return nil
		case '"':
			var raw string
			if err := json.UnmarshalDecode(dec, &raw); err != nil {
				return err
			}
			parsed, err := model.ParseWidgetLayout(raw)
			if err != nil {
				// Unknown widget_layout token (e.g. downgraded from a newer
				// Murmur release): fall back to WidgetLayoutCard without
				// discarding other user settings.
				*dst = model.WidgetLayoutCard
				return nil
			}
			*dst = parsed
			return nil
		default:
			return errors.ErrUnsupported
		}
	}),
	json.UnmarshalFromFunc(func(dec *jsontext.Decoder, dst *WidgetPlacement) error {
		if dec.PeekKind() == 'n' {
			// Preserve existing default placement when a widget entry is null
			// (matching top-level field null semantics).
			_, err := dec.ReadToken()
			return err
		}
		return errors.ErrUnsupported
	}),
)

// WidgetPosition stores the desktop screen coordinates of Murmur's unified
// summary desktop widget.
//
// When HasPosition is false, X and Y have not been explicitly positioned by the
// user and the widget manager places the summary widget at its default screen
// anchor for the active layout.
type WidgetPosition struct {
	X           int  `json:"x"`
	Y           int  `json:"y"`
	HasPosition bool `json:"has_position"`
}

// WidgetPlacement stores the visibility and legacy desktop screen coordinates
// of a single metric entry.
//
// In Murmur's unified summary widget, Enabled controls whether the metric is
// displayed inside the summary widget, while X/Y/HasPosition remain parsed and
// normalized for backward compatibility with legacy config files.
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
	Language         model.Language                     `json:"language"`
	Theme            model.ThemeMode                    `json:"theme"`
	NetUnit          model.NetUnit                      `json:"net_unit"`
	PinnedNIC        string                             `json:"pinned_nic"`
	PrimaryVolume    string                             `json:"primary_volume"`
	PinnedGPU        string                             `json:"pinned_gpu"`
	WidgetVisible    bool                               `json:"widget_visible"`
	WidgetLayout     model.WidgetLayout                 `json:"widget_layout"`
	WidgetPosition   WidgetPosition                     `json:"widget_position"`
	WidgetsLocked    bool                               `json:"widgets_locked"`
	AutoStart        bool                               `json:"auto_start"`
	Widgets          map[model.WidgetID]WidgetPlacement `json:"widgets"`
}

// Default returns a fresh, normalized [Config] populated with Murmur's
// out-of-the-box settings: 1000 ms sampling, [model.StyleBars] tray icon,
// [model.LangAuto] display language, [model.ThemeAuto] appearance theme,
// [model.NetUnitBytes] throughput unit, automatic NIC, primary volume, and GPU
// selection, visible [model.WidgetLayoutCard] summary desktop widget unlocked,
// auto-start disabled, and CPU + GPU + Memory + Network metrics enabled (Disk
// disabled).
func Default() Config {
	allIDs := model.AllWidgetIDs()
	widgets := make(map[model.WidgetID]WidgetPlacement, len(allIDs))
	for _, id := range allIDs {
		widgets[id] = defaultWidgetPlacement(id)
	}
	return Config{
		SampleIntervalMS: DefaultSampleIntervalMS,
		TrayStyle:        model.StyleBars,
		Language:         model.LangAuto,
		Theme:            model.ThemeAuto,
		NetUnit:          model.NetUnitBytes,
		WidgetVisible:    true,
		WidgetLayout:     model.WidgetLayoutCard,
		WidgetsLocked:    false,
		AutoStart:        false,
		Widgets:          widgets,
	}
}

func defaultWidgetPlacement(id model.WidgetID) WidgetPlacement {
	switch id {
	case model.WidgetCPU, model.WidgetGPU, model.WidgetMemory, model.WidgetNetwork:
		return WidgetPlacement{Enabled: true}
	default:
		return WidgetPlacement{Enabled: false}
	}
}

// AnyWidgetMetricEnabled reports whether at least one canonical metric is
// enabled for display in Murmur's unified desktop summary widget.
func (c Config) AnyWidgetMetricEnabled() bool {
	return c.Widgets[model.WidgetCPU].Enabled ||
		c.Widgets[model.WidgetGPU].Enabled ||
		c.Widgets[model.WidgetMemory].Enabled ||
		c.Widgets[model.WidgetNetwork].Enabled ||
		c.Widgets[model.WidgetDisk].Enabled
}

// SummaryWidgetShouldOpen reports whether Murmur's unified desktop summary
// widget should be open (master visibility switch enabled and at least one
// metric selected).
func (c Config) SummaryWidgetShouldOpen() bool {
	return c.WidgetVisible && c.AnyWidgetMetricEnabled()
}

// SampleInterval returns the sampling period as a [time.Duration]. Non-positive
// SampleIntervalMS values resolve to [DefaultSampleIntervalMS] (1000 ms), while
// positive out-of-range values are clamped to
// [[MinSampleIntervalMS], [MaxSampleIntervalMS]] so callers passing the result
// to [time.NewTicker] never observe a non-positive or unbounded duration even
// on an unnormalized [Config].
func (c Config) SampleInterval() time.Duration {
	ms := normalizeIntervalMS(c.SampleIntervalMS)
	return time.Duration(ms) * time.Millisecond
}

// Normalize defaults non-positive SampleIntervalMS values to
// [DefaultSampleIntervalMS] and clamps positive values into
// [[MinSampleIntervalMS], [MaxSampleIntervalMS]], resets invalid enum fields
// ([model.TrayStyle], [model.Language], [model.ThemeMode], [model.NetUnit], and
// [model.WidgetLayout]) to their canonical defaults, clamps [Config.WidgetPosition]
// coordinates to [[MinWidgetCoord], [MaxWidgetCoord]], prunes unrecognized
// widget identifiers, ensures all five canonical [model.WidgetID] entries exist
// in Widgets, and clamps widget coordinates to [[MinWidgetCoord], [MaxWidgetCoord]].
func (c *Config) Normalize() {
	if c == nil {
		return
	}

	c.SampleIntervalMS = normalizeIntervalMS(c.SampleIntervalMS)
	if !c.TrayStyle.Valid() {
		c.TrayStyle = model.StyleBars
	}
	if !c.Language.Valid() {
		c.Language = model.LangAuto
	}
	if !c.Theme.Valid() {
		c.Theme = model.ThemeAuto
	}
	if !c.NetUnit.Valid() {
		c.NetUnit = model.NetUnitBytes
	}
	if !c.WidgetLayout.Valid() {
		c.WidgetLayout = model.WidgetLayoutCard
	}
	c.WidgetPosition.X = clampInt(c.WidgetPosition.X, MinWidgetCoord, MaxWidgetCoord)
	c.WidgetPosition.Y = clampInt(c.WidgetPosition.Y, MinWidgetCoord, MaxWidgetCoord)
	c.PinnedNIC = sanitizeSelection(c.PinnedNIC)
	c.PrimaryVolume = sanitizeSelection(c.PrimaryVolume)
	c.PinnedGPU = sanitizeSelection(c.PinnedGPU)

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
// Note that a nil Widgets map and an empty Widgets map compare equal under
// [maps.Equal]; all normalized [Config] values carry a non-nil five-entry map.
func (c Config) Equal(other Config) bool {
	return c.SampleIntervalMS == other.SampleIntervalMS &&
		c.TrayStyle == other.TrayStyle &&
		c.Language == other.Language &&
		c.Theme == other.Theme &&
		c.NetUnit == other.NetUnit &&
		c.PinnedNIC == other.PinnedNIC &&
		c.PrimaryVolume == other.PrimaryVolume &&
		c.PinnedGPU == other.PinnedGPU &&
		c.WidgetVisible == other.WidgetVisible &&
		c.WidgetLayout == other.WidgetLayout &&
		c.WidgetPosition == other.WidgetPosition &&
		c.WidgetsLocked == other.WidgetsLocked &&
		c.AutoStart == other.AutoStart &&
		maps.Equal(c.Widgets, other.Widgets)
}

func sanitizeSelection(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return ""
	}

	needsRewrite := len(trimmed) > MaxSelectionBytes
	if !needsRewrite {
		for _, r := range trimmed {
			if unicode.IsControl(r) {
				needsRewrite = true
				break
			}
		}
	}
	if !needsRewrite {
		return trimmed
	}

	var b strings.Builder
	b.Grow(min(len(trimmed), MaxSelectionBytes))
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			continue
		}
		n := utf8.RuneLen(r)
		if n < 0 {
			continue
		}
		if b.Len()+n > MaxSelectionBytes {
			break
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func normalizeIntervalMS(ms int) int {
	if ms <= 0 {
		return DefaultSampleIntervalMS
	}
	return clampInt(ms, MinSampleIntervalMS, MaxSampleIntervalMS)
}

func clampInt(v, low, high int) int {
	return min(max(v, low), high)
}

// DefaultDir returns Murmur's per-user configuration directory path
// (filepath.Join([os.UserConfigDir], [AppDirName])).
func DefaultDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("config: resolve user config dir: %w", err)
	}
	return filepath.Join(base, AppDirName), nil
}

// Load reads and normalizes config.json inside dir using [os.Root] to confine
// file access to dir. Load is strictly read-only and never modifies or renames
// files on disk.
//
// Missing directory or config.json returns ([Default], nil). On valid JSON
// objects, Load unmarshals onto [Default] and calls [Config.Normalize]:
//   - Omitted or null fields (including per-widget null entries) retain their
//     [Default] values.
//   - Unrecognized string tray_style, language, theme, net_unit, or
//     widget_layout values fall back to their canonical defaults
//     ([model.StyleBars], [model.LangAuto], [model.ThemeAuto],
//     [model.NetUnitBytes], [model.WidgetLayoutCard]) so downgrading from a
//     newer Murmur version preserves other settings.
//   - Malformed JSON, non-object root values (such as top-level null or []),
//     or wrong JSON field types fail with an error wrapping [ErrCorrupt].
//
// On ANY non-nil error, Load returns ([Default], err) rather than a zero
// [Config] so callers that log the error and continue startup always receive a
// safe, normalized configuration.
func Load(dir string) (Config, error) {
	if dir == "" {
		return Default(), ErrEmptyDir
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Default(), nil
		}
		return Default(), fmt.Errorf("config: open config root %q: %w", dir, err)
	}
	defer func() {
		_ = root.Close()
	}()

	// Pre-open Stat avoids blocking indefinitely if config.json is a named pipe
	// (FIFO) on Unix; post-open f.Stat re-verifies the opened handle itself.
	preInfo, err := root.Stat(FileName)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Default(), nil
		}
		return Default(), fmt.Errorf("config: stat %s in %q: %w", FileName, dir, err)
	}
	if err := validateConfigFileInfo(preInfo, dir); err != nil {
		return Default(), err
	}

	f, err := root.Open(FileName)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Default(), nil
		}
		return Default(), fmt.Errorf("config: open %s in %q: %w", FileName, dir, err)
	}
	defer func() {
		_ = f.Close()
	}()

	openInfo, err := f.Stat()
	if err != nil {
		return Default(), fmt.Errorf("config: stat opened %s in %q: %w", FileName, dir, err)
	}
	if err := validateConfigFileInfo(openInfo, dir); err != nil {
		return Default(), err
	}

	data, err := io.ReadAll(io.LimitReader(f, MaxConfigBytes+1))
	if err != nil {
		return Default(), fmt.Errorf("config: read %s in %q: %w", FileName, dir, err)
	}
	if len(data) > MaxConfigBytes {
		return Default(), fmt.Errorf(
			"%w: %s in %q exceeds %d bytes",
			ErrConfigTooLarge,
			FileName,
			dir,
			MaxConfigBytes,
		)
	}

	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return Default(), fmt.Errorf(
			"%w: parse %s in %q: top-level JSON value must be an object",
			ErrCorrupt,
			FileName,
			dir,
		)
	}

	cfg := Default()
	explicitWidgetPosition := false
	unmarshalers := json.JoinUnmarshalers(
		loadUnmarshalers,
		json.UnmarshalFromFunc(func(dec *jsontext.Decoder, dst *WidgetPosition) error {
			explicitWidgetPosition = true
			if dec.PeekKind() == 'n' {
				if _, err := dec.ReadToken(); err != nil {
					return err
				}
				*dst = WidgetPosition{}
				return nil
			}
			return errors.ErrUnsupported
		}),
	)
	if err := json.Unmarshal(data, &cfg, json.WithUnmarshalers(unmarshalers)); err != nil {
		return Default(), fmt.Errorf("%w: parse %s in %q: %w", ErrCorrupt, FileName, dir, err)
	}
	if !explicitWidgetPosition && !cfg.WidgetPosition.HasPosition {
		for _, id := range model.AllWidgetIDs() {
			p := cfg.Widgets[id]
			if p.Enabled && p.HasPosition {
				cfg.WidgetPosition = WidgetPosition{
					X:           p.X,
					Y:           p.Y,
					HasPosition: true,
				}
				break
			}
		}
	}
	cfg.Normalize()
	return cfg, nil
}

// LoadDefault loads Murmur's configuration from [DefaultDir]. Like [Load], on
// any non-nil error LoadDefault returns ([Default], err).
func LoadDefault() (Config, error) {
	dir, err := DefaultDir()
	if err != nil {
		return Default(), err
	}
	return Load(dir)
}

// Save normalizes a clone of cfg, ensures dir exists with mode 0o700, and
// atomically persists indented JSON (terminated with a trailing newline) to
// config.json inside dir using [os.Root].
//
// Save writes to an exclusive temporary file inside dir, flushes it via
// [os.File.Sync], closes the file handle (required before rename on Windows),
// and atomically renames it over config.json. Any failure cleans up the
// temporary file before returning.
func Save(dir string, cfg Config) error {
	if dir == "" {
		return ErrEmptyDir
	}

	normalized := cfg.Clone()
	normalized.Normalize()

	data, err := json.Marshal(
		normalized,
		json.Deterministic(true),
		jsontext.WithIndent("  "),
	)
	if err != nil {
		return fmt.Errorf("config: marshal %s: %w", FileName, err)
	}
	data = append(data, '\n')

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("config: create config dir %q: %w", dir, err)
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("config: open config root %q: %w", dir, err)
	}
	defer func() {
		_ = root.Close()
	}()

	sweepStaleTempFiles(root)

	tmpFile, tmpName, err := createTempInRoot(root)
	if err != nil {
		return fmt.Errorf("config: create temp file in %q: %w", dir, err)
	}

	closed := false
	committed := false
	defer func() {
		if !closed {
			_ = tmpFile.Close()
		}
		if !committed {
			_ = root.Remove(tmpName)
		}
	}()

	n, err := tmpFile.Write(data)
	if err != nil {
		return fmt.Errorf("config: write temp file in %q: %w", dir, err)
	}
	if n != len(data) {
		return fmt.Errorf("config: write temp file in %q: %w", dir, io.ErrShortWrite)
	}
	if err := tmpFile.Sync(); err != nil {
		return fmt.Errorf("config: sync temp file in %q: %w", dir, err)
	}
	closed = true
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("config: close temp file in %q: %w", dir, err)
	}
	if err := commitTempInRoot(root, tmpName); err != nil {
		return fmt.Errorf("config: commit %s in %q: %w", FileName, dir, err)
	}
	committed = true
	return nil
}

// SaveDefault atomically persists cfg to [DefaultDir].
func SaveDefault(cfg Config) error {
	dir, err := DefaultDir()
	if err != nil {
		return err
	}
	return Save(dir, cfg)
}

func validateConfigFileInfo(info fs.FileInfo, dir string) error {
	if !info.Mode().IsRegular() {
		return fmt.Errorf("config: %s in %q is not a regular file", FileName, dir)
	}
	if info.Size() > MaxConfigBytes {
		return fmt.Errorf(
			"%w: %s in %q has size %d bytes (max %d)",
			ErrConfigTooLarge,
			FileName,
			dir,
			info.Size(),
			MaxConfigBytes,
		)
	}
	return nil
}

func commitTempInRoot(root *os.Root, tmpName string) error {
	err := root.Rename(tmpName, FileName)
	if err == nil || runtime.GOOS != "windows" {
		return err
	}

	// On Windows, antivirus scanners, Search Indexer, or cloud-sync clients can
	// briefly hold newly written files without FILE_SHARE_DELETE, triggering
	// transient sharing/access errors during atomic replacement.
	backoff := 5 * time.Millisecond
	for range 4 {
		time.Sleep(backoff)
		if err = root.Rename(tmpName, FileName); err == nil {
			return nil
		}
		backoff *= 2 // 5ms, 10ms, 20ms, 40ms
	}
	return err
}

func sweepStaleTempFiles(root *os.Root) {
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !isConfigTempName(name) {
			continue
		}
		info, err := root.Lstat(name)
		if err != nil || info.IsDir() {
			continue
		}
		if time.Since(info.ModTime()) >= staleTempMaxAge {
			_ = root.Remove(name)
		}
	}
}

func isConfigTempName(name string) bool {
	const prefix = "." + FileName + "."
	const suffix = ".tmp"
	mid, ok := strings.CutPrefix(name, prefix)
	if !ok {
		return false
	}
	token, ok := strings.CutSuffix(mid, suffix)
	return ok && len(token) > 0
}

func createTempInRoot(root *os.Root) (*os.File, string, error) {
	const maxAttempts = 16
	var randBuf [8]byte
	for range maxAttempts {
		if _, err := rand.Read(randBuf[:]); err != nil {
			return nil, "", fmt.Errorf("generate temp suffix: %w", err)
		}
		name := "." + FileName + "." + hex.EncodeToString(randBuf[:]) + ".tmp"
		f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			return f, name, nil
		}
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return nil, "", err
	}
	return nil, "", errors.New("exhausted temporary file name attempts")
}
