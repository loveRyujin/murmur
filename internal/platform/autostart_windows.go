//go:build windows

package platform

import (
	"errors"
	"fmt"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const (
	autoStartSupported = true
	windowsRunKeyPath  = `Software\Microsoft\Windows\CurrentVersion\Run`
)

// windowsAutoStart implements pure user-mode launch-at-login via
// HKCU\Software\Microsoft\Windows\CurrentVersion\Run without UAC elevation,
// administrator privileges, or scheduled tasks.
type windowsAutoStart struct {
	rootKey  registry.Key
	keyPath  string
	appName  string
	execPath string
}

var _ AutoStartManager = (*windowsAutoStart)(nil)

func newPlatformAutoStartManager(appName, execPath string) AutoStartManager {
	return &windowsAutoStart{
		rootKey:  registry.CURRENT_USER,
		keyPath:  windowsRunKeyPath,
		appName:  appName,
		execPath: execPath,
	}
}

func (m *windowsAutoStart) Supported() bool {
	return true
}

// Enabled checks whether appName has a non-empty string command value under
// HKCU\Software\Microsoft\Windows\CurrentVersion\Run. A missing Run key or
// missing value reports (false, nil).
func (m *windowsAutoStart) Enabled() (bool, error) {
	if err := validateAutoStartAppName(m.appName); err != nil {
		return false, err
	}

	k, err := registry.OpenKey(m.rootKey, m.keyPath, registry.QUERY_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("platform: open autostart registry key: %w", err)
	}
	defer func() {
		_ = k.Close()
	}()

	val, _, err := k.GetStringValue(m.appName)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("platform: read autostart value %q: %w", m.appName, err)
	}
	return strings.TrimSpace(val) != "", nil
}

// SetEnabled creates/opens HKCU\Software\Microsoft\Windows\CurrentVersion\Run
// with user-mode SET_VALUE access to write the safely quoted executable path,
// or deletes the named value when enabled is false (treating a missing key or
// value as success).
func (m *windowsAutoStart) SetEnabled(enabled bool) error {
	if err := validateAutoStartAppName(m.appName); err != nil {
		return err
	}

	if enabled {
		cmd, err := FormatRunValue(m.execPath)
		if err != nil {
			return err
		}
		k, _, err := registry.CreateKey(m.rootKey, m.keyPath, registry.SET_VALUE)
		if err != nil {
			return fmt.Errorf("platform: open autostart registry key for write: %w", err)
		}
		writeErr := k.SetStringValue(m.appName, cmd)
		closeErr := k.Close()
		if writeErr != nil {
			return fmt.Errorf("platform: write autostart value %q: %w", m.appName, writeErr)
		}
		if closeErr != nil {
			return fmt.Errorf("platform: close autostart registry key: %w", closeErr)
		}
		return nil
	}

	k, err := registry.OpenKey(m.rootKey, m.keyPath, registry.SET_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("platform: open autostart registry key for delete: %w", err)
	}
	delErr := k.DeleteValue(m.appName)
	closeErr := k.Close()
	if delErr != nil && !errors.Is(delErr, registry.ErrNotExist) {
		return fmt.Errorf("platform: delete autostart value %q: %w", m.appName, delErr)
	}
	if closeErr != nil {
		return fmt.Errorf("platform: close autostart registry key: %w", closeErr)
	}
	return nil
}
