//go:build windows

package platform

import (
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	monitorDefaultToPrimary uintptr = 1      // MONITOR_DEFAULTTOPRIMARY
	spiGetWorkArea          uintptr = 0x0030 // SPI_GETWORKAREA
	mdtEffectiveDPI         uintptr = 0      // MDT_EFFECTIVE_DPI
	defaultWindowsDPI       float32 = 96
)

// winRect mirrors Win32 RECT (WinDef.h, 16 bytes).
type winRect struct {
	left   int32
	top    int32
	right  int32
	bottom int32
}

// monitorInfo mirrors Win32 MONITORINFO (WinUser.h, 40 bytes).
type monitorInfo struct {
	cbSize    uint32
	rcMonitor winRect
	rcWork    winRect
	dwFlags   uint32
}

var (
	shcoreDLL = windows.NewLazySystemDLL("shcore.dll")

	procMonitorFromPoint = user32DLL.NewProc("MonitorFromPoint")
	procGetMonitorInfoW  = user32DLL.NewProc("GetMonitorInfoW")
	procGetDpiForSystem  = user32DLL.NewProc("GetDpiForSystem")
	procGetDpiForMonitor = shcoreDLL.NewProc("GetDpiForMonitor")
)

func platformPrimaryWorkArea() (WorkArea, bool) {
	hMon, rc, ok := queryPrimaryWorkRect()
	if !ok {
		return WorkArea{}, false
	}

	width := int(rc.right) - int(rc.left)
	height := int(rc.bottom) - int(rc.top)
	if width <= 0 || height <= 0 {
		return WorkArea{}, false
	}

	return WorkArea{
		X:      int(rc.left),
		Y:      int(rc.top),
		Width:  width,
		Height: height,
		Scale:  queryPrimaryScale(hMon),
	}, true
}

func queryPrimaryWorkRect() (uintptr, winRect, bool) {
	var hMon uintptr
	if procMonitorFromPoint.Find() == nil {
		if unsafe.Sizeof(uintptr(0)) == 8 {
			hMon, _, _ = syscall.SyscallN(procMonitorFromPoint.Addr(), 0, monitorDefaultToPrimary)
		} else {
			hMon, _, _ = syscall.SyscallN(procMonitorFromPoint.Addr(), 0, 0, monitorDefaultToPrimary)
		}
		if hMon != 0 && procGetMonitorInfoW.Find() == nil {
			mi := monitorInfo{
				cbSize: uint32(unsafe.Sizeof(monitorInfo{})),
			}
			ok, _, _ := syscall.SyscallN(
				procGetMonitorInfoW.Addr(),
				hMon,
				uintptr(unsafe.Pointer(&mi)),
			)
			runtime.KeepAlive(&mi)
			if ok != 0 {
				return hMon, mi.rcWork, true
			}
		}
	}

	if procSystemParametersInfoW.Find() == nil {
		var rc winRect
		ok, _, _ := syscall.SyscallN(
			procSystemParametersInfoW.Addr(),
			spiGetWorkArea,
			0,
			uintptr(unsafe.Pointer(&rc)),
			0,
		)
		runtime.KeepAlive(&rc)
		if ok != 0 {
			return hMon, rc, true
		}
	}

	return 0, winRect{}, false
}

func queryPrimaryScale(hMon uintptr) float32 {
	var dpi uint32
	if hMon != 0 && procGetDpiForMonitor.Find() == nil {
		var dpiX, dpiY uint32
		hr, _, _ := syscall.SyscallN(
			procGetDpiForMonitor.Addr(),
			hMon,
			mdtEffectiveDPI,
			uintptr(unsafe.Pointer(&dpiX)),
			uintptr(unsafe.Pointer(&dpiY)),
		)
		runtime.KeepAlive(&dpiX)
		runtime.KeepAlive(&dpiY)
		if hr == 0 && dpiX > 0 {
			dpi = dpiX
		}
	}
	if dpi == 0 && procGetDpiForSystem.Find() == nil {
		sysDPI, _, _ := syscall.SyscallN(procGetDpiForSystem.Addr())
		if sysDPI > 0 {
			dpi = uint32(sysDPI)
		}
	}
	if dpi == 0 {
		return 1
	}
	return max(float32(dpi)/defaultWindowsDPI, float32(1))
}
