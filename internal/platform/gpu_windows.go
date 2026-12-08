//go:build windows

package platform

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	// DXGI constants.
	dxgiErrorNotFound         uint32  = 0x887A0002
	dxgiMemorySegmentLocal    uintptr = 0
	dxgiMemorySegmentNonLocal uintptr = 1
	dxgiMaxEnumeratedAdapters         = 16

	// PDH constants.
	pdhErrorSuccess         uint32 = 0x00000000
	pdhMoreData             uint32 = 0x800007D2
	pdhFmtDouble            uint32 = 0x00000200
	pdhFmtLarge             uint32 = 0x00000400
	pdhCStatusValidData     uint32 = 0x00000000
	pdhCStatusNewData       uint32 = 0x00000001
	pdhMaxBufferBytes       uint32 = 4 << 20 // 4 MiB safety cap
	pdhMaxInstanceNameChars        = 1024

	pdhGPUEngineCounterPath    = `\GPU Engine(*)\Utilization Percentage`
	pdhGPUAdapterDedicatedPath = `\GPU Adapter Memory(*)\Dedicated Usage`
	pdhGPUAdapterSharedPath    = `\GPU Adapter Memory(*)\Shared Usage`

	// NVML constants.
	nvmlSuccess            uint32 = 0
	nvmlErrorUninitialized uint32 = 1
	nvmlErrorGPUIsLost     uint32 = 15
	nvmlErrorResetRequired uint32 = 22
	nvmlMaxDevices         uint32 = 16
	nvmlDeviceNameBufLen          = 96
	nvmlRetryCooldownTicks        = 30
	nvmlIdleShutdownTicks         = 10
)

var (
	dxgiDLL                = windows.NewLazySystemDLL("dxgi.dll")
	procCreateDXGIFactory1 = dxgiDLL.NewProc("CreateDXGIFactory1")

	pdhDLL                           = windows.NewLazySystemDLL("pdh.dll")
	procPdhOpenQueryW                = pdhDLL.NewProc("PdhOpenQueryW")
	procPdhAddEnglishCounterW        = pdhDLL.NewProc("PdhAddEnglishCounterW")
	procPdhCollectQueryData          = pdhDLL.NewProc("PdhCollectQueryData")
	procPdhGetFormattedCounterArrayW = pdhDLL.NewProc("PdhGetFormattedCounterArrayW")
	procPdhCloseQuery                = pdhDLL.NewProc("PdhCloseQuery")

	nvmlDLL                           = windows.NewLazySystemDLL("nvml.dll")
	procNVMLInitV2                    = nvmlDLL.NewProc("nvmlInit_v2")
	procNVMLShutdown                  = nvmlDLL.NewProc("nvmlShutdown")
	procNVMLDeviceGetCountV2          = nvmlDLL.NewProc("nvmlDeviceGetCount_v2")
	procNVMLDeviceGetHandleByIndexV2  = nvmlDLL.NewProc("nvmlDeviceGetHandleByIndex_v2")
	procNVMLDeviceGetPciInfoV3        = nvmlDLL.NewProc("nvmlDeviceGetPciInfo_v3")
	procNVMLDeviceGetPciInfoV2        = nvmlDLL.NewProc("nvmlDeviceGetPciInfo_v2")
	procNVMLDeviceGetPciInfo          = nvmlDLL.NewProc("nvmlDeviceGetPciInfo")
	procNVMLDeviceGetName             = nvmlDLL.NewProc("nvmlDeviceGetName")
	procNVMLDeviceGetNumGpuCores      = nvmlDLL.NewProc("nvmlDeviceGetNumGpuCores")
	procNVMLDeviceGetUtilizationRates = nvmlDLL.NewProc("nvmlDeviceGetUtilizationRates")
	procNVMLDeviceGetMemoryInfo       = nvmlDLL.NewProc("nvmlDeviceGetMemoryInfo")

	// IID_IDXGIFactory1 = {770aae78-f26f-4dba-a829-253c83d1b387}.
	iidIDXGIFactory1 = windows.GUID{
		Data1: 0x770aae78,
		Data2: 0xf26f,
		Data3: 0x4dba,
		Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87},
	}

	// IID_IDXGIAdapter3 = {645967A4-1392-4310-A798-8053CE3E93FD}.
	iidIDXGIAdapter3 = windows.GUID{
		Data1: 0x645967a4,
		Data2: 0x1392,
		Data3: 0x4310,
		Data4: [8]byte{0xa7, 0x98, 0x80, 0x53, 0xce, 0x3e, 0x93, 0xfd},
	}
)

// COM vtable definitions matching Windows SDK dxgi.h and dxgi1_4.h.
type dxgiFactory1Vtbl struct {
	QueryInterface        uintptr // slot 0  (IUnknown)
	AddRef                uintptr // slot 1  (IUnknown)
	Release               uintptr // slot 2  (IUnknown)
	SetPrivateData        uintptr // slot 3  (IDXGIObject)
	SetPrivateDataIface   uintptr // slot 4  (IDXGIObject)
	GetPrivateData        uintptr // slot 5  (IDXGIObject)
	GetParent             uintptr // slot 6  (IDXGIObject)
	EnumAdapters          uintptr // slot 7  (IDXGIFactory)
	MakeWindowAssociation uintptr // slot 8  (IDXGIFactory)
	GetWindowAssociation  uintptr // slot 9  (IDXGIFactory)
	CreateSwapChain       uintptr // slot 10 (IDXGIFactory)
	CreateSoftwareAdapter uintptr // slot 11 (IDXGIFactory)
	EnumAdapters1         uintptr // slot 12 (IDXGIFactory1)
	IsCurrent             uintptr // slot 13 (IDXGIFactory1)
}

type iDXGIFactory1 struct {
	vtbl *dxgiFactory1Vtbl
}

