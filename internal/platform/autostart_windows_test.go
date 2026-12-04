//go:build windows

package platform

import (
	"fmt"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

func TestNewPlatformAutoStartManagerUsesHKCURun(t *testing.T) {
	t.Parallel()

	mgr, ok := newPlatformAutoStartManager(DefaultAutoStartAppName, `C:\Program Files\Murmur\murmur.exe`).(*windowsAutoStart)
	if !ok {
		t.Fatalf("newPlatformAutoStartManager returned unexpected concrete type")
	}
	if mgr.rootKey != registry.CURRENT_USER {
		t.Fatalf("rootKey = %v, want registry.CURRENT_USER (%v)", mgr.rootKey, registry.CURRENT_USER)
	}
	if mgr.keyPath != windowsRunKeyPath {
		t.Fatalf("keyPath = %q, want %q", mgr.keyPath, windowsRunKeyPath)
	}
	if mgr.approvedKeyPath != windowsStartupApprovedRunKeyPath {
		t.Fatalf("approvedKeyPath = %q, want %q", mgr.approvedKeyPath, windowsStartupApprovedRunKeyPath)
	}
}

func TestWindowsAutoStartManagerIsolatedKeyRoundTrip(t *testing.T) {
	t.Parallel()

	// Use isolated per-test HKCU subkeys so tests never mutate the real
	// Software\Microsoft\Windows\CurrentVersion\Run login startup list.
	const parentKey = `Software\MurmurTest`
	suffix := fmt.Sprintf("%d_%d", os.Getpid(), time.Now().UnixNano())
	subkey := fmt.Sprintf(`%s\AutoStart_%s`, parentKey, suffix)
	approvedSubkey := fmt.Sprintf(`%s\StartupApproved_%s`, parentKey, suffix)
	t.Cleanup(func() {
		_ = registry.DeleteKey(registry.CURRENT_USER, subkey)
		_ = registry.DeleteKey(registry.CURRENT_USER, approvedSubkey)
		// Best-effort removal when no sibling parallel test subkeys remain.
		_ = registry.DeleteKey(registry.CURRENT_USER, parentKey)
	})

	execPath := `C:\Program Files\Murmur\murmur.exe`
	mgr := &windowsAutoStart{
		rootKey:         registry.CURRENT_USER,
		keyPath:         subkey,
		approvedKeyPath: approvedSubkey,
		appName:         DefaultAutoStartAppName,
		execPath:        execPath,
	}

	if !mgr.Supported() {
		t.Fatal("windowsAutoStart.Supported() = false, want true")
	}

	// Missing key reports (false, nil) and disabling is a no-op.
	enabled, err := mgr.Enabled()
	if err != nil {
		t.Fatalf("Enabled() on missing key error = %v", err)
	}
	if enabled {
		t.Fatal("Enabled() on missing key = true, want false")
	}
	if err := mgr.SetEnabled(false); err != nil {
		t.Fatalf("SetEnabled(false) on missing key error = %v", err)
	}

	// Enabling creates the key and writes the quoted path as REG_SZ.
	if err := mgr.SetEnabled(true); err != nil {
		t.Fatalf("SetEnabled(true) error = %v", err)
	}
	enabled, err = mgr.Enabled()
	if err != nil {
		t.Fatalf("Enabled() after enable error = %v", err)
	}
	if !enabled {
		t.Fatal("Enabled() after enable = false, want true")
	}

	k, err := registry.OpenKey(registry.CURRENT_USER, subkey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		t.Fatalf("OpenKey(%q) error = %v", subkey, err)
	}
	defer func() {
		_ = k.Close()
	}()

	gotVal, valType, err := k.GetStringValue(DefaultAutoStartAppName)
	if err != nil {
		t.Fatalf("GetStringValue error = %v", err)
	}
	if valType != registry.SZ {
		t.Fatalf("stored Run value type = %d, want registry.SZ (%d)", valType, registry.SZ)
	}
	wantVal := `"` + execPath + `"`
	if gotVal != wantVal {
		t.Fatalf("stored Run value = %q, want %q", gotVal, wantVal)
	}

	// Tampered or stale path value must report (false, nil).
	if err := k.SetStringValue(DefaultAutoStartAppName, `"C:\OldLocation\murmur.exe"`); err != nil {
		t.Fatalf("SetStringValue stale path error = %v", err)
	}
	enabled, err = mgr.Enabled()
	if err != nil {
		t.Fatalf("Enabled() on stale path error = %v", err)
	}
	if enabled {
		t.Fatal("Enabled() on stale path = true, want false")
	}

	// REG_EXPAND_SZ value must report (false, nil) even if text matches.
	if err := k.SetExpandStringValue(DefaultAutoStartAppName, wantVal); err != nil {
		t.Fatalf("SetExpandStringValue error = %v", err)
	}
	enabled, err = mgr.Enabled()
	if err != nil {
		t.Fatalf("Enabled() on REG_EXPAND_SZ error = %v", err)
	}
	if enabled {
		t.Fatal("Enabled() on REG_EXPAND_SZ = true, want false")
	}

	// Non-string value type (ErrUnexpectedType) must report (false, nil).
	if err := k.SetDWordValue(DefaultAutoStartAppName, 1); err != nil {
		t.Fatalf("SetDWordValue error = %v", err)
	}
	enabled, err = mgr.Enabled()
	if err != nil {
		t.Fatalf("Enabled() on REG_DWORD error = %v", err)
	}
	if enabled {
		t.Fatal("Enabled() on REG_DWORD = true, want false")
	}

	// SetEnabled(true) cleanly overwrites tampered/unexpected types with REG_SZ.
	if err := mgr.SetEnabled(true); err != nil {
		t.Fatalf("SetEnabled(true) overwrite error = %v", err)
	}
	enabled, err = mgr.Enabled()
	if err != nil || !enabled {
		t.Fatalf("Enabled() after overwrite = (%v, %v), want (true, nil)", enabled, err)
	}

	// Task Manager StartupApproved disabled flag (odd first byte) reports (false, nil).
	ak, _, err := registry.CreateKey(registry.CURRENT_USER, approvedSubkey, registry.SET_VALUE)
	if err != nil {
		t.Fatalf("CreateKey(%q) error = %v", approvedSubkey, err)
	}
	defer func() {
		_ = ak.Close()
	}()
	if err := ak.SetBinaryValue(DefaultAutoStartAppName, []byte{0x03, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}); err != nil {
		t.Fatalf("SetBinaryValue disabled error = %v", err)
	}
	enabled, err = mgr.Enabled()
	if err != nil {
		t.Fatalf("Enabled() when StartupApproved disabled error = %v", err)
	}
	if enabled {
		t.Fatal("Enabled() when StartupApproved disabled = true, want false")
	}

	// StartupApproved enabled flag (even first byte) reports (true, nil).
	if err := ak.SetBinaryValue(DefaultAutoStartAppName, []byte{0x02, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}); err != nil {
		t.Fatalf("SetBinaryValue enabled error = %v", err)
	}
	enabled, err = mgr.Enabled()
	if err != nil || !enabled {
		t.Fatalf("Enabled() when StartupApproved enabled = (%v, %v), want (true, nil)", enabled, err)
	}

	// Disabling deletes the value cleanly and subsequent disable stays idempotent.
	if err := mgr.SetEnabled(false); err != nil {
		t.Fatalf("SetEnabled(false) error = %v", err)
	}
	enabled, err = mgr.Enabled()
	if err != nil {
		t.Fatalf("Enabled() after disable error = %v", err)
	}
	if enabled {
		t.Fatal("Enabled() after disable = true, want false")
	}
	if err := mgr.SetEnabled(false); err != nil {
		t.Fatalf("second SetEnabled(false) error = %v", err)
	}
}
