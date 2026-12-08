package platform

import (
	"context"
	"math"
	"testing"
	"unicode/utf16"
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
		luidOnly, ok := parsePDHGPUEngineLUID(sample)
		if !ok || luidOnly != 0x12345 {
			t.Fatal("unexpected LUID parse failure")
		}
		key, ok := parsePDHGPUEngineKey(sample)
		if !ok || key.luid != 0x12345 || !key.hasNode || key.phys != 0 || key.eng != 0 || key.engType != "" || key.kind != GPUEngine3D {
			t.Fatal("unexpected key parse failure")
		}
		if kind := classifyPDHEngineType("VideoDecode_0"); kind != GPUEngineDecode {
			t.Fatal("unexpected engine kind classification")
		}
		pid, pLUID, ok := parsePDHGPUProcessInstance("pid_1234_luid_0x00000000_0x00012345_phys_0")
		if !ok || pid != 1234 || pLUID != 0x12345 {
			t.Fatal("unexpected process instance parse failure")
		}
		parsedLUID, ok := parseLUIDString("0x0000000000012345")
		if !ok || parsedLUID != 0x12345 {
			t.Fatal("unexpected LUID string parse failure")
		}
	})
	if allocs != 0 {
		t.Fatalf("PDH GPU engine parsers allocs = %v, want 0", allocs)
	}
}

func TestParsePDHGPUEngineKey(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		instance string
		want     pdhEngineKey
		wantOK   bool
	}{
		{
			name:     "physical engine node drops engType",
			instance: "pid_1234_luid_0x00000000_0x00012345_phys_0_eng_2_engtype_Copy",
			want:     pdhEngineKey{luid: 0x12345, phys: 0, eng: 2, hasNode: true, kind: GPUEngineCopy},
			wantOK:   true,
		},
		{
			name:     "multi-digit phys and eng indices",
			instance: "pid_7_luid_0x00000001_0x0000abcd_phys_1_eng_12_engtype_Compute_0",
			want:     pdhEngineKey{luid: 0x000000010000abcd, phys: 1, eng: 12, hasNode: true, kind: GPUEngineCompute},
			wantOK:   true,
		},
		{
			name:     "fallback to engType when phys/eng absent",
			instance: "pid_99_luid_0x00000000_0x0000beef_engtype_3D",
			want:     pdhEngineKey{luid: 0xbeef, hasNode: false, engType: "3D", kind: GPUEngine3D},
			wantOK:   true,
		},
		{
			name:     "fallback to engType when only phys present",
			instance: "pid_99_luid_0x00000000_0x0000beef_phys_0_engtype_Copy",
			want:     pdhEngineKey{luid: 0xbeef, hasNode: false, engType: "Copy", kind: GPUEngineCopy},
			wantOK:   true,
		},
		{
			name:     "malformed non-numeric eng falls back",
			instance: "pid_99_luid_0x00000000_0x0000beef_phys_0_eng_abc_engtype_3D",
			want:     pdhEngineKey{luid: 0xbeef, hasNode: false, engType: "3D", kind: GPUEngine3D},
			wantOK:   true,
		},
		{
			name:     "invalid LUID rejected",
			instance: "pid_99_phys_0_eng_0_engtype_3D",
			wantOK:   false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := parsePDHGPUEngineKey(tc.instance)
			if ok != tc.wantOK || got != tc.want {
				t.Fatalf("parsePDHGPUEngineKey(%q) = (%+v, %v), want (%+v, %v)",
					tc.instance, got, ok, tc.want, tc.wantOK)
			}
			u16 := utf16.Encode([]rune(tc.instance))
			gotU16, okU16 := parsePDHGPUEngineKeyUTF16(u16)
			if okU16 != tc.wantOK || gotU16 != tc.want {
				t.Fatalf("parsePDHGPUEngineKeyUTF16(%q) = (%+v, %v), want (%+v, %v)",
					tc.instance, gotU16, okU16, tc.want, tc.wantOK)
			}
			gotLUID, okLUID := parsePDHGPUEngineLUIDUTF16(u16)
			if okLUID != tc.wantOK || (tc.wantOK && gotLUID != tc.want.luid) {
				t.Fatalf("parsePDHGPUEngineLUIDUTF16(%q) = (0x%016x, %v), want (0x%016x, %v)",
					tc.instance, gotLUID, okLUID, tc.want.luid, tc.wantOK)
			}
		})
	}
}

