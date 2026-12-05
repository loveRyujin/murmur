package platform

import (
	"context"
	"math"
	"testing"
)

func TestParsePDHGPUEngineLUID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		instance    string
		wantLUID    uint64
		wantEngType string
		wantOK      bool
	}{
		{
			name:        "3D engine lowercase",
			instance:    "pid_1234_luid_0x00000000_0x00012345_phys_0_eng_0_engtype_3D",
			wantLUID:    0x0000000000012345,
			wantEngType: "3D",
			wantOK:      true,
		},
		{
			name:        "Compute engine uppercase hex",
			instance:    "pid_9876_luid_0X00000001_0XABCDEF09_phys_0_eng_2_engtype_Compute_0",
			wantLUID:    0x00000001abcdef09,
			wantEngType: "Compute_0",
			wantOK:      true,
		},
		{
			name:        "Copy engine mixed case",
			instance:    "pid_42_luid_0x0000abcd_0x0000EF12_phys_0_eng_1_engtype_Copy",
			wantLUID:    0x0000abcd0000ef12,
			wantEngType: "Copy",
			wantOK:      true,
		},
		{
			name:        "VideoDecode engine",
			instance:    "pid_777_luid_0x00000000_0x0000f00d_phys_0_eng_4_engtype_VideoDecode",
			wantLUID:    0x000000000000f00d,
			wantEngType: "VideoDecode",
			wantOK:      true,
		},
		{
			name:        "luid at start without engtype",
			instance:    "luid_0x0_0x1",
			wantLUID:    0x0000000000000001,
			wantEngType: "",
			wantOK:      true,
		},
		{
			name:        "malformed trailing garbage on low part",
			instance:    "pid_1_luid_0x00000000_0x00012345xyz_phys_0",
			wantLUID:    0,
			wantEngType: "",
			wantOK:      false,
		},
		{
			name:        "missing 0x prefix",
			instance:    "pid_1_luid_00000000_00012345_phys_0",
			wantLUID:    0,
			wantEngType: "",
			wantOK:      false,
		},
		{
			name:        "overflow >8 hex digits",
			instance:    "pid_1_luid_0x100000000_0x00012345_phys_0",
			wantLUID:    0,
			wantEngType: "",
			wantOK:      false,
		},
		{
			name:        "non-boundary substring rejected",
			instance:    "pid_1_xluid_0x00000000_0x00012345_phys_0",
			wantLUID:    0,
			wantEngType: "",
			wantOK:      false,
		},
		{
			name:        "empty instance",
			instance:    "",
			wantLUID:    0,
			wantEngType: "",
			wantOK:      false,
		},
		{
			name:        "missing low part",
			instance:    "pid_1_luid_0x00000000",
			wantLUID:    0,
			wantEngType: "",
			wantOK:      false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gotLUID, gotOK := parsePDHGPUEngineLUID(tc.instance)
			if gotOK != tc.wantOK || gotLUID != tc.wantLUID {
				t.Fatalf("parsePDHGPUEngineLUID(%q) = (0x%016x, %v), want (0x%016x, %v)",
					tc.instance, gotLUID, gotOK, tc.wantLUID, tc.wantOK)
			}
			gotLUID2, gotEng, gotOK2 := parsePDHGPUEngineInstance(tc.instance)
			if gotOK2 != tc.wantOK || gotLUID2 != tc.wantLUID || gotEng != tc.wantEngType {
				t.Fatalf("parsePDHGPUEngineInstance(%q) = (0x%016x, %q, %v), want (0x%016x, %q, %v)",
					tc.instance, gotLUID2, gotEng, gotOK2, tc.wantLUID, tc.wantEngType, tc.wantOK)
			}
		})
	}
}

func TestParsePDHGPUEngineLUID_ZeroAlloc(t *testing.T) {
	const sample = "pid_1234_luid_0x00000000_0x00012345_phys_0_eng_0_engtype_3D"
	allocs := testing.AllocsPerRun(1000, func() {
		luid, eng, ok := parsePDHGPUEngineInstance(sample)
		if !ok || luid != 0x12345 || eng != "3D" {
			t.Fatal("unexpected parse failure")
		}
	})
	if allocs != 0 {
		t.Fatalf("parsePDHGPUEngineInstance allocs = %v, want 0", allocs)
	}
}

