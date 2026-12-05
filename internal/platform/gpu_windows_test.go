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
	}

	if iidIDXGIFactory1.Data1 != 0x770aae78 || iidIDXGIFactory1.Data2 != 0xf26f || iidIDXGIFactory1.Data3 != 0x4dba {
		t.Errorf("unexpected IID_IDXGIFactory1: %+v", iidIDXGIFactory1)
	}
	if iidIDXGIAdapter3.Data1 != 0x645967a4 || iidIDXGIAdapter3.Data2 != 0x1392 || iidIDXGIAdapter3.Data3 != 0x4310 {
		t.Errorf("unexpected IID_IDXGIAdapter3: %+v", iidIDXGIAdapter3)
	}
}