func TestParsePDHGPUEngineKeyUTF16_ZeroAlloc(t *testing.T) {
	// Intentionally non-parallel: testing.AllocsPerRun requires exclusive execution.
	u16Node := utf16.Encode([]rune("pid_1234_luid_0x00000000_0x00012345_phys_0_eng_2_engtype_Copy"))
	u16Mem := utf16.Encode([]rune("luid_0x00000000_0x00012345_phys_0"))
	u16Fallback := utf16.Encode([]rune("pid_99_luid_0x00000000_0x0000beef_engtype_3D"))
	u16Proc := utf16.Encode([]rune("pid_4321_luid_0x00000000_0x00012345_phys_0"))
	u16Eng := utf16.Encode([]rune("VideoProcessing_0"))

	allocs := testing.AllocsPerRun(1000, func() {
		key, ok := parsePDHGPUEngineKeyUTF16(u16Node)
		if !ok || !key.hasNode || key.luid != 0x12345 || key.phys != 0 || key.eng != 2 || key.engType != "" || key.kind != GPUEngineCopy {
			t.Fatal("unexpected UTF-16 key parse failure")
		}
		luid, ok := parsePDHGPUEngineLUIDUTF16(u16Mem)
		if !ok || luid != 0x12345 {
			t.Fatal("unexpected UTF-16 LUID parse failure")
		}
		fb, ok := parsePDHGPUEngineKeyUTF16(u16Fallback)
		if !ok || fb.hasNode || fb.luid != 0xbeef || fb.engType != "3D" || fb.kind != GPUEngine3D {
			t.Fatal("unexpected UTF-16 fallback parse failure")
		}
		pid, pLUID, ok := parsePDHGPUProcessInstanceUTF16(u16Proc)
		if !ok || pid != 4321 || pLUID != 0x12345 {
			t.Fatal("unexpected UTF-16 process instance parse failure")
		}
		if kind := classifyPDHEngineTypeUTF16(u16Eng); kind != GPUEngineDecode {
			t.Fatal("unexpected UTF-16 engine kind classification")
		}
	})
	if allocs != 0 {
		t.Fatalf("UTF-16 PDH parsers allocs = %v, want 0", allocs)
	}
}

func TestClassifyPDHEngineType(t *testing.T) {
	t.Parallel()

	tests := []struct {
		engType string
		want    GPUEngineKind
	}{
		{"3D", GPUEngine3D},
		{"3d", GPUEngine3D},
		{"3D_0", GPUEngine3D},
		{"HighPriority3D", GPUEngine3D},
		{"Graphics_1", GPUEngine3D},
		{"Compute", GPUEngineCompute},
		{"Compute_0", GPUEngineCompute},
		{"CUDA", GPUEngineCompute},
		{"Cuda_1", GPUEngineCompute},
		{"VideoDecode", GPUEngineDecode},
		{"VideoDecode_0", GPUEngineDecode},
		{"VideoEncode", GPUEngineDecode},
		{"VideoCodec_1", GPUEngineDecode},
		{"VideoProcessing", GPUEngineDecode},
		{"Copy", GPUEngineCopy},
		{"Copy_2", GPUEngineCopy},
		{"GDI Render", GPUEngineUnknown},
		{"LegacyOverlay", GPUEngineUnknown},
		{"", GPUEngineUnknown},
	}

	for _, tc := range tests {
		if got := classifyPDHEngineType(tc.engType); got != tc.want {
			t.Errorf("classifyPDHEngineType(%q) = %v, want %v", tc.engType, got, tc.want)
		}
		u16 := utf16.Encode([]rune(tc.engType))
		if got := classifyPDHEngineTypeUTF16(u16); got != tc.want {
			t.Errorf("classifyPDHEngineTypeUTF16(%q) = %v, want %v", tc.engType, got, tc.want)
		}
	}
}

