//go:build !windows

package platform

import "sync"

const autoStartSupported = false

// previewAutoStart is a concurrency-safe in-memory development preview adapter
// for macOS and other non-Windows targets. It validates appName and execPath
// using the same rules as Windows and tracks toggled state in memory without
// modifying OS login items.
type previewAutoStart struct {
	mu       sync.Mutex
	appName  string
	execPath string
	enabled  bool
}

var _ AutoStartManager = (*previewAutoStart)(nil)

func newPlatformAutoStartManager(appName, execPath string) AutoStartManager {
	return &previewAutoStart{
		appName:  appName,
		execPath: execPath,
	}
}

func (m *previewAutoStart) Supported() bool {
	return false
}

func (m *previewAutoStart) Enabled() (bool, error) {
	if err := validateAutoStartAppName(m.appName); err != nil {
		return false, err
	}
	if err := validateAutoStartPath(m.execPath); err != nil {
		return false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.enabled, nil
}

func (m *previewAutoStart) SetEnabled(enabled bool) error {
	if err := validateAutoStartAppName(m.appName); err != nil {
		return err
	}
	if enabled {
		if _, err := FormatRunValue(m.execPath); err != nil {
			return err
		}
	}

	m.mu.Lock()
	m.enabled = enabled
	m.mu.Unlock()
	return nil
}
