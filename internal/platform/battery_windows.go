//go:build windows

package platform

import (
	"context"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	// systemBatteryStateInfoLevel is Win32 POWER_INFORMATION_LEVEL::SystemBatteryState.
	systemBatteryStateInfoLevel uintptr = 5
)

var (
	powrprofDLL                = windows.NewLazySystemDLL("powrprof.dll")
	procCallNtPowerInformation = powrprofDLL.NewProc("CallNtPowerInformation")
	procGetSystemPowerStatus   = kernel32DLL.NewProc("GetSystemPowerStatus")
)

// systemBatteryState matches the exact Win32 SYSTEM_BATTERY_STATE ABI layout
// (winnt.h): 32 bytes total on both amd64 and arm64.
type systemBatteryState struct {
	AcOnLine          byte
	BatteryPresent    byte
	Charging          byte
	Discharging       byte
	Spare1            [3]byte
	Tag               byte
	MaxCapacity       uint32
	RemainingCapacity uint32
	Rate              int32
	EstimatedTime     uint32
	DefaultAlert1     uint32
	DefaultAlert2     uint32
}

// systemPowerStatus matches the exact Win32 SYSTEM_POWER_STATUS ABI layout
// (winbase.h): 12 bytes total on both amd64 and arm64.
type systemPowerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

// Compile-time ABI size guards ensuring exact struct layouts on amd64 and arm64.
const (
	_ = uint(32 - unsafe.Sizeof(systemBatteryState{}))
	_ = uint(unsafe.Sizeof(systemBatteryState{}) - 32)
	_ = uint(12 - unsafe.Sizeof(systemPowerStatus{}))
	_ = uint(unsafe.Sizeof(systemPowerStatus{}) - 12)
)

func platformReadBatteryStatus(_ context.Context) (BatteryStatus, error) {
	ntRaw, ntErr := callNtSystemBatteryState()
	ntOK := ntErr == nil

	var (
		spsRaw windowsPowerStatusRaw
		spsOK  bool
		spsErr error
	)
	needSPS := !ntOK ||
		(ntRaw.BatteryPresent != 0 &&
			(ntRaw.MaxCapacity == 0 ||
				ntRaw.EstimatedTime == 0 ||
				ntRaw.EstimatedTime == winBatteryUnknownTime))
	if needSPS {
		spsRaw, spsErr = callGetSystemPowerStatus()
		spsOK = spsErr == nil
	}

	if !ntOK && !spsOK {
		return BatteryStatus{}, fmt.Errorf("platform: read windows battery status: nt=%v, sps=%w", ntErr, spsErr)
	}
	return buildWindowsBatteryStatus(ntRaw, ntOK, spsRaw, spsOK), nil
}

func callNtSystemBatteryState() (windowsBatteryStateRaw, error) {
	if err := procCallNtPowerInformation.Find(); err != nil {
		return windowsBatteryStateRaw{}, fmt.Errorf("resolve powrprof!CallNtPowerInformation: %w", err)
	}

	var state systemBatteryState
	status, _, _ := syscall.SyscallN(
		procCallNtPowerInformation.Addr(),
		systemBatteryStateInfoLevel,
		0,
		0,
		uintptr(unsafe.Pointer(&state)),
		unsafe.Sizeof(state),
	)
	runtime.KeepAlive(&state)
	if status != 0 {
		return windowsBatteryStateRaw{}, fmt.Errorf("CallNtPowerInformation(SystemBatteryState) failed: NTSTATUS 0x%08x", uint32(status))
	}

	return windowsBatteryStateRaw{
		AcOnLine:          state.AcOnLine,
		BatteryPresent:    state.BatteryPresent,
		Charging:          state.Charging,
		Discharging:       state.Discharging,
		MaxCapacity:       state.MaxCapacity,
		RemainingCapacity: state.RemainingCapacity,
		Rate:              state.Rate,
		EstimatedTime:     state.EstimatedTime,
	}, nil
}

func callGetSystemPowerStatus() (windowsPowerStatusRaw, error) {
	if err := procGetSystemPowerStatus.Find(); err != nil {
		return windowsPowerStatusRaw{}, fmt.Errorf("resolve kernel32!GetSystemPowerStatus: %w", err)
	}

	var sps systemPowerStatus
	ok, _, errno := syscall.SyscallN(
		procGetSystemPowerStatus.Addr(),
		uintptr(unsafe.Pointer(&sps)),
	)
	runtime.KeepAlive(&sps)
	if ok == 0 {
		if errno != 0 {
			return windowsPowerStatusRaw{}, fmt.Errorf("GetSystemPowerStatus: %w", errno)
		}
		return windowsPowerStatusRaw{}, fmt.Errorf("GetSystemPowerStatus failed")
	}

	return windowsPowerStatusRaw{
		ACLineStatus:       sps.ACLineStatus,
		BatteryFlag:        sps.BatteryFlag,
		BatteryLifePercent: sps.BatteryLifePercent,
		BatteryLifeTime:    sps.BatteryLifeTime,
	}, nil
}
