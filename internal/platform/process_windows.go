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

type winProcessKey struct {
	pid          uint32
	creationTime uint64
}

type winCPUSample struct {
	cpu100ns  uint64
	sampledAt time.Time
	seenGen   uint64
}

type windowsProcessSampler struct {
	mu     sync.Mutex
	prev   map[winProcessKey]winCPUSample
	gen    uint64
	numCPU int
}

func newPlatformProcessSampler() ProcessSampler {
	return &windowsProcessSampler{
		prev:   make(map[winProcessKey]winCPUSample, 128),
		numCPU: max(runtime.NumCPU(), 1),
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

	s.gen++
	gen := s.gen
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
			clear(s.prev)
			return TopProcessesSnapshot{Timestamp: now}, nil
		}
		if errno != 0 {
			return TopProcessesSnapshot{}, fmt.Errorf("platform: Process32FirstW: %w", errno)
		}
		return TopProcessesSnapshot{}, errors.New("platform: Process32FirstW failed")
	}

	var sel topProcessesSelector
	for iter := range maxProcessScanIterations {
		if iter&63 == 0 && ctx != nil {
			if err := ctx.Err(); err != nil {
				return TopProcessesSnapshot{}, err
			}
		}

		if entry.ProcessID > 0 && entry.ProcessID <= math.MaxInt32 {
			if info, valid := s.inspectProcess(entry.ProcessID, &entry.ExeFile, now, gen); valid {
				sel.insert(info)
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

	for key, prev := range s.prev {
		if prev.seenGen != gen {
			delete(s.prev, key)
		}
	}

	return sel.snapshot(now), nil
}

func (s *windowsProcessSampler) inspectProcess(
	pid uint32,
	exeFile *[windows.MAX_PATH]uint16,
	now time.Time,
	gen uint64,
) (ProcessInfo, bool) {
	name := cleanProcessName(windows.UTF16ToString(exeFile[:]))
	if name == "" {
		return ProcessInfo{}, false
	}

	procHandle, _, _ := syscall.SyscallN(
		procOpenProcess.Addr(),
		processQueryLimitedInformation,
		0,
		uintptr(pid),
	)
	if procHandle == 0 {
		// Silently skip inaccessible system / PPL processes (zero UAC).
		return ProcessInfo{}, false
	}
	defer closeWinHandle(procHandle)

	var (
		creationTime windows.Filetime
		exitTime     windows.Filetime
		kernelTime   windows.Filetime
		userTime     windows.Filetime
		cpuPct       float32
		hasData      bool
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
		hasData = true
		key := winProcessKey{
			pid:          pid,
			creationTime: filetimeToUint64(creationTime),
		}
		total100ns := filetimeToUint64(kernelTime) + filetimeToUint64(userTime)
		if prev, exists := s.prev[key]; exists && now.After(prev.sampledAt) && total100ns >= prev.cpu100ns {
			elapsed100ns := float64(now.Sub(prev.sampledAt).Nanoseconds()) / 100.0
			if elapsed100ns > 0 {
				delta := float64(total100ns - prev.cpu100ns)
				cpuPct = clampCPUPercent((delta / (elapsed100ns * float64(s.numCPU))) * 100.0)
			}
		}
		s.prev[key] = winCPUSample{
			cpu100ns:  total100ns,
			sampledAt: now,
			seenGen:   gen,
		}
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
		hasData = true
		memBytes = uint64(pmc.WorkingSetSize)
	}

	if !hasData {
		return ProcessInfo{}, false
	}

	return ProcessInfo{
		PID:        int32(pid),
		Name:       name,
		CPUPercent: cpuPct,
		MemBytes:   memBytes,
	}, true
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
