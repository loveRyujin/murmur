//go:build windows

package platform

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	th32csSnapProcess              uintptr = 0x00000002 // TH32CS_SNAPPROCESS
	processQueryLimitedInformation uintptr = 0x1000     // PROCESS_QUERY_LIMITED_INFORMATION
	maxProcessScanIterations               = 16384
	pdhGPUProcessDedicatedPath             = `\GPU Process Memory(*)\Dedicated Usage`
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
	closed  bool
	tracker processDeltaTracker
	numCPU  int

	gpuEnabled atomic.Bool
	targetLUID atomic.Uint64

	pidNames map[uint32]string
	pidVRAM  map[uint32]uint64

	pdhQuery      uintptr
	pdhCounter    uintptr
	pdhInitFailed bool
	pdhBuf        []uint64 // 8-byte aligned reusable buffer for PdhGetFormattedCounterArrayW
}

var (
	_ GPUProcessFilterSetter = (*windowsProcessSampler)(nil)
	_ GPUProcessControl      = (*windowsProcessSampler)(nil)
	_ io.Closer              = (*windowsProcessSampler)(nil)
)

func platformSupportsGPUProcessMemory() bool {
	return true
}

func newPlatformProcessSampler() ProcessSampler {
	s := &windowsProcessSampler{
		tracker:  newProcessDeltaTracker(),
		numCPU:   max(runtime.NumCPU(), 1),
		pidNames: make(map[uint32]string, 128),
		pidVRAM:  make(map[uint32]uint64, 32),
	}
	s.gpuEnabled.Store(true)
	return s
}

func (s *windowsProcessSampler) SetGPUProcessEnabled(enabled bool) {
	s.gpuEnabled.Store(enabled)
}

func (s *windowsProcessSampler) SetGPUAdapterID(id string) {
	if luid, ok := parseLUIDString(id); ok {
		s.targetLUID.Store(luid)
	} else {
		s.targetLUID.Store(0)
	}
}

func (s *windowsProcessSampler) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.closed = true
	if s.pdhQuery != 0 {
		if procPdhCloseQuery.Find() == nil {
			_, _, _ = syscall.SyscallN(procPdhCloseQuery.Addr(), s.pdhQuery)
		}
		s.pdhQuery = 0
	}
	s.pdhCounter = 0
	s.pdhBuf = nil
	clear(s.pidNames)
	clear(s.pidVRAM)
	return nil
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

	if s.closed {
		return TopProcessesSnapshot{}, errors.New("platform: process sampler closed")
	}

	gpuEnabled := s.gpuEnabled.Load()
	gen := s.tracker.beginScan()
	now := time.Now()
	if gpuEnabled {
		clear(s.pidNames)
	}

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
			return TopProcessesSnapshot{Timestamp: now, CPUReady: false, GPUSupported: false}, nil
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
			name := cleanProcessName(windows.UTF16ToString(entry.ExeFile[:]))
			if name != "" {
				if gpuEnabled {
					// Record PID -> exe name BEFORE OpenProcess so protected
					// system processes such as dwm.exe still resolve cleanly for
					// PDH GPU VRAM attribution without requiring UAC elevation.
					s.pidNames[entry.ProcessID] = name
				}
				info, hasCPU, hasMem := s.inspectProcess(entry.ProcessID, name, now, gen)
				if hasMem {
					sel.insertMem(info)
				}
				if hasCPU {
					cpuReady = true
					sel.insertCPU(info)
				}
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
	gpuSupported := false
	if gpuEnabled {
		gpuSupported = s.sampleGPUProcessVRAMLocked(&sel)
	}
	return sel.snapshotWithGPU(now, cpuReady, gpuSupported), nil
}

func (s *windowsProcessSampler) inspectProcess(
	pid uint32,
	name string,
	now time.Time,
	gen uint64,
) (info ProcessInfo, hasCPU, hasMem bool) {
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

func (s *windowsProcessSampler) ensurePDHLocked() bool {
	if s.pdhQuery != 0 && s.pdhCounter != 0 {
		return true
	}
	if s.pdhInitFailed {
		return false
	}
	for _, proc := range []*windows.LazyProc{
		procPdhOpenQueryW,
		procPdhAddEnglishCounterW,
		procPdhCollectQueryData,
		procPdhGetFormattedCounterArrayW,
		procPdhCloseQuery,
	} {
		if err := proc.Find(); err != nil {
			s.pdhInitFailed = true
			return false
		}
	}

	var query uintptr
	st, _, _ := syscall.SyscallN(
		procPdhOpenQueryW.Addr(),
		0,
		0,
		uintptr(unsafe.Pointer(&query)),
	)
	if uint32(st) != pdhErrorSuccess || query == 0 {
		s.pdhInitFailed = true
		return false
	}

	counter := addPDHEnglishCounter(query, pdhGPUProcessDedicatedPath)
	if counter == 0 {
		_, _, _ = syscall.SyscallN(procPdhCloseQuery.Addr(), query)
		s.pdhInitFailed = true
		return false
	}

	s.pdhQuery = query
	s.pdhCounter = counter
	return true
}

func (s *windowsProcessSampler) sampleGPUProcessVRAMLocked(sel *topProcessesSelector) bool {
	clear(s.pidVRAM)
	if !s.ensurePDHLocked() {
		return false
	}

	// Dedicated Usage is a point-in-time counter valid on the first collect.
	st, _, _ := syscall.SyscallN(procPdhCollectQueryData.Addr(), s.pdhQuery)
	if uint32(st) != pdhErrorSuccess {
		return true
	}

	itemCount := readPDHCounterArray(s.pdhCounter, pdhFmtLarge, &s.pdhBuf)
	if itemCount == 0 || len(s.pdhBuf) == 0 {
		return true
	}

	maxItems := uint32((len(s.pdhBuf) * 8) / int(unsafe.Sizeof(pdhFmtCounterValueItemLargeW{})))
	count := min(itemCount, maxItems)
	items := unsafe.Slice((*pdhFmtCounterValueItemLargeW)(unsafe.Pointer(&s.pdhBuf[0])), count)

	targetLUID := s.targetLUID.Load()
	for i := range items {
		item := items[i]
		if item.Name == nil {
			continue
		}
		if item.FmtValue.CStatus != pdhCStatusValidData && item.FmtValue.CStatus != pdhCStatusNewData {
			continue
		}
		if item.FmtValue.LargeValue <= 0 {
			continue
		}
		pid, luid, ok := parsePDHGPUProcessInstanceUTF16(utf16PtrToSlice(item.Name, s.pdhBuf))
		if !ok {
			continue
		}
		addPDHGPUProcessVRAM(s.pidVRAM, pid, luid, uint64(item.FmtValue.LargeValue), targetLUID)
	}
	runtime.KeepAlive(s.pdhBuf)

	selectTopGPUProcesses(s.pidVRAM, s.pidNames, sel)
	return true
}
