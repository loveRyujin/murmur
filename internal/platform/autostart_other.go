//go:build !windows && !darwin

package platform

import "sync"

const autoStartSupported = false

// fallbackAutoStart is a concurrency-safe in-memory preview adapter for
// non-Windows, non-macOS targets so cross-builds and headless tests exercise
// auto-start validation and toggle transitions cleanly.
type fallbackAutoStart struct {
	mu       sync.Mutex
	appName  string
	execPath string
	enabled  bool
	command  string
}

var _ AutoStartManager = (*fallbackAutoStart)(nil)

func newPlatformAutoStartManager(appName, execPath string) AutoStartManager {
	return &fallbackAutoStart{
		appName:  appName,
		execPath: execPath,
	}
}

func (m *fallbackAutoStart) Supported() bool {
	return false
}

func (m *fallbackAutoStart) Enabled() (bool, error) {
	if err := validateAutoStartAppName(m.appName); err != nil {
		return false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.enabled, nil
}

func (m *fallbackAutoStart) SetEnabled(enabled bool) error {
	if err := validateAutoStartAppName(m.appName); err != nil {
		return err
	}
	var cmd string
	if enabled {
		var err error
		cmd, err = FormatRunValue(m.execPath)
		if err != nil {
			return err
		}
	}

	m.mu.Lock()
	m.enabled = enabled
	m.command = cmd
	m.mu.Unlock()
	return nil
}
