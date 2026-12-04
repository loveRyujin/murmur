package platform

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// DefaultAutoStartAppName is the canonical HKCU Run value name used by
	// Murmur when registering user-mode launch-at-login on Windows.
	DefaultAutoStartAppName = "Murmur"

	maxAutoStartAppNameLen = 255
)

var (
	// ErrInvalidAutoStartAppName indicates an empty, whitespace-padded,
	// separator-containing, control-character-containing, invalid-UTF-8, or
	// overly long auto-start registration name.
	ErrInvalidAutoStartAppName = errors.New("platform: invalid autostart app name")

	// ErrInvalidAutoStartPath indicates an empty, whitespace-padded,
	// quote-containing, trailing-separator, control-character-containing, or
	// invalid-UTF-8 executable path supplied to [FormatRunValue] or
	// [AutoStartManager.SetEnabled].
	ErrInvalidAutoStartPath = errors.New("platform: invalid autostart executable path")
)

// AutoStartManager manages per-user launch-at-login registration without
// requiring administrator privileges, UAC elevation, or scheduled tasks.
//
// On Windows, [NewAutoStartManager] writes to the current user's Run key
// (HKCU\Software\Microsoft\Windows\CurrentVersion\Run). On macOS and other
// non-Windows targets, it provides a concurrency-safe in-memory preview adapter
// so developers can exercise settings toggles end-to-end.
type AutoStartManager interface {
	// Enabled reports whether launch-at-login is currently registered for the
	// configured application. Missing registry keys or values return (false, nil).
	Enabled() (bool, error)

	// SetEnabled enables or disables launch-at-login registration for the
	// configured application. Disabling an entry that does not exist succeeds.
	SetEnabled(enabled bool) error

	// Supported reports whether the current platform persists launch-at-login
	// with the operating system (true on Windows; false on preview adapters).
	Supported() bool
}

// AutoStartSupported reports whether persistent OS-level launch-at-login is
// implemented on the current target platform.
func AutoStartSupported() bool {
	return autoStartSupported
}

// NewAutoStartManager returns a platform-appropriate [AutoStartManager] for
// appName (for example [DefaultAutoStartAppName]) and executable path execPath.
//
// Input validation is enforced by [AutoStartManager.Enabled] and
// [AutoStartManager.SetEnabled] so callers always observe explicit errors
// rather than panics or silent fallbacks.
func NewAutoStartManager(appName, execPath string) AutoStartManager {
	return newPlatformAutoStartManager(appName, execPath)
}

// FormatRunValue validates raw executable path execPath and formats it as a
// safely double-quoted Windows Run registry command line.
//
// Callers must pass a raw file path (such as the result of [os.Executable]),
// never a pre-quoted command line or extra arguments. FormatRunValue rejects:
//   - empty or whitespace-only paths, or paths with leading/trailing whitespace
//   - invalid UTF-8 sequences
//   - embedded NUL bytes or any Unicode control character (C0/C1, CR, LF, TAB)
//   - embedded double quotes (which could break out of quoting for argument injection)
//   - trailing path separators ('\' or '/'), which would escape the closing quote
//     under Windows CommandLineToArgvW parsing or refer to a directory
//
// Valid paths are unconditionally wrapped in double quotes so paths containing
// spaces (such as C:\Program Files\Murmur\murmur.exe) cannot suffer from
// unquoted-path execution ambiguity.
func FormatRunValue(execPath string) (string, error) {
	if err := validateAutoStartPath(execPath); err != nil {
		return "", err
	}
	return `"` + execPath + `"`, nil
}

func validateAutoStartAppName(appName string) error {
	if !utf8.ValidString(appName) {
		return fmt.Errorf("%w: invalid utf-8", ErrInvalidAutoStartAppName)
	}
	trimmed := strings.TrimSpace(appName)
	if trimmed == "" {
		return fmt.Errorf("%w: empty app name", ErrInvalidAutoStartAppName)
	}
	if trimmed != appName {
		return fmt.Errorf("%w: leading or trailing whitespace", ErrInvalidAutoStartAppName)
	}
	if len(appName) > maxAutoStartAppNameLen {
		return fmt.Errorf("%w: exceeds %d bytes", ErrInvalidAutoStartAppName, maxAutoStartAppNameLen)
	}
	for _, r := range appName {
		if r == 0 || r < 0x20 || r == 0x7f || unicode.IsControl(r) {
			return fmt.Errorf("%w: contains control character", ErrInvalidAutoStartAppName)
		}
		if r == '\\' || r == '/' {
			return fmt.Errorf("%w: contains path separator", ErrInvalidAutoStartAppName)
		}
	}
	return nil
}

func validateAutoStartPath(execPath string) error {
	if !utf8.ValidString(execPath) {
		return fmt.Errorf("%w: invalid utf-8", ErrInvalidAutoStartPath)
	}
	trimmed := strings.TrimSpace(execPath)
	if trimmed == "" {
		return fmt.Errorf("%w: empty executable path", ErrInvalidAutoStartPath)
	}
	if trimmed != execPath {
		return fmt.Errorf("%w: leading or trailing whitespace", ErrInvalidAutoStartPath)
	}
	for _, r := range execPath {
		if r == 0 || r < 0x20 || r == 0x7f || unicode.IsControl(r) {
			return fmt.Errorf("%w: contains control character", ErrInvalidAutoStartPath)
		}
		if r == '"' {
			return fmt.Errorf("%w: contains double quote", ErrInvalidAutoStartPath)
		}
	}
	if strings.HasSuffix(execPath, `\`) || strings.HasSuffix(execPath, "/") {
		return fmt.Errorf("%w: trailing path separator", ErrInvalidAutoStartPath)
	}
	return nil
}
