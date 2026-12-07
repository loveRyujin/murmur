//go:build windows

package platform

import (
	"testing"
	"unsafe"
)

func TestWindowsGPUABISizesAndOffsets(t *testing.T) {
	t.Parallel()

	if got := unsafe.Sizeof(dxgiLUID{}); got != 8 {
		t.Errorf("sizeof(dxgiLUID) = %d, want 8", got)
	}
	if got := unsafe.Sizeof(dxgiQueryVideoMemoryInfo{}); got != 32 {
		t.Errorf("sizeof(dxgiQueryVideoMemoryInfo) = %d, want 32", got)
	}
	if got := unsafe.Sizeof(pdhFmtCounterValue{}); got != 16 {
		t.Errorf("sizeof(pdhFmtCounterValue) = %d, want 16", got)
	}
	if got := unsafe.Sizeof(pdhFmtCounterValueLarge{}); got != 16 {
		t.Errorf("sizeof(pdhFmtCounterValueLarge) = %d, want 16", got)
	}
	if got := unsafe.Sizeof(nvmlUtilization{}); got != 8 {
		t.Errorf("sizeof(nvmlUtilization) = %d, want 8", got)
	}
	if got := unsafe.Sizeof(nvmlMemory{}); got != 24 {
		t.Errorf("sizeof(nvmlMemory) = %d, want 24", got)
	}
	var pci nvmlPciInfo
	if got := unsafe.Sizeof(pci); got != 68 {
		t.Errorf("sizeof(nvmlPciInfo) = %d, want 68", got)
	}
	if got := unsafe.Offsetof(pci.PCIDeviceID); got != 28 {
		t.Errorf("offsetof(nvmlPciInfo.PCIDeviceID) = %d, want 28", got)
	}
	if got := unsafe.Offsetof(pci.PCISubSystemID); got != 32 {
		t.Errorf("offsetof(nvmlPciInfo.PCISubSystemID) = %d, want 32", got)
	}

	var desc dxgiAdapterDesc1
	if unsafe.Sizeof(uintptr(0)) == 8 {
		if got := unsafe.Sizeof(desc); got != 312 {
			t.Errorf("sizeof(dxgiAdapterDesc1) = %d, want 312 on 64-bit Windows", got)
		}
		if got := unsafe.Offsetof(desc.DedicatedVideoMemory); got != 272 {
			t.Errorf("offsetof(DedicatedVideoMemory) = %d, want 272", got)
		}
		if got := unsafe.Offsetof(desc.AdapterLuid); got != 296 {
			t.Errorf("offsetof(AdapterLuid) = %d, want 296", got)
		}
		if got := unsafe.Offsetof(desc.Flags); got != 304 {
			t.Errorf("offsetof(Flags) = %d, want 304", got)
		}
		if got := unsafe.Sizeof(pdhFmtCounterValueItemW{}); got != 24 {
			t.Errorf("sizeof(pdhFmtCounterValueItemW) = %d, want 24 on 64-bit Windows", got)
		}
		if got := unsafe.Sizeof(pdhFmtCounterValueItemLargeW{}); got != 24 {
			t.Errorf("sizeof(pdhFmtCounterValueItemLargeW) = %d, want 24 on 64-bit Windows", got)
		}
	}

	if iidIDXGIFactory1.Data1 != 0x770aae78 || iidIDXGIFactory1.Data2 != 0xf26f || iidIDXGIFactory1.Data3 != 0x4dba {
		t.Errorf("unexpected IID_IDXGIFactory1: %+v", iidIDXGIFactory1)
	}
	if iidIDXGIAdapter3.Data1 != 0x645967a4 || iidIDXGIAdapter3.Data2 != 0x1392 || iidIDXGIAdapter3.Data3 != 0x4310 {
		t.Errorf("unexpected IID_IDXGIAdapter3: %+v", iidIDXGIAdapter3)
	}
}

func TestWindowsGPUReaderSmoke(t *testing.T) {
	t.Parallel()

	reader := NewGPUReader()
	defer func() {
		if err := reader.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	}()

	setter, ok := reader.(GPUActiveSetter)
	if !ok {
		t.Fatal("Windows GPUReader does not implement GPUActiveSetter")
	}

	setter.SetActive(true)
	for tick := range 2 {
		adapters, err := reader.Sample(t.Context())
		if err != nil {
			t.Fatalf("Sample(tick %d) error = %v", tick, err)
		}
		for _, a := range adapters {
			if !a.Valid {
				t.Errorf("tick %d: adapter %+v has Valid=false", tick, a)
			}
			if a.ID == "" || a.Name == "" {
				t.Errorf("tick %d: adapter %+v has empty ID or Name", tick, a)
			}
			if a.UtilPercent < 0 || a.UtilPercent > 100 {
				t.Errorf("tick %d: adapter %q UtilPercent = %v out of [0, 100]", tick, a.Name, a.UtilPercent)
			}
		}
	}

	setter.SetActive(false)
	if _, err := reader.Sample(t.Context()); err != nil {
		t.Fatalf("Sample(inactive) error = %v", err)
	}
}
