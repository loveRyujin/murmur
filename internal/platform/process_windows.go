//go:build windows

package platform

import (
	"context"
	"errors"
	"fmt"
	"math"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	th32csSnapProcess              uintptr = 0x00000002 // TH32CS_SNAPPROCESS
	processQueryLimitedInformation uintptr = 0x1000     // PROCESS_QUERY_LIMITED_INFORMATION
	maxProcessScanIterations               = 16384
)

var (
	procCreateToolhelp32Snapshot = kernel32DLL.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW          = kernel32DLL.NewProc("Process32FirstW")
	procProcess32NextW           = kernel32DLL.NewProc("Process32NextW")
	procOpenProcess              = kernel32DLL.NewProc("OpenProcess")
	procGetProcessTimes          = kernel32DLL.NewProc("GetProcessTimes")
	procCloseHandle              = kernel32DLL.NewProc("CloseHandle")
	procK32GetProcessMemoryInfo  = kernel32DLL.NewProc("K32GetProcessMemoryInfo")
)

// processMemoryCounters matches Win32 PROCESS_MEMORY_COUNTERS (psapi.h).
type processMemoryCounters struct {
	CB                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

type windowsProcessSampler struct {
	mu      sync.Mutex
	tracker processDeltaTracker
	numCPU  int
}

func newPlatformProcessSampler() ProcessSampler {
	return &windowsProcessSampler{
		tracker: newProcessDeltaTracker(),
		numCPU:  max(runtime.NumCPU(), 1),
	}
}

func (s *windowsProcessSampler) SampleTopProcesses(ctx context.Context) (TopProcessesSnapshot, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return TopProcessesSnapshot{}, err
		}
	}
	if err := resolveProcessProcs(); err != nil {
		return TopProcessesSnapshot{}, err
	}

	snapHandle, _, errno := syscall.SyscallN(
		procCreateToolhelp32Snapshot.Addr(),
		th32csSnapProcess,
		0,
	)
	if snapHandle == 0 || snapHandle == uintptr(windows.InvalidHandle) {
		if errno != 0 {
			return TopProcessesSnapshot{}, fmt.Errorf("platform: CreateToolhelp32Snapshot: %w", errno)
		}
		return TopProcessesSnapshot{}, errors.New("platform: CreateToolhelp32Snapshot failed")
	}
	defer closeWinHandle(snapHandle)

	s.mu.Lock()
	defer s.mu.Unlock()

	gen := s.tracker.beginScan()
	now := time.Now()

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))

	ok, _, errno := syscall.SyscallN(
		procProcess32FirstW.Addr(),
		snapHandle,
		uintptr(unsafe.Pointer(&entry)),
	)
	runtime.KeepAlive(&entry)
	if ok == 0 {
		if errors.Is(errno, windows.ERROR_NO_MORE_FILES) {
			s.tracker.reset()
			return TopProcessesSnapshot{Timestamp: now, CPUReady: false}, nil
		}
		if errno != 0 {
			return TopProcessesSnapshot{}, fmt.Errorf("platform: Process32FirstW: %w", errno)
		}
		return TopProcessesSnapshot{}, errors.New("platform: Process32FirstW failed")
	}

	var (
		sel      topProcessesSelector
		cpuReady bool
	)
	for iter := range maxProcessScanIterations {
		if iter&63 == 0 && ctx != nil {
			if err := ctx.Err(); err != nil {
				return TopProcessesSnapshot{}, err
			}
		}

		if entry.ProcessID > 0 && entry.ProcessID <= math.MaxInt32 {
			info, hasCPU, hasMem := s.inspectProcess(entry.ProcessID, &entry.ExeFile, now, gen)
			if hasMem {
				sel.insertMem(info)
			}
			if hasCPU {
				cpuReady = true
				sel.insertCPU(info)
			}
		}

		entry.Size = uint32(unsafe.Sizeof(entry))
		nextOK, _, _ := syscall.SyscallN(
			procProcess32NextW.Addr(),
			snapHandle,
			uintptr(unsafe.Pointer(&entry)),
		)
		runtime.KeepAlive(&entry)
		if nextOK == 0 {
			break
		}
	}

	s.tracker.prune(gen)
	return sel.snapshot(now, cpuReady), nil
}

func (s *windowsProcessSampler) inspectProcess(
	pid uint32,
	exeFile *[windows.MAX_PATH]uint16,
	now time.Time,
	gen uint64,
) (info ProcessInfo, hasCPU, hasMem bool) {
	name := cleanProcessName(windows.UTF16ToString(exeFile[:]))
	if name == "" {
		return ProcessInfo{}, false, false
	}

	procHandle, _, _ := syscall.SyscallN(
		procOpenProcess.Addr(),
		processQueryLimitedInformation,
		0,
		uintptr(pid),
	)
	if procHandle == 0 {
		// Silently skip inaccessible system / PPL processes (zero UAC).
		return ProcessInfo{}, false, false
	}
	defer closeWinHandle(procHandle)

	var (
		creationTime windows.Filetime
		exitTime     windows.Filetime
		kernelTime   windows.Filetime
		userTime     windows.Filetime
		cpuPct       float32
	)

	timesOK, _, _ := syscall.SyscallN(
		procGetProcessTimes.Addr(),
		procHandle,
		uintptr(unsafe.Pointer(&creationTime)),
		uintptr(unsafe.Pointer(&exitTime)),
		uintptr(unsafe.Pointer(&kernelTime)),
		uintptr(unsafe.Pointer(&userTime)),
	)
	runtime.KeepAlive(&creationTime)
	runtime.KeepAlive(&exitTime)
	runtime.KeepAlive(&kernelTime)
	runtime.KeepAlive(&userTime)

	if timesOK != 0 {
		total100ns := filetimeToUint64(kernelTime) + filetimeToUint64(userTime)
		cpuPct, hasCPU = s.tracker.record(
			pid,
			filetimeToUint64(creationTime),
			total100ns,
			now,
			gen,
			s.numCPU,
		)
	}

	var pmc processMemoryCounters
	pmc.CB = uint32(unsafe.Sizeof(pmc))
	memOK, _, _ := syscall.SyscallN(
		procK32GetProcessMemoryInfo.Addr(),
		procHandle,
		uintptr(unsafe.Pointer(&pmc)),
		uintptr(pmc.CB),
	)
	runtime.KeepAlive(&pmc)

	var memBytes uint64
	if memOK != 0 {
		hasMem = true
		memBytes = uint64(pmc.WorkingSetSize)
	}

	if !hasCPU && !hasMem {
		return ProcessInfo{}, false, false
	}

	return ProcessInfo{
		PID:        int32(pid),
		Name:       name,
		CPUPercent: cpuPct,
		MemBytes:   memBytes,
	}, hasCPU, hasMem
}

func resolveProcessProcs() error {
	for _, proc := range []*windows.LazyProc{
		procCreateToolhelp32Snapshot,
		procProcess32FirstW,
		procProcess32NextW,
		procOpenProcess,
		procGetProcessTimes,
		procCloseHandle,
		procK32GetProcessMemoryInfo,
	} {
		if err := proc.Find(); err != nil {
			return fmt.Errorf("platform: resolve kernel32!%s: %w", proc.Name, err)
		}
	}
	return nil
}

func closeWinHandle(h uintptr) {
	if h == 0 || h == uintptr(windows.InvalidHandle) {
		return
	}
	_, _, _ = syscall.SyscallN(procCloseHandle.Addr(), h)
}

func filetimeToUint64(ft windows.Filetime) uint64 {
	return uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime)
}
