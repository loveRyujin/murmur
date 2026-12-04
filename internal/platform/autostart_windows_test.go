//go:build windows

package platform

import (
	"fmt"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

func TestWindowsAutoStartManagerIsolatedKeyRoundTrip(t *testing.T) {
	t.Parallel()

	// Use an isolated per-test HKCU subkey so tests never mutate the real
	// Software\Microsoft\Windows\CurrentVersion\Run login startup list.
	subkey := fmt.Sprintf(`Software\MurmurTest\AutoStart_%d_%d`, os.Getpid(), time.Now().UnixNano())
	t.Cleanup(func() {
		_ = registry.DeleteKey(registry.CURRENT_USER, subkey)
	})

	execPath := `C:\Program Files\Murmur\murmur.exe`
	mgr := &windowsAutoStart{
		rootKey:  registry.CURRENT_USER,
		keyPath:  subkey,
		appName:  DefaultAutoStartAppName,
		execPath: execPath,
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

	// Enabling creates the key and writes the quoted path.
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

	k, err := registry.OpenKey(registry.CURRENT_USER, subkey, registry.QUERY_VALUE)
	if err != nil {
		t.Fatalf("OpenKey(%q) error = %v", subkey, err)
	}
	gotVal, _, err := k.GetStringValue(DefaultAutoStartAppName)
	_ = k.Close()
	if err != nil {
		t.Fatalf("GetStringValue error = %v", err)
	}
	wantVal := `"` + execPath + `"`
	if gotVal != wantVal {
		t.Fatalf("stored Run value = %q, want %q", gotVal, wantVal)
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