func TestAggregatePDHGPUEngineSamples(t *testing.T) {
	t.Parallel()

	const (
		luidDiscrete   = uint64(0x0000000000012345)
		luidIntegrated = uint64(0x000000000000beef)
	)
	samples := []pdhGPUEngineSample{
		// Two processes using 3D engine on discrete GPU -> summed = 62.5%
		{InstanceName: "pid_100_luid_0x00000000_0x00012345_phys_0_eng_0_engtype_3D", Value: 40.0},
		{InstanceName: "pid_200_luid_0x00000000_0x00012345_phys_0_eng_0_engtype_3D", Value: 22.5},
		// VideoDecode engine on same discrete GPU -> 18.0% (max across engines stays 62.5%)
		{InstanceName: "pid_300_luid_0x00000000_0x00012345_phys_0_eng_3_engtype_VideoDecode", Value: 18.0},
		// Compute engine exceeding 100% across PIDs -> clamped to 100%
		{InstanceName: "pid_400_luid_0x00000000_0x0000beef_phys_0_eng_1_engtype_Compute", Value: 75.0},
		{InstanceName: "pid_401_luid_0x00000000_0x0000beef_phys_0_eng_1_engtype_Compute", Value: 55.0},
		// Invalid values ignored cleanly.
		{InstanceName: "pid_500_luid_0x00000000_0x00012345_phys_0_eng_0_engtype_Copy", Value: math.NaN()},
		{InstanceName: "pid_501_luid_0x00000000_0x00012345_phys_0_eng_0_engtype_Copy", Value: -5.0},
		{InstanceName: "malformed_instance", Value: 99.0},
	}

	engineTotals := make(map[pdhEngineKey]float64)
	luidMax := make(map[uint64]float32)
	aggregatePDHGPUEngineSamples(samples, engineTotals, luidMax)

	if got := luidMax[luidDiscrete]; got != 62.5 {
		t.Errorf("discrete LUID util = %v, want 62.5", got)
	}
	if got := luidMax[luidIntegrated]; got != 100 {
		t.Errorf("integrated LUID util = %v, want 100 (clamped)", got)
	}
	if len(luidMax) != 2 {
		t.Errorf("len(luidMax) = %d, want 2", len(luidMax))
	}
}

func TestDXGIAdapterHeuristicsAndRanking(t *testing.T) {
	t.Parallel()

	if !isSoftwareDXGIAdapter(dxgiAdapterFlagSoftware, 0x10DE, 0x1234) {
		t.Error("DXGI_ADAPTER_FLAG_SOFTWARE should be treated as software")
	}
	if !isSoftwareDXGIAdapter(0, pciVendorMicrosoft, pciDeviceBasicRend) {
		t.Error("Microsoft Basic Render Driver should be treated as software")
	}
	if isSoftwareDXGIAdapter(0, pciVendorNVIDIA, 0x2786) {
		t.Error("NVIDIA hardware adapter should not be treated as software")
	}

	if !isDiscreteDXGIAdapter(pciVendorNVIDIA, 256<<20) {
		t.Error("NVIDIA adapter should classify as discrete")
	}
	if !isDiscreteDXGIAdapter(0x1002, 8<<30) {
		t.Error("AMD adapter with 8 GiB VRAM should classify as discrete")
	}
	if isDiscreteDXGIAdapter(0x8086, 128<<20) {
		t.Error("Intel iGPU with 128 MiB dedicated VRAM should classify as integrated")
	}
	if !isDiscreteDXGIAdapter(0x8086, 8<<30) {
		t.Error("Intel Arc with 8 GiB dedicated VRAM should classify as discrete")
	}

	luid := packLUID(1, 0x00012345)
	if got := formatLUID(luid); got != "0x0000000100012345" {
		t.Fatalf("formatLUID = %q, want 0x0000000100012345", got)
	}

	ranked := rankGPUAdapters([]GPUAdapterStatus{
		{ID: "igpu", Name: "Intel UHD Graphics", VRAMTotalBytes: 128 << 20, IsDiscrete: false, Valid: true},
		{ID: "invalid", Name: "Ignored", Valid: false},
		{ID: "dgpu-small", Name: "AMD Radeon RX 6600", VRAMTotalBytes: 8 << 30, IsDiscrete: true, Valid: true, UtilPercent: 120},
		{ID: "dgpu-big", Name: "NVIDIA GeForce RTX 4090", VRAMTotalBytes: 24 << 30, IsDiscrete: true, Valid: true, UtilPercent: -5},
		{ID: "dgpu-mid", Name: "NVIDIA GeForce RTX 4070", VRAMTotalBytes: 12 << 30, IsDiscrete: true, Valid: true},
		{ID: "extra", Name: "Extra GPU", VRAMTotalBytes: 4 << 30, IsDiscrete: true, Valid: true},
	})
	if len(ranked) != MaxGPUs {
		t.Fatalf("len(ranked) = %d, want %d", len(ranked), MaxGPUs)
	}
	wantOrder := []string{"dgpu-big", "dgpu-mid", "dgpu-small", "extra"}
	for i, wantID := range wantOrder {
		if ranked[i].ID != wantID {
			t.Errorf("ranked[%d].ID = %q, want %q", i, ranked[i].ID, wantID)
		}
	}
	if ranked[0].UtilPercent != 0 {
		t.Errorf("negative UtilPercent = %v, want clamped 0", ranked[0].UtilPercent)
	}
	if ranked[2].UtilPercent != 100 {
		t.Errorf("overflow UtilPercent = %v, want clamped 100", ranked[2].UtilPercent)
	}
}

func TestNewGPUReader_CanceledContext(t *testing.T) {
	t.Parallel()

	reader := NewGPUReader()
	defer func() {
		if err := reader.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	}()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := reader.Sample(ctx); err == nil {
		t.Fatal("Sample(canceled ctx) succeeded, want context.Canceled")
	}
}
