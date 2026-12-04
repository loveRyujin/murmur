//go:build darwin

package platform

import "sync"

const autoStartSupported = false

// darwinAutoStart is a concurrency-safe in-memory development preview adapter
// for macOS. It validates appName and execPath using the same rules as Windows
// and tracks toggled state in memory without touching Login Items or LaunchAgents.
type darwinAutoStart struct {
	mu       sync.Mutex
	appName  string
	execPath string
	enabled  bool
	command  string
}

var _ AutoStartManager = (*darwinAutoStart)(nil)

func newPlatformAutoStartManager(appName, execPath string) AutoStartManager {
	return &darwinAutoStart{
		appName:  appName,
		execPath: execPath,
	}
}

func (m *darwinAutoStart) Supported() bool {
	return false
}

func (m *darwinAutoStart) Enabled() (bool, error) {
	if err := validateAutoStartAppName(m.appName); err != nil {
		return false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.enabled, nil
}

func (m *darwinAutoStart) SetEnabled(enabled bool) error {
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