type dxgiAdapter1Vtbl struct {
	QueryInterface        uintptr // slot 0  (IUnknown)
	AddRef                uintptr // slot 1  (IUnknown)
	Release               uintptr // slot 2  (IUnknown)
	SetPrivateData        uintptr // slot 3  (IDXGIObject)
	SetPrivateDataIface   uintptr // slot 4  (IDXGIObject)
	GetPrivateData        uintptr // slot 5  (IDXGIObject)
	GetParent             uintptr // slot 6  (IDXGIObject)
	EnumOutputs           uintptr // slot 7  (IDXGIAdapter)
	GetDesc               uintptr // slot 8  (IDXGIAdapter)
	CheckInterfaceSupport uintptr // slot 9  (IDXGIAdapter)
	GetDesc1              uintptr // slot 10 (IDXGIAdapter1)
}

type iDXGIAdapter1 struct {
	vtbl *dxgiAdapter1Vtbl
}

type dxgiAdapter3Vtbl struct {
	QueryInterface                           uintptr // slot 0  (IUnknown)
	AddRef                                   uintptr // slot 1  (IUnknown)
	Release                                  uintptr // slot 2  (IUnknown)
	SetPrivateData                           uintptr // slot 3  (IDXGIObject)
	SetPrivateDataIface                      uintptr // slot 4  (IDXGIObject)
	GetPrivateData                           uintptr // slot 5  (IDXGIObject)
	GetParent                                uintptr // slot 6  (IDXGIObject)
	EnumOutputs                              uintptr // slot 7  (IDXGIAdapter)
	GetDesc                                  uintptr // slot 8  (IDXGIAdapter)
	CheckInterfaceSupport                    uintptr // slot 9  (IDXGIAdapter)
	GetDesc1                                 uintptr // slot 10 (IDXGIAdapter1)
	GetDesc2                                 uintptr // slot 11 (IDXGIAdapter2)
	RegisterHardwareContentProtectionEvent   uintptr // slot 12 (IDXGIAdapter3)
	UnregisterHardwareContentProtectionEvent uintptr // slot 13 (IDXGIAdapter3)
	QueryVideoMemoryInfo                     uintptr // slot 14 (IDXGIAdapter3)
	SetVideoMemoryReservation                uintptr // slot 15 (IDXGIAdapter3)
	RegisterVideoMemoryBudgetChangeEvent     uintptr // slot 16 (IDXGIAdapter3)
	UnregisterVideoMemoryBudgetChangeEvent   uintptr // slot 17 (IDXGIAdapter3)
}

type iDXGIAdapter3 struct {
	vtbl *dxgiAdapter3Vtbl
}

// dxgiLUID matches Win32 LUID (winnt.h): 8 bytes.
type dxgiLUID struct {
	LowPart  uint32
	HighPart int32
}

// dxgiAdapterDesc1 matches DXGI_ADAPTER_DESC1 (dxgi.h):
// 312 bytes on 64-bit Windows (amd64/arm64) and 296 bytes on 32-bit Windows.
type dxgiAdapterDesc1 struct {
	Description           [128]uint16
	VendorId              uint32
	DeviceId              uint32
	SubSysId              uint32
	Revision              uint32
	DedicatedVideoMemory  uintptr
	DedicatedSystemMemory uintptr
	SharedSystemMemory    uintptr
	AdapterLuid           dxgiLUID
	Flags                 uint32
}

// dxgiQueryVideoMemoryInfo matches DXGI_QUERY_VIDEO_MEMORY_INFO (dxgi1_4.h): 32 bytes.
type dxgiQueryVideoMemoryInfo struct {
	Budget                  uint64
	CurrentUsage            uint64
	AvailableForReservation uint64
	CurrentReservation      uint64
}

// pdhFmtCounterValue matches PDH_FMT_COUNTERVALUE (pdh.h) with double union member: 16 bytes.
type pdhFmtCounterValue struct {
	CStatus     uint32
	_           uint32
	DoubleValue float64
}

// pdhFmtCounterValueItemW matches PDH_FMT_COUNTERVALUE_ITEM_W (pdh.h):
// 24 bytes on 64-bit Windows.
type pdhFmtCounterValueItemW struct {
	Name     *uint16
	FmtValue pdhFmtCounterValue
}

// pdhFmtCounterValueLarge matches PDH_FMT_COUNTERVALUE (pdh.h) with largeValue
// (int64) union member: 16 bytes.
type pdhFmtCounterValueLarge struct {
	CStatus    uint32
	_          uint32
	LargeValue int64
}

// pdhFmtCounterValueItemLargeW matches PDH_FMT_COUNTERVALUE_ITEM_W (pdh.h)
// formatted with PDH_FMT_LARGE: 24 bytes on 64-bit Windows.
type pdhFmtCounterValueItemLargeW struct {
	Name     *uint16
	FmtValue pdhFmtCounterValueLarge
}

// nvmlUtilization matches nvmlUtilization_t (nvml.h): 8 bytes.
type nvmlUtilization struct {
	GPU    uint32
	Memory uint32
}

// nvmlMemory matches nvmlMemory_t (nvml.h): 24 bytes.
type nvmlMemory struct {
	Total uint64
	Free  uint64
	Used  uint64
}

// nvmlPciInfo matches nvmlPciInfo_t (nvml.h): 68 bytes.
type nvmlPciInfo struct {
	BusIDLegacy    [16]byte
	Domain         uint32
	Bus            uint32
	Device         uint32
	PCIDeviceID    uint32
	PCISubSystemID uint32
	BusID          [32]byte
}