func TestParsePDHGPUProcessInstance(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		instance string
		wantPID  uint32
		wantLUID uint64
		wantOK   bool
	}{
		{
			name:     "standard phys_0 instance",
			instance: "pid_1234_luid_0x00000000_0x00012345_phys_0",
			wantPID:  1234,
			wantLUID: 0x0000000000012345,
			wantOK:   true,
		},
		{
			name:     "multi-part with extra segments",
			instance: "pid_99999_extra_luid_0X00000001_0XABCDEF09_phys_0_part_1",
			wantPID:  99999,
			wantLUID: 0x00000001abcdef09,
			wantOK:   true,
		},
		{
			name:     "zero pid rejected",
			instance: "pid_0_luid_0x00000000_0x00012345_phys_0",
			wantOK:   false,
		},
		{
			name:     "missing pid prefix rejected",
			instance: "luid_0x00000000_0x00012345_phys_0",
			wantOK:   false,
		},
		{
			name:     "non-numeric pid rejected",
			instance: "pid_abc_luid_0x00000000_0x00012345_phys_0",
			wantOK:   false,
		},
		{
			name:     "missing luid rejected",
			instance: "pid_1234_phys_0",
			wantOK:   false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gotPID, gotLUID, gotOK := parsePDHGPUProcessInstance(tc.instance)
			if gotOK != tc.wantOK || gotPID != tc.wantPID || gotLUID != tc.wantLUID {
				t.Fatalf("parsePDHGPUProcessInstance(%q) = (%d, 0x%016x, %v), want (%d, 0x%016x, %v)",
					tc.instance, gotPID, gotLUID, gotOK, tc.wantPID, tc.wantLUID, tc.wantOK)
			}
			u16 := utf16.Encode([]rune(tc.instance))
			gotPID2, gotLUID2, gotOK2 := parsePDHGPUProcessInstanceUTF16(u16)
			if gotOK2 != tc.wantOK || gotPID2 != tc.wantPID || gotLUID2 != tc.wantLUID {
				t.Fatalf("parsePDHGPUProcessInstanceUTF16(%q) = (%d, 0x%016x, %v), want (%d, 0x%016x, %v)",
					tc.instance, gotPID2, gotLUID2, gotOK2, tc.wantPID, tc.wantLUID, tc.wantOK)
			}
		})
	}
}

func TestParseLUIDString(t *testing.T) {
	t.Parallel()

	luid := packLUID(1, 0x00012345)
	formatted := formatLUID(luid)
	got, ok := parseLUIDString(formatted)
	if !ok || got != luid {
		t.Fatalf("parseLUIDString(%q) = (0x%016x, %v), want (0x%016x, true)", formatted, got, ok, luid)
	}
	for _, bad := range []string{"", "0x", "12345", "0x1234567890abcdef0", "0xZZZZ"} {
		if v, ok := parseLUIDString(bad); ok || v != 0 {
			t.Errorf("parseLUIDString(%q) = (0x%x, %v), want (0, false)", bad, v, ok)
		}
	}
}

