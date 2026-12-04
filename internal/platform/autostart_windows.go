//go:build windows

package platform

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows/registry"
)

const (
	autoStartSupported               = true
	windowsRunKeyPath                = `Software\Microsoft\Windows\CurrentVersion\Run`
	windowsStartupApprovedRunKeyPath = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
)

// windowsAutoStart implements pure user-mode launch-at-login via
// HKCU\Software\Microsoft\Windows\CurrentVersion\Run without UAC elevation,
// administrator privileges, or scheduled tasks.
type windowsAutoStart struct {
	rootKey         registry.Key
	keyPath         string
	approvedKeyPath string
	appName         string
	execPath        string
}

var _ AutoStartManager = (*windowsAutoStart)(nil)

func newPlatformAutoStartManager(appName, execPath string) AutoStartManager {
	return &windowsAutoStart{
		rootKey:         registry.CURRENT_USER,
		keyPath:         windowsRunKeyPath,
		approvedKeyPath: windowsStartupApprovedRunKeyPath,
		appName:         appName,
		execPath:        execPath,
	}
}

func (m *windowsAutoStart) Supported() bool {
	return true
}

// Enabled checks whether appName is registered as a REG_SZ value under
// HKCU\Software\Microsoft\Windows\CurrentVersion\Run matching the safely quoted
// execPath and has not been disabled in Explorer's StartupApproved\Run key.
//
// Missing keys or values, unexpected registry value types, REG_EXPAND_SZ
// values, stale/tampered command strings, or entries disabled via Windows Task
// Manager return (false, nil) so callers can cleanly overwrite them via
// SetEnabled(true).
func (m *windowsAutoStart) Enabled() (bool, error) {
	if err := validateAutoStartAppName(m.appName); err != nil {
		return false, err
	}
	expectedCmd, err := FormatRunValue(m.execPath)
	if err != nil {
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

	val, valType, err := k.GetStringValue(m.appName)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) || errors.Is(err, registry.ErrUnexpectedType) {
			return false, nil
		}
		return false, fmt.Errorf("platform: read autostart value %q: %w", m.appName, err)
	}
	if valType != registry.SZ || val != expectedCmd {
		return false, nil
	}
	if !m.isStartupApproved() {
		return false, nil
	}
	return true, nil
}

// isStartupApproved performs a best-effort read-only check of
// HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run.
// Missing keys/values or unreadable entries default to approved; an explicit
// REG_BINARY value with bit 0 set in byte 0 reports disabled.
func (m *windowsAutoStart) isStartupApproved() bool {
	if m.approvedKeyPath == "" {
		return true
	}
	k, err := registry.OpenKey(m.rootKey, m.approvedKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer func() {
		_ = k.Close()
	}()

	data, valType, err := k.GetBinaryValue(m.appName)
	if err != nil || valType != registry.BINARY {
		return true
	}
	return isStartupApprovedData(data)
}

// SetEnabled creates/opens HKCU\Software\Microsoft\Windows\CurrentVersion\Run
// with user-mode SET_VALUE access to write the safely quoted executable path as
// REG_SZ, or deletes the named value when enabled is false (treating a missing
// key or value as success).
//
// Once SetStringValue or DeleteValue succeeds, the registry mutation is
// committed; secondary RegCloseKey failures are ignored so UI callers do not
// falsely roll back state out of sync with the registry.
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
		_ = k.Close()
		if writeErr != nil {
			return fmt.Errorf("platform: write autostart value %q: %w", m.appName, writeErr)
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
	_ = k.Close()
	if delErr != nil && !errors.Is(delErr, registry.ErrNotExist) {
		return fmt.Errorf("platform: delete autostart value %q: %w", m.appName, delErr)
	}
	return nil
}