// Compile-time ABI size and vtable slot guards for DXGI, PDH, and NVML structs.
const (
	ptrSize = unsafe.Sizeof(uintptr(0))

	// DXGI_ADAPTER_DESC1:
	//   64-bit: 256 + 16 + 24 + 8 + 4 + 4(pad) = 312 bytes
	//   32-bit: 256 + 16 + 12 + 8 + 4 = 296 bytes
	expectedDXGIAdapterDesc1Size = 256 + 16 + 3*ptrSize + 8 + ptrSize
	_                            = uint(expectedDXGIAdapterDesc1Size - unsafe.Sizeof(dxgiAdapterDesc1{}))
	_                            = uint(unsafe.Sizeof(dxgiAdapterDesc1{}) - expectedDXGIAdapterDesc1Size)

	_ = uint(8 - unsafe.Sizeof(dxgiLUID{}))
	_ = uint(unsafe.Sizeof(dxgiLUID{}) - 8)

	_ = uint(32 - unsafe.Sizeof(dxgiQueryVideoMemoryInfo{}))
	_ = uint(unsafe.Sizeof(dxgiQueryVideoMemoryInfo{}) - 32)

	_ = uint(16 - unsafe.Sizeof(pdhFmtCounterValue{}))
	_ = uint(unsafe.Sizeof(pdhFmtCounterValue{}) - 16)

	expectedPDHItemWSize = ptrSize + 16
	_                    = uint(expectedPDHItemWSize - unsafe.Sizeof(pdhFmtCounterValueItemW{}))
	_                    = uint(unsafe.Sizeof(pdhFmtCounterValueItemW{}) - expectedPDHItemWSize)

	_ = uint(16 - unsafe.Sizeof(pdhFmtCounterValueLarge{}))
	_ = uint(unsafe.Sizeof(pdhFmtCounterValueLarge{}) - 16)

	_ = uint(expectedPDHItemWSize - unsafe.Sizeof(pdhFmtCounterValueItemLargeW{}))
	_ = uint(unsafe.Sizeof(pdhFmtCounterValueItemLargeW{}) - expectedPDHItemWSize)

	_ = uint(8 - unsafe.Sizeof(nvmlUtilization{}))
	_ = uint(unsafe.Sizeof(nvmlUtilization{}) - 8)

	_ = uint(24 - unsafe.Sizeof(nvmlMemory{}))
	_ = uint(unsafe.Sizeof(nvmlMemory{}) - 24)

	_ = uint(68 - unsafe.Sizeof(nvmlPciInfo{}))
	_ = uint(unsafe.Sizeof(nvmlPciInfo{}) - 68)
	_ = uint(28 - unsafe.Offsetof(nvmlPciInfo{}.PCIDeviceID))
	_ = uint(unsafe.Offsetof(nvmlPciInfo{}.PCIDeviceID) - 28)
	_ = uint(32 - unsafe.Offsetof(nvmlPciInfo{}.PCISubSystemID))
	_ = uint(unsafe.Offsetof(nvmlPciInfo{}.PCISubSystemID) - 32)

	// COM vtable slot guards.
	_ = uint(12*ptrSize - unsafe.Offsetof(dxgiFactory1Vtbl{}.EnumAdapters1))
	_ = uint(unsafe.Offsetof(dxgiFactory1Vtbl{}.EnumAdapters1) - 12*ptrSize)
	_ = uint(13*ptrSize - unsafe.Offsetof(dxgiFactory1Vtbl{}.IsCurrent))
	_ = uint(unsafe.Offsetof(dxgiFactory1Vtbl{}.IsCurrent) - 13*ptrSize)
	_ = uint(10*ptrSize - unsafe.Offsetof(dxgiAdapter1Vtbl{}.GetDesc1))
	_ = uint(unsafe.Offsetof(dxgiAdapter1Vtbl{}.GetDesc1) - 10*ptrSize)
	_ = uint(14*ptrSize - unsafe.Offsetof(dxgiAdapter3Vtbl{}.QueryVideoMemoryInfo))
	_ = uint(unsafe.Offsetof(dxgiAdapter3Vtbl{}.QueryVideoMemoryInfo) - 14*ptrSize)
)

func (f *iDXGIFactory1) release() {
	if f == nil || f.vtbl == nil {
		return
	}
	_, _, _ = syscall.SyscallN(f.vtbl.Release, uintptr(unsafe.Pointer(f)))
}

func (f *iDXGIFactory1) isCurrent() bool {
	if f == nil || f.vtbl == nil {
		return false
	}
	r, _, _ := syscall.SyscallN(f.vtbl.IsCurrent, uintptr(unsafe.Pointer(f)))
	return r != 0
}

func (f *iDXGIFactory1) enumAdapters1(index uint32) (*iDXGIAdapter1, uint32) {
	if f == nil || f.vtbl == nil {
		return nil, dxgiErrorNotFound
	}
	var adapter *iDXGIAdapter1
	hr, _, _ := syscall.SyscallN(
		f.vtbl.EnumAdapters1,
		uintptr(unsafe.Pointer(f)),
		uintptr(index),
		uintptr(unsafe.Pointer(&adapter)),
	)
	return adapter, uint32(hr)
}

func (a *iDXGIAdapter1) release() {
	if a == nil || a.vtbl == nil {
		return
	}
	_, _, _ = syscall.SyscallN(a.vtbl.Release, uintptr(unsafe.Pointer(a)))
}

func (a *iDXGIAdapter1) getDesc1() (dxgiAdapterDesc1, bool) {
	if a == nil || a.vtbl == nil {
		return dxgiAdapterDesc1{}, false
	}
	var desc dxgiAdapterDesc1
	hr, _, _ := syscall.SyscallN(
		a.vtbl.GetDesc1,
		uintptr(unsafe.Pointer(a)),
		uintptr(unsafe.Pointer(&desc)),
	)
	runtime.KeepAlive(&desc)
	return desc, int32(hr) >= 0
}

func (a *iDXGIAdapter1) queryAdapter3() *iDXGIAdapter3 {
	if a == nil || a.vtbl == nil {
		return nil
	}
	var adapter3 *iDXGIAdapter3
	hr, _, _ := syscall.SyscallN(
		a.vtbl.QueryInterface,
		uintptr(unsafe.Pointer(a)),
		uintptr(unsafe.Pointer(&iidIDXGIAdapter3)),
		uintptr(unsafe.Pointer(&adapter3)),
	)
	runtime.KeepAlive(&iidIDXGIAdapter3)
	if int32(hr) < 0 {
		return nil
	}
	return adapter3
}

func (a *iDXGIAdapter3) release() {
	if a == nil || a.vtbl == nil {
		return
	}
	_, _, _ = syscall.SyscallN(a.vtbl.Release, uintptr(unsafe.Pointer(a)))
}

