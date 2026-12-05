//go:build windows

package platform

import (
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

const (
	spiGetHighContrast           = 0x0042
	hcfHighContrastOn            = 0x00000001
	windowsPersonalizeKeyPath    = `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`
	windowsEnableTransparencyVal = "EnableTransparency"
)

var procSystemParametersInfoW = user32DLL.NewProc("SystemParametersInfoW")

// highContrastW mirrors Win32 HIGHCONTRASTW (WinUser.h).
type highContrastW struct {
	cbSize            uint32
	dwFlags           uint32
	lpszDefaultScheme *uint16
}

func platformPreferOpaqueSurfaces() bool {
	if windowsHighContrastActive() {
		return true
	}
	val, ok := windowsEnableTransparencyValue()
	return preferOpaqueFromSignals(false, val, ok)
}

func windowsHighContrastActive() bool {
	if procSystemParametersInfoW.Find() != nil {
		return false
	}
	hc := highContrastW{
		cbSize: uint32(unsafe.Sizeof(highContrastW{})),
	}
	r1, _, _ := procSystemParametersInfoW.Call(
		spiGetHighContrast,
		uintptr(hc.cbSize),
		uintptr(unsafe.Pointer(&hc)),
		0,
	)
	return r1 != 0 && (hc.dwFlags&hcfHighContrastOn) != 0
}

func windowsEnableTransparencyValue() (uint64, bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, windowsPersonalizeKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return 0, false
	}
	defer func() {
		_ = k.Close()
	}()

	val, valType, err := k.GetIntegerValue(windowsEnableTransparencyVal)
	if err != nil || valType != registry.DWORD {
		return 0, false
	}
	return val, true
}
