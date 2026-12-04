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

	// maxAutoStartAppNameLen is a conservative Murmur cap on auto-start
	// registration value names (well below Windows' 16,383 UTF-16 code unit
	// registry value name limit).
	maxAutoStartAppNameLen = 255
)

var (
	// ErrInvalidAutoStartAppName indicates an empty, whitespace-padded,
	// separator-containing, control-character-containing, invalid-UTF-8, or
	// overly long auto-start registration name.
	ErrInvalidAutoStartAppName = errors.New("platform: invalid autostart app name")

	// ErrInvalidAutoStartPath indicates an empty, relative, whitespace-padded,
	// quote-containing, trailing-separator, control-character-containing, or
	// invalid-UTF-8 executable path supplied to [FormatRunValue] or
	// [AutoStartManager].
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
	// configured application and executable path. Missing registry keys or
	// values, unexpected registry value types, stale/tampered command strings,
	// or entries disabled by Windows Task Manager (StartupApproved) return
	// (false, nil).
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

// FormatRunValue validates raw absolute executable path execPath and formats
// it as a safely double-quoted Windows Run registry command line.
//
// Callers must pass a raw absolute file path (such as the result of
// [os.Executable]), never a relative path, pre-quoted command line, or extra
// arguments. FormatRunValue rejects:
//   - empty or whitespace-only paths, or paths with leading/trailing whitespace
//   - relative paths (such as "murmur.exe", ".\murmur.exe", or "C:murmur.exe")
//   - invalid UTF-8 sequences
//   - embedded NUL bytes or any Unicode control character (C0/C1, CR, LF, TAB)
//   - embedded double quotes (which could break out of quoting for argument injection)
//   - trailing path separators ('\' or '/'), which would escape the closing quote
//     under Windows CommandLineToArgvW parsing or refer to a directory
//
// Valid absolute paths (Windows drive paths, UNC paths, or POSIX absolute paths
// for non-Windows previews) are unconditionally wrapped in double quotes so
// paths containing spaces (such as C:\Program Files\Murmur\murmur.exe) cannot
// suffer from unquoted-path execution ambiguity.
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
	if !isAbsoluteExecutablePath(execPath) {
		return fmt.Errorf("%w: path must be absolute", ErrInvalidAutoStartPath)
	}
	return nil
}

// isAbsoluteExecutablePath performs OS-agnostic absolute-path validation so
// Windows drive paths, UNC paths, and POSIX absolute paths (for macOS/Linux
// previews and tests) are accepted while relative and drive-relative paths are
// rejected on every host OS.
func isAbsoluteExecutablePath(p string) bool {
	// Windows drive-letter absolute path: C:\... or C:/...
	if len(p) >= 3 && isASCIIAlpha(p[0]) && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
		return true
	}
	// Windows UNC path: \\server\share\path
	if rest, ok := strings.CutPrefix(p, `\\`); ok {
		server, afterServer, ok := strings.Cut(rest, `\`)
		if !ok || server == "" {
			return false
		}
		share, filePath, ok := strings.Cut(afterServer, `\`)
		return ok && share != "" && filePath != ""
	}
	// POSIX absolute path (for macOS/Linux previews and unit tests): /...
	return strings.HasPrefix(p, "/") && len(p) > 1
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

// isStartupApprovedData interprets the Windows Explorer StartupApproved\Run
// REG_BINARY state payload. Odd first bytes (bit 0 == 1, such as 0x03) mark
// an entry disabled via Task Manager or Windows Settings; even values (such as
// 0x02) or empty payloads are treated as approved.
func isStartupApprovedData(data []byte) bool {
	return len(data) == 0 || data[0]&0x01 == 0
}