func (a *iDXGIAdapter3) queryVideoMemoryInfo(segmentGroup uintptr) (dxgiQueryVideoMemoryInfo, bool) {
	if a == nil || a.vtbl == nil {
		return dxgiQueryVideoMemoryInfo{}, false
	}
	var info dxgiQueryVideoMemoryInfo
	hr, _, _ := syscall.SyscallN(
		a.vtbl.QueryVideoMemoryInfo,
		uintptr(unsafe.Pointer(a)),
		0,
		segmentGroup,
		uintptr(unsafe.Pointer(&info)),
	)
	runtime.KeepAlive(&info)
	if int32(hr) < 0 {
		return dxgiQueryVideoMemoryInfo{}, false
	}
	return info, true
}

type cachedDXGIAdapter struct {
	luid           uint64
	id             string
	name           string
	vendorID       uint32
	deviceID       uint32
	subSysID       uint32
	vramTotalBytes uint64
	coreCount      uint32
	isDiscrete     bool
	adapter3       *iDXGIAdapter3
	nvmlHandle     uintptr
}

type windowsGPUReader struct {
	mu     sync.Mutex
	closed bool
	active atomic.Bool

	dxgiFactory *iDXGIFactory1
	adapters    []cachedDXGIAdapter

	pdhQuery            uintptr
	pdhCounter          uintptr
	pdhDedicatedCounter uintptr
	pdhSharedCounter    uintptr
	pdhPrimed           bool
	pdhInitFailed       bool
	pdhBuf              []uint64 // 8-byte aligned reusable buffer for PdhGetFormattedCounterArrayW
	pdhEngineSum        map[pdhEngineKey]float64
	pdhLUIDUtil         map[uint64]float32
	pdhLUIDEngines      map[uint64][MaxGPUEngines]float32
	pdhDedicatedBytes   map[uint64]uint64
	pdhSharedBytes      map[uint64]uint64
	pdhHasDedicated     map[uint64]bool
	pdhHasShared        map[uint64]bool
	resultScratch       []GPUAdapterStatus

	nvmlInitialized   bool
	nvmlDLLMissing    bool
	nvmlRetryCooldown int
	nvmlIdleTicks     int
}

var _ GPUActiveSetter = (*windowsGPUReader)(nil)

func platformGPUDemandGated() bool {
	return false
}

func newPlatformGPUReader() GPUReader {
	return &windowsGPUReader{
		pdhEngineSum:      make(map[pdhEngineKey]float64, 32),
		pdhLUIDUtil:       make(map[uint64]float32, MaxGPUs),
		pdhLUIDEngines:    make(map[uint64][MaxGPUEngines]float32, MaxGPUs),
		pdhDedicatedBytes: make(map[uint64]uint64, MaxGPUs),
		pdhSharedBytes:    make(map[uint64]uint64, MaxGPUs),
		pdhHasDedicated:   make(map[uint64]bool, MaxGPUs),
		pdhHasShared:      make(map[uint64]bool, MaxGPUs),
	}
}

func (r *windowsGPUReader) SetActive(active bool) {
	r.active.Store(active)
}

func (r *windowsGPUReader) Sample(ctx context.Context) ([]GPUAdapterStatus, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, nil
	}

	if err := r.ensureAdaptersLocked(); err != nil {
		// Headless/RDP/container hosts without DXGI or hardware GPUs degrade
		// gracefully with an empty adapter list rather than logging errors.
		return nil, nil
	}
	if len(r.adapters) == 0 {
		return nil, nil
	}

	r.samplePDHLocked()

	if r.nvmlRetryCooldown > 0 {
		r.nvmlRetryCooldown--
	}

	anyNVMLNeeded := false
	nvmlResetTriggered := false

	r.resultScratch = r.resultScratch[:0]
	for i := range r.adapters {
		a := &r.adapters[i]
		utilPct := r.pdhLUIDUtil[a.luid]
		vramTotal := a.vramTotalBytes
		var vramUsed uint64
		gotVRAMUsed := false

		// Prefer system-wide WDDM PDH Dedicated Usage first and keep DXGI
		// VRAMTotalBytes steady so totals never jump between PDH and NVML when
		// opening/closing the UI.
		if r.pdhHasDedicated[a.luid] {
			vramUsed = r.pdhDedicatedBytes[a.luid]
			gotVRAMUsed = true
		}

		// Optimus sleep protection: only initialize and query NVML on an NVIDIA
		// adapter when a GPU UI surface is visible or PDH already sees activity.
		if a.vendorID == pciVendorNVIDIA && (r.active.Load() || utilPct > 0) {
			anyNVMLNeeded = true
			if !nvmlResetTriggered && r.ensureNVMLLocked() && a.nvmlHandle != 0 {
				if nvmlUtil, st := queryNVMLUtilization(a.nvmlHandle); st == nvmlSuccess {
					utilPct = clampGPUPercent(float32(nvmlUtil.GPU))
				} else if isNVMLFatalStatus(st) {
					r.releaseNVMLLocked()
					r.nvmlRetryCooldown = nvmlRetryCooldownTicks
					nvmlResetTriggered = true
				}
				if !nvmlResetTriggered && (!gotVRAMUsed || vramTotal == 0) && a.nvmlHandle != 0 {
					if nvmlMem, st := queryNVMLMemory(a.nvmlHandle); st == nvmlSuccess {
						if !gotVRAMUsed {
							vramUsed = nvmlMem.Used
							gotVRAMUsed = true
						}
						if vramTotal == 0 && nvmlMem.Total > 0 {
							vramTotal = nvmlMem.Total
						}
					} else if isNVMLFatalStatus(st) {
						r.releaseNVMLLocked()
						r.nvmlRetryCooldown = nvmlRetryCooldownTicks
						nvmlResetTriggered = true
					}
				}
			}
		}

		if !gotVRAMUsed && a.adapter3 != nil {
			if localInfo, ok := a.adapter3.queryVideoMemoryInfo(dxgiMemorySegmentLocal); ok {
				vramUsed = localInfo.CurrentUsage
			}
		}

		var sharedUsed uint64
		if r.pdhHasShared[a.luid] {
			sharedUsed = r.pdhSharedBytes[a.luid]
		} else if a.adapter3 != nil {
			if nonLocalInfo, ok := a.adapter3.queryVideoMemoryInfo(dxgiMemorySegmentNonLocal); ok {
				sharedUsed = nonLocalInfo.CurrentUsage
			}
		}

		var (
			engines     [MaxGPUEngines]GPUEngineUsage
			engineCount uint8
		)
		if r.pdhPrimed && r.pdhCounter != 0 {
			vals := r.pdhLUIDEngines[a.luid]
			engines = [MaxGPUEngines]GPUEngineUsage{
				{Kind: GPUEngine3D, UtilPercent: clampGPUPercent(vals[0])},
				{Kind: GPUEngineCompute, UtilPercent: clampGPUPercent(vals[1])},
				{Kind: GPUEngineDecode, UtilPercent: clampGPUPercent(vals[2])},
				{Kind: GPUEngineCopy, UtilPercent: clampGPUPercent(vals[3])},
			}
			engineCount = MaxGPUEngines
		}

		r.resultScratch = append(r.resultScratch, GPUAdapterStatus{
			ID:              a.id,
			Name:            a.name,
			UtilPercent:     utilPct,
			VRAMUsedBytes:   vramUsed,
			VRAMTotalBytes:  vramTotal,
			SharedUsedBytes: sharedUsed,
			CoreCount:       a.coreCount,
			Engines:         engines,
			EngineCount:     engineCount,
			IsDiscrete:      a.isDiscrete,
			Valid:           true,
		})
	}

	// Optimus idle-shutdown hysteresis: once no NVIDIA adapter needs NVML for
	// nvmlIdleShutdownTicks consecutive ticks, shut down NVML so an idle
	// laptop dGPU can return to Runtime D3 deep sleep.
	if anyNVMLNeeded {
		r.nvmlIdleTicks = 0
	} else if r.nvmlInitialized {
		r.nvmlIdleTicks++
		if r.nvmlIdleTicks >= nvmlIdleShutdownTicks {
			r.releaseNVMLLocked()
		}
	}

	return r.resultScratch, nil
}