func TestAggregatePDHGPUEngineSamples(t *testing.T) {
	t.Parallel()

	const (
		luidDiscrete   = uint64(0x0000000000012345)
		luidIntegrated = uint64(0x000000000000beef)
		luidCopyQueues = uint64(0x000000000000c0de)
	)
	samples := []pdhGPUEngineSample{
		// Two processes using 3D engine (same physical node eng_0) on discrete GPU -> summed = 62.5%
		{InstanceName: "pid_100_luid_0x00000000_0x00012345_phys_0_eng_0_engtype_3D", Value: 40.0},
		{InstanceName: "pid_200_luid_0x00000000_0x00012345_phys_0_eng_0_engtype_3D", Value: 22.5},
		// VideoDecode engine on same discrete GPU -> 18.0% (max across engines stays 62.5%)
		{InstanceName: "pid_300_luid_0x00000000_0x00012345_phys_0_eng_3_engtype_VideoDecode", Value: 18.0},
		// Separate physical Copy queues sharing engtype_Copy MUST NOT sum together -> max = 35% (NOT 70%)
		{InstanceName: "pid_600_luid_0x00000000_0x0000c0de_phys_0_eng_1_engtype_Copy", Value: 35.0},
		{InstanceName: "pid_601_luid_0x00000000_0x0000c0de_phys_0_eng_2_engtype_Copy", Value: 35.0},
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
	luidEngines := make(map[uint64][MaxGPUEngines]float32)
	aggregatePDHGPUEngineSamples(samples, engineTotals, luidMax, luidEngines)

	if got := luidMax[luidDiscrete]; got != 62.5 {
		t.Errorf("discrete LUID util = %v, want 62.5", got)
	}
	if got := luidEngines[luidDiscrete]; got != [MaxGPUEngines]float32{62.5, 0, 18.0, 0} {
		t.Errorf("discrete LUID engines = %v, want [62.5 0 18 0]", got)
	}
	if got := luidMax[luidCopyQueues]; got != 35 {
		t.Errorf("separate Copy queues util = %v, want 35 (must not sum eng_1 + eng_2)", got)
	}
	if got := luidEngines[luidCopyQueues]; got != [MaxGPUEngines]float32{0, 0, 0, 35} {
		t.Errorf("separate Copy queues engines = %v, want [0 0 0 35]", got)
	}
	if got := luidMax[luidIntegrated]; got != 100 {
		t.Errorf("integrated LUID util = %v, want 100 (clamped)", got)
	}
	if got := luidEngines[luidIntegrated]; got != [MaxGPUEngines]float32{0, 100, 0, 0} {
		t.Errorf("integrated LUID engines = %v, want [0 100 0 0]", got)
	}
	if len(luidMax) != 3 {
		t.Errorf("len(luidMax) = %d, want 3", len(luidMax))
	}
}

func TestAggregatePDHGPUAdapterMemory(t *testing.T) {
	t.Parallel()

	const (
		luidDiscrete   = uint64(0x0000000000012345)
		luidIntegrated = uint64(0x000000000000beef)
	)
	samples := []pdhGPUMemorySample{
		// Multi-phys adapter sums across phys_0 and phys_1.
		{InstanceName: "luid_0x00000000_0x00012345_phys_0", Bytes: 2 << 30},
		{InstanceName: "luid_0x00000000_0x00012345_phys_1", Bytes: 512 << 20},
		// Valid 0-byte reading must still record presence.
		{InstanceName: "luid_0x00000000_0x0000beef_phys_0", Bytes: 0},
		// Malformed instance ignored.
		{InstanceName: "invalid_instance", Bytes: 9999},
	}

	dst := map[uint64]uint64{0xdead: 123}
	present := map[uint64]bool{0xdead: true}
	aggregatePDHGPUAdapterMemory(samples, dst, present)

	if !present[luidDiscrete] || dst[luidDiscrete] != (2<<30)+(512<<20) {
		t.Errorf("discrete memory = (%d, present=%v), want (%d, true)",
			dst[luidDiscrete], present[luidDiscrete], uint64((2<<30)+(512<<20)))
	}
	if !present[luidIntegrated] || dst[luidIntegrated] != 0 {
		t.Errorf("integrated memory = (%d, present=%v), want (0, true)",
			dst[luidIntegrated], present[luidIntegrated])
	}
	if present[0xdead] {
		t.Error("stale LUID entry was not cleared")
	}
	if len(present) != 2 {
		t.Errorf("len(present) = %d, want 2", len(present))
	}
}

func TestAggregatePDHGPUAdapterMemory_ZeroAlloc(t *testing.T) {
	// Intentionally non-parallel: testing.AllocsPerRun requires exclusive execution.
	samples := []pdhGPUMemorySample{
		{InstanceName: "luid_0x00000000_0x00012345_phys_0", Bytes: 2 << 30},
		{InstanceName: "luid_0x00000000_0x00012345_phys_1", Bytes: 512 << 20},
		{InstanceName: "luid_0x00000000_0x0000beef_phys_0", Bytes: 0},
	}
	dst := make(map[uint64]uint64, MaxGPUs)
	present := make(map[uint64]bool, MaxGPUs)
	aggregatePDHGPUAdapterMemory(samples, dst, present)

	allocs := testing.AllocsPerRun(1000, func() {
		aggregatePDHGPUAdapterMemory(samples, dst, present)
	})
	if allocs != 0 {
		t.Fatalf("aggregatePDHGPUAdapterMemory allocs = %v, want 0", allocs)
	}
}

func TestMatchNVMLDevices(t *testing.T) {
	t.Parallel()

	t.Run("single NVIDIA adapter with integrated GPU pairs directly", func(t *testing.T) {
		t.Parallel()
		dxgi := []dxgiPCIIdentity{
			{VendorID: 0x8086, DeviceID: 0x4680, Name: "Intel UHD Graphics 770"},
			{VendorID: pciVendorNVIDIA, DeviceID: 0x2684, SubSysID: 0x12345678, Name: "NVIDIA GeForce RTX 4090"},
		}
		nvmlDevs := []nvmlDeviceIdentity{
			// Even with zeroed PCI/Name, 1 NVIDIA + 1 NVML pairs directly.
			{PCIDeviceID: 0, PCISubSystemID: 0, Name: ""},
		}
		got := matchNVMLDevices(dxgi, nvmlDevs)
		if len(got) != 2 || got[0] != -1 || got[1] != 0 {
			t.Fatalf("matchNVMLDevices = %v, want [-1 0]", got)
		}
	})

	t.Run("twin GPUs disambiguated by SubSysID in Pass 1", func(t *testing.T) {
		t.Parallel()
		dxgi := []dxgiPCIIdentity{
			{VendorID: pciVendorNVIDIA, DeviceID: 0x2684, SubSysID: 0xAAA10DE, Name: "NVIDIA GeForce RTX 4090"},
			{VendorID: pciVendorNVIDIA, DeviceID: 0x2684, SubSysID: 0xBBB10DE, Name: "NVIDIA GeForce RTX 4090"},
		}
		nvmlDevs := []nvmlDeviceIdentity{
			{PCIDeviceID: (0x2684 << 16) | pciVendorNVIDIA, PCISubSystemID: 0xBBB10DE, Name: "NVIDIA GeForce RTX 4090"},
			{PCIDeviceID: (0x2684 << 16) | pciVendorNVIDIA, PCISubSystemID: 0xAAA10DE, Name: "NVIDIA GeForce RTX 4090"},
		}
		got := matchNVMLDevices(dxgi, nvmlDevs)
		if len(got) != 2 || got[0] != 1 || got[1] != 0 {
			t.Fatalf("twin SubSysID match = %v, want [1 0]", got)
		}
	})

	t.Run("mixed vendors with Pass 2 PCI DeviceID, Pass 3 Name, and unmatched stays -1", func(t *testing.T) {
		t.Parallel()
		dxgi := []dxgiPCIIdentity{
			{VendorID: 0x1002, DeviceID: 0x73DF, Name: "AMD Radeon RX 6700 XT"},
			{VendorID: pciVendorNVIDIA, DeviceID: 0x2786, SubSysID: 0x1111, Name: "NVIDIA GeForce RTX 4070"},
			{VendorID: pciVendorNVIDIA, DeviceID: 0x2684, SubSysID: 0x2222, Name: "NVIDIA GeForce RTX 4090"},
			{VendorID: pciVendorNVIDIA, DeviceID: 0x2803, SubSysID: 0x3333, Name: "NVIDIA GeForce RTX 4060 Ti"},
		}
		nvmlDevs := []nvmlDeviceIdentity{
			// Only Name matches (Pass 3) for RTX 4090 (different casing + spaces).
			{PCIDeviceID: 0, PCISubSystemID: 0, Name: "  nvidia geforce rtx 4090  "},
			// Unmatched TCC/vGPU board: must NOT be blindly guessed for RTX 4060 Ti.
			{PCIDeviceID: 0, PCISubSystemID: 0, Name: "Unknown NVIDIA Board"},
			// Pass 2 match by PCIDeviceID (different SubSysID) for RTX 4070.
			{PCIDeviceID: (0x2786 << 16) | pciVendorNVIDIA, PCISubSystemID: 0x9999, Name: "RTX 4070"},
		}
		got := matchNVMLDevices(dxgi, nvmlDevs)
		want := []int{-1, 2, 0, -1}
		if len(got) != len(want) {
			t.Fatalf("len(match) = %d, want %d", len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("mixed match = %v, want %v", got, want)
			}
		}
	})

	t.Run("non-NVIDIA only returns all -1", func(t *testing.T) {
		t.Parallel()
		dxgi := []dxgiPCIIdentity{
			{VendorID: 0x8086, DeviceID: 0x4680, Name: "Intel UHD"},
			{VendorID: 0x1002, DeviceID: 0x73DF, Name: "AMD Radeon"},
		}
		nvmlDevs := []nvmlDeviceIdentity{
			{PCIDeviceID: (0x2684 << 16) | pciVendorNVIDIA, Name: "RTX 4090"},
		}
		got := matchNVMLDevices(dxgi, nvmlDevs)
		if len(got) != 2 || got[0] != -1 || got[1] != -1 {
			t.Fatalf("non-NVIDIA match = %v, want [-1 -1]", got)
		}
	})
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