func (r *windowsGPUReader) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.closed = true
	r.releaseNVMLLocked()
	r.releaseDXGILocked()
	r.releasePDHLocked()
	return nil
}

func (r *windowsGPUReader) ensureAdaptersLocked() error {
	if r.dxgiFactory != nil && r.dxgiFactory.isCurrent() {
		return nil
	}
	r.releaseNVMLLocked()
	r.releaseDXGILocked()
	r.releasePDHLocked()
	r.pdhInitFailed = false
	r.nvmlDLLMissing = false
	r.nvmlRetryCooldown = 0

	if err := procCreateDXGIFactory1.Find(); err != nil {
		return fmt.Errorf("resolve dxgi!CreateDXGIFactory1: %w", err)
	}

	var factory *iDXGIFactory1
	hr, _, _ := syscall.SyscallN(
		procCreateDXGIFactory1.Addr(),
		uintptr(unsafe.Pointer(&iidIDXGIFactory1)),
		uintptr(unsafe.Pointer(&factory)),
	)
	runtime.KeepAlive(&iidIDXGIFactory1)
	if int32(hr) < 0 || factory == nil {
		return fmt.Errorf("CreateDXGIFactory1 failed: HRESULT 0x%08x", uint32(hr))
	}

	r.dxgiFactory = factory
	raw := make([]GPUAdapterStatus, 0, MaxGPUs)
	byID := make(map[string]cachedDXGIAdapter, MaxGPUs)

	for idx := range uint32(dxgiMaxEnumeratedAdapters) {
		adapter1, hrEnum := factory.enumAdapters1(idx)
		if hrEnum == dxgiErrorNotFound {
			if adapter1 != nil {
				adapter1.release()
			}
			break
		}
		if int32(hrEnum) < 0 || adapter1 == nil {
			if adapter1 != nil {
				adapter1.release()
			}
			break
		}

		desc, ok := adapter1.getDesc1()
		if !ok {
			adapter1.release()
			continue
		}

		if isSoftwareDXGIAdapter(desc.Flags, desc.VendorId, desc.DeviceId) {
			adapter1.release()
			continue
		}

		adapter3 := adapter1.queryAdapter3()
		adapter1.release()

		luid := packLUID(desc.AdapterLuid.HighPart, desc.AdapterLuid.LowPart)
		id := formatLUID(luid)
		name := strings.TrimSpace(windows.UTF16ToString(desc.Description[:]))
		if name == "" {
			name = id
		}
		vramTotal := uint64(desc.DedicatedVideoMemory)
		discrete := isDiscreteDXGIAdapter(desc.VendorId, vramTotal)

		if _, dup := byID[id]; dup {
			adapter3.release()
			continue
		}

		byID[id] = cachedDXGIAdapter{
			luid:           luid,
			id:             id,
			name:           name,
			vendorID:       desc.VendorId,
			deviceID:       desc.DeviceId,
			subSysID:       desc.SubSysId,
			vramTotalBytes: vramTotal,
			isDiscrete:     discrete,
			adapter3:       adapter3,
		}
		raw = append(raw, GPUAdapterStatus{
			ID:             id,
			Name:           name,
			VRAMTotalBytes: vramTotal,
			IsDiscrete:     discrete,
			Valid:          true,
		})
	}

	ranked := rankGPUAdapters(raw)
	keep := make(map[string]struct{}, len(ranked))
	r.adapters = r.adapters[:0]
	for _, entry := range ranked {
		keep[entry.ID] = struct{}{}
		r.adapters = append(r.adapters, byID[entry.ID])
	}
	for id, cached := range byID {
		if _, ok := keep[id]; !ok {
			cached.adapter3.release()
		}
	}
	return nil
}

func (r *windowsGPUReader) releaseDXGILocked() {
	for i := range r.adapters {
		r.adapters[i].adapter3.release()
		r.adapters[i].adapter3 = nil
	}
	r.adapters = r.adapters[:0]
	if r.dxgiFactory != nil {
		r.dxgiFactory.release()
		r.dxgiFactory = nil
	}
}

func (r *windowsGPUReader) ensurePDHLocked() bool {
	if r.pdhQuery != 0 && (r.pdhCounter != 0 || r.pdhDedicatedCounter != 0 || r.pdhSharedCounter != 0) {
		return true
	}
	if r.pdhInitFailed {
		return false
	}
	if err := procPdhOpenQueryW.Find(); err != nil {
		r.pdhInitFailed = true
		return false
	}
	if err := procPdhAddEnglishCounterW.Find(); err != nil {
		r.pdhInitFailed = true
		return false
	}
	if err := procPdhCollectQueryData.Find(); err != nil {
		r.pdhInitFailed = true
		return false
	}
	if err := procPdhGetFormattedCounterArrayW.Find(); err != nil {
		r.pdhInitFailed = true
		return false
	}
	if err := procPdhCloseQuery.Find(); err != nil {
		r.pdhInitFailed = true
		return false
	}

	var query uintptr
	st, _, _ := syscall.SyscallN(
		procPdhOpenQueryW.Addr(),
		0,
		0,
		uintptr(unsafe.Pointer(&query)),
	)
	if uint32(st) != pdhErrorSuccess || query == 0 {
		r.pdhInitFailed = true
		return false
	}

	engCounter := addPDHEnglishCounter(query, pdhGPUEngineCounterPath)
	dedCounter := addPDHEnglishCounter(query, pdhGPUAdapterDedicatedPath)
	shrCounter := addPDHEnglishCounter(query, pdhGPUAdapterSharedPath)
	if engCounter == 0 && dedCounter == 0 && shrCounter == 0 {
		_, _, _ = syscall.SyscallN(procPdhCloseQuery.Addr(), query)
		r.pdhInitFailed = true
		return false
	}

	r.pdhQuery = query
	r.pdhCounter = engCounter
	r.pdhDedicatedCounter = dedCounter
	r.pdhSharedCounter = shrCounter
	r.pdhPrimed = false
	return true
}

func addPDHEnglishCounter(query uintptr, path string) uintptr {
	pathUTF16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0
	}
	var counter uintptr
	st, _, _ := syscall.SyscallN(
		procPdhAddEnglishCounterW.Addr(),
		query,
		uintptr(unsafe.Pointer(pathUTF16)),
		0,
		uintptr(unsafe.Pointer(&counter)),
	)
	runtime.KeepAlive(pathUTF16)
	if uint32(st) != pdhErrorSuccess || counter == 0 {
		return 0
	}
	return counter
}

func (r *windowsGPUReader) samplePDHLocked() {
	clear(r.pdhLUIDUtil)
	clear(r.pdhLUIDEngines)
	clear(r.pdhDedicatedBytes)
	clear(r.pdhSharedBytes)
	clear(r.pdhHasDedicated)
	clear(r.pdhHasShared)
	if !r.ensurePDHLocked() {
		return
	}

	st, _, _ := syscall.SyscallN(procPdhCollectQueryData.Addr(), r.pdhQuery)
	if uint32(st) != pdhErrorSuccess {
		return
	}

	// Adapter memory counters are point-in-time values valid on every collect,
	// including the first tick before rate counters have a baseline.
	if r.pdhDedicatedCounter != 0 {
		r.readPDHMemoryCounterLocked(r.pdhDedicatedCounter, r.pdhDedicatedBytes, r.pdhHasDedicated)
	}
	if r.pdhSharedCounter != 0 {
		r.readPDHMemoryCounterLocked(r.pdhSharedCounter, r.pdhSharedBytes, r.pdhHasShared)
	}

	if r.pdhCounter == 0 {
		return
	}
	if !r.pdhPrimed {
		// First PDH collect establishes the rate-counter baseline.
		r.pdhPrimed = true
		return
	}

	itemCount := r.readPDHCounterArrayLocked(r.pdhCounter, pdhFmtDouble)
	if itemCount == 0 || len(r.pdhBuf) == 0 {
		return
	}

	maxItems := uint32((len(r.pdhBuf) * 8) / int(unsafe.Sizeof(pdhFmtCounterValueItemW{})))
	count := min(itemCount, maxItems)
	items := unsafe.Slice((*pdhFmtCounterValueItemW)(unsafe.Pointer(&r.pdhBuf[0])), count)

	clear(r.pdhEngineSum)
	for i := range items {
		item := items[i]
		if item.Name == nil {
			continue
		}
		if item.FmtValue.CStatus != pdhCStatusValidData && item.FmtValue.CStatus != pdhCStatusNewData {
			continue
		}
		val := item.FmtValue.DoubleValue
		if math.IsNaN(val) || math.IsInf(val, 0) || val <= 0 {
			continue
		}
		key, ok := parsePDHGPUEngineKeyUTF16(utf16PtrToSlice(item.Name, r.pdhBuf))
		if !ok {
			continue
		}
		r.pdhEngineSum[key] += val
	}
	runtime.KeepAlive(r.pdhBuf)

	for key, sum := range r.pdhEngineSum {
		pct := clampGPUPercent(float32(sum))
		if cur, exists := r.pdhLUIDUtil[key.luid]; !exists || pct > cur {
			r.pdhLUIDUtil[key.luid] = pct
		}
		if slot, ok := windowsGPUEngineSlot(key.kind); ok {
			engines := r.pdhLUIDEngines[key.luid]
			if pct > engines[slot] {
				engines[slot] = pct
				r.pdhLUIDEngines[key.luid] = engines
			}
		}
	}
}

func (r *windowsGPUReader) readPDHMemoryCounterLocked(
	counter uintptr,
	dst map[uint64]uint64,
	present map[uint64]bool,
) {
	itemCount := r.readPDHCounterArrayLocked(counter, pdhFmtLarge)
	if itemCount == 0 || len(r.pdhBuf) == 0 {
		return
	}

	maxItems := uint32((len(r.pdhBuf) * 8) / int(unsafe.Sizeof(pdhFmtCounterValueItemLargeW{})))
	count := min(itemCount, maxItems)
	items := unsafe.Slice((*pdhFmtCounterValueItemLargeW)(unsafe.Pointer(&r.pdhBuf[0])), count)

	for i := range items {
		item := items[i]
		if item.Name == nil {
			continue
		}
		if item.FmtValue.CStatus != pdhCStatusValidData && item.FmtValue.CStatus != pdhCStatusNewData {
			continue
		}
		luid, ok := parsePDHGPUEngineLUIDUTF16(utf16PtrToSlice(item.Name, r.pdhBuf))
		if !ok {
			continue
		}
		var b uint64
		if item.FmtValue.LargeValue > 0 {
			b = uint64(item.FmtValue.LargeValue)
		}
		present[luid] = true
		if math.MaxUint64-dst[luid] < b {
			dst[luid] = math.MaxUint64
		} else {
			dst[luid] += b
		}
	}
	runtime.KeepAlive(r.pdhBuf)
}

// utf16PtrToSlice returns a zero-allocation []uint16 view of a NUL-terminated
// UTF-16 string residing inside buf (or bounded to pdhMaxInstanceNameChars if
// external), stopping at the first NUL code unit.
func utf16PtrToSlice(p *uint16, buf []uint64) []uint16 {
	if p == nil {
		return nil
	}
	maxChars := pdhMaxInstanceNameChars
	if len(buf) > 0 {
		bufStart := uintptr(unsafe.Pointer(&buf[0]))
		bufEnd := bufStart + uintptr(len(buf))*8
		pAddr := uintptr(unsafe.Pointer(p))
		if pAddr >= bufStart && pAddr < bufEnd {
			rem := int((bufEnd - pAddr) / 2)
			if rem < maxChars {
				maxChars = rem
			}
		}
	}
	if maxChars <= 0 {
		return nil
	}
	raw := unsafe.Slice(p, maxChars)
	for i, ch := range raw {
		if ch == 0 {
			return raw[:i]
		}
	}
	return raw
}

func (r *windowsGPUReader) readPDHCounterArrayLocked(counter uintptr, format uint32) uint32 {
	return readPDHCounterArray(counter, format, &r.pdhBuf)
}

func readPDHCounterArray(counter uintptr, format uint32, pdhBuf *[]uint64) uint32 {
	buf := *pdhBuf
	var bufSize uint32
	var itemCount uint32
	var st uintptr
	if len(buf) > 0 {
		bufSize = uint32(len(buf) * 8)
		st, _, _ = syscall.SyscallN(
			procPdhGetFormattedCounterArrayW.Addr(),
			counter,
			uintptr(format),
			uintptr(unsafe.Pointer(&bufSize)),
			uintptr(unsafe.Pointer(&itemCount)),
			uintptr(unsafe.Pointer(&buf[0])),
		)
	} else {
		st, _, _ = syscall.SyscallN(
			procPdhGetFormattedCounterArrayW.Addr(),
			counter,
			uintptr(format),
			uintptr(unsafe.Pointer(&bufSize)),
			uintptr(unsafe.Pointer(&itemCount)),
			0,
		)
	}

	if uint32(st) == pdhMoreData {
		if bufSize == 0 || bufSize > pdhMaxBufferBytes {
			return 0
		}
		words := (int(bufSize) + 7) / 8
		if cap(buf) >= words {
			buf = buf[:words]
		} else {
			buf = make([]uint64, words)
		}
		*pdhBuf = buf
		bufSize = uint32(len(buf) * 8)
		itemCount = 0
		st, _, _ = syscall.SyscallN(
			procPdhGetFormattedCounterArrayW.Addr(),
			counter,
			uintptr(format),
			uintptr(unsafe.Pointer(&bufSize)),
			uintptr(unsafe.Pointer(&itemCount)),
			uintptr(unsafe.Pointer(&buf[0])),
		)
	}

	if uint32(st) != pdhErrorSuccess {
		return 0
	}
	return itemCount
}

func (r *windowsGPUReader) releasePDHLocked() {
	if r.pdhQuery != 0 {
		if procPdhCloseQuery.Find() == nil {
			_, _, _ = syscall.SyscallN(procPdhCloseQuery.Addr(), r.pdhQuery)
		}
		r.pdhQuery = 0
	}
	r.pdhCounter = 0
	r.pdhDedicatedCounter = 0
	r.pdhSharedCounter = 0
	r.pdhPrimed = false
	r.pdhBuf = nil
	clear(r.pdhLUIDUtil)
	clear(r.pdhLUIDEngines)
	clear(r.pdhDedicatedBytes)
	clear(r.pdhSharedBytes)
	clear(r.pdhHasDedicated)
	clear(r.pdhHasShared)
}

func (r *windowsGPUReader) ensureNVMLLocked() bool {
	if r.nvmlInitialized {
		return true
	}
	if r.nvmlDLLMissing || r.nvmlRetryCooldown > 0 {
		return false
	}

	for _, proc := range []*windows.LazyProc{
		procNVMLInitV2,
		procNVMLShutdown,
		procNVMLDeviceGetCountV2,
		procNVMLDeviceGetHandleByIndexV2,
		procNVMLDeviceGetUtilizationRates,
		procNVMLDeviceGetMemoryInfo,
	} {
		if err := proc.Find(); err != nil {
			r.nvmlDLLMissing = true
			return false
		}
	}

	st, _, _ := syscall.SyscallN(procNVMLInitV2.Addr())
	if uint32(st) != nvmlSuccess {
		r.nvmlRetryCooldown = nvmlRetryCooldownTicks
		return false
	}
	r.nvmlInitialized = true
	r.nvmlIdleTicks = 0

	var count uint32
	st, _, _ = syscall.SyscallN(
		procNVMLDeviceGetCountV2.Addr(),
		uintptr(unsafe.Pointer(&count)),
	)
	if uint32(st) != nvmlSuccess || count == 0 {
		r.releaseNVMLLocked()
		r.nvmlRetryCooldown = nvmlRetryCooldownTicks
		return false
	}
	count = min(count, nvmlMaxDevices)

	hasPCIv3 := procNVMLDeviceGetPciInfoV3.Find() == nil
	hasPCIv2 := procNVMLDeviceGetPciInfoV2.Find() == nil
	hasPCIv1 := procNVMLDeviceGetPciInfo.Find() == nil
	hasName := procNVMLDeviceGetName.Find() == nil

	handles := make([]uintptr, 0, count)
	nvmlDevs := make([]nvmlDeviceIdentity, 0, count)
	for i := range count {
		var handle uintptr
		st, _, _ = syscall.SyscallN(
			procNVMLDeviceGetHandleByIndexV2.Addr(),
			uintptr(i),
			uintptr(unsafe.Pointer(&handle)),
		)
		if uint32(st) != nvmlSuccess || handle == 0 {
			continue
		}

		var pci nvmlPciInfo
		pciOK := false
		if hasPCIv3 {
			st, _, _ = syscall.SyscallN(
				procNVMLDeviceGetPciInfoV3.Addr(),
				handle,
				uintptr(unsafe.Pointer(&pci)),
			)
			runtime.KeepAlive(&pci)
			pciOK = uint32(st) == nvmlSuccess
		}
		if !pciOK && hasPCIv2 {
			pci = nvmlPciInfo{}
			st, _, _ = syscall.SyscallN(
				procNVMLDeviceGetPciInfoV2.Addr(),
				handle,
				uintptr(unsafe.Pointer(&pci)),
			)
			runtime.KeepAlive(&pci)
			pciOK = uint32(st) == nvmlSuccess
		}
		// Legacy nvmlDeviceGetPciInfo (v1) populates Domain/Bus/Device/PCIDeviceID
		// in the same prefix layout as nvmlPciInfo_t (v2/v3) but leaves
		// PCISubSystemID zeroed.
		if !pciOK && hasPCIv1 {
			pci = nvmlPciInfo{}
			st, _, _ = syscall.SyscallN(
				procNVMLDeviceGetPciInfo.Addr(),
				handle,
				uintptr(unsafe.Pointer(&pci)),
			)
			runtime.KeepAlive(&pci)
			pciOK = uint32(st) == nvmlSuccess
		}
		if !pciOK {
			pci = nvmlPciInfo{}
		}

		var name string
		if hasName {
			var nameBuf [nvmlDeviceNameBufLen]byte
			st, _, _ = syscall.SyscallN(
				procNVMLDeviceGetName.Addr(),
				handle,
				uintptr(unsafe.Pointer(&nameBuf[0])),
				uintptr(len(nameBuf)),
			)
			runtime.KeepAlive(&nameBuf)
			if uint32(st) == nvmlSuccess {
				name = cStringFromBytes(nameBuf[:])
			}
		}

		handles = append(handles, handle)
		nvmlDevs = append(nvmlDevs, nvmlDeviceIdentity{
			PCIDeviceID:    pci.PCIDeviceID,
			PCISubSystemID: pci.PCISubSystemID,
			Name:           name,
		})
	}
	if len(handles) == 0 {
		r.releaseNVMLLocked()
		r.nvmlRetryCooldown = nvmlRetryCooldownTicks
		return false
	}

	dxgiIDs := make([]dxgiPCIIdentity, len(r.adapters))
	for i := range r.adapters {
		a := &r.adapters[i]
		dxgiIDs[i] = dxgiPCIIdentity{
			VendorID: a.vendorID,
			DeviceID: a.deviceID,
			SubSysID: a.subSysID,
			Name:     a.name,
		}
	}

	hasNumGpuCores := procNVMLDeviceGetNumGpuCores.Find() == nil
	matched := matchNVMLDevices(dxgiIDs, nvmlDevs)
	for i, nvmlIdx := range matched {
		if nvmlIdx >= 0 && nvmlIdx < len(handles) {
			handle := handles[nvmlIdx]
			r.adapters[i].nvmlHandle = handle
			if hasNumGpuCores && r.adapters[i].coreCount == 0 {
				var cores uint32
				st, _, _ := syscall.SyscallN(
					procNVMLDeviceGetNumGpuCores.Addr(),
					handle,
					uintptr(unsafe.Pointer(&cores)),
				)
				runtime.KeepAlive(&cores)
				if uint32(st) == nvmlSuccess && cores > 0 {
					r.adapters[i].coreCount = cores
				}
			}
		}
	}
	return true
}

func (r *windowsGPUReader) releaseNVMLLocked() {
	for i := range r.adapters {
		r.adapters[i].nvmlHandle = 0
	}
	r.nvmlIdleTicks = 0
	if r.nvmlInitialized {
		if procNVMLShutdown.Find() == nil {
			_, _, _ = syscall.SyscallN(procNVMLShutdown.Addr())
		}
		r.nvmlInitialized = false
	}
}

func isNVMLFatalStatus(st uint32) bool {
	return st == nvmlErrorUninitialized || st == nvmlErrorGPUIsLost || st == nvmlErrorResetRequired
}

func queryNVMLUtilization(handle uintptr) (nvmlUtilization, uint32) {
	var util nvmlUtilization
	st, _, _ := syscall.SyscallN(
		procNVMLDeviceGetUtilizationRates.Addr(),
		handle,
		uintptr(unsafe.Pointer(&util)),
	)
	runtime.KeepAlive(&util)
	return util, uint32(st)
}

func queryNVMLMemory(handle uintptr) (nvmlMemory, uint32) {
	var mem nvmlMemory
	st, _, _ := syscall.SyscallN(
		procNVMLDeviceGetMemoryInfo.Addr(),
		handle,
		uintptr(unsafe.Pointer(&mem)),
	)
	runtime.KeepAlive(&mem)
	return mem, uint32(st)
}

func cStringFromBytes(b []byte) string {
	if idx := bytes.IndexByte(b, 0); idx >= 0 {
		b = b[:idx]
	}
	return strings.TrimSpace(string(b))
}
