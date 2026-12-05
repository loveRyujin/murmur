package collector_test

import (
	"math"
	"net/netip"
	"slices"
	"testing"
	"time"

	"murmur/internal/collector"
)

func TestCPUMetrics_CoresAndSetCores(t *testing.T) {
	t.Parallel()

	t.Run("zero value has empty cores", func(t *testing.T) {
		t.Parallel()
		var cpu collector.CPUMetrics
		if got := cpu.Cores(); len(got) != 0 {
			t.Fatalf("Cores() len = %d, want 0", len(got))
		}
		if cpu.LogicalCoreCount != 0 {
			t.Fatalf("LogicalCoreCount = %d, want 0", cpu.LogicalCoreCount)
		}
	})

	t.Run("clamps values and clears stale trailing cores on shrink", func(t *testing.T) {
		t.Parallel()
		var cpu collector.CPUMetrics
		cpu.SetCores([]float32{-5.0, 25.5, 140.0, float32(math.NaN())})

		want := []float32{0, 25.5, 100, 0}
		if got := cpu.Cores(); !slices.Equal(got, want) {
			t.Fatalf("Cores() = %v, want %v", got, want)
		}
		if cpu.LogicalCoreCount != 4 {
			t.Fatalf("LogicalCoreCount = %d, want 4", cpu.LogicalCoreCount)
		}

		cpu.SetCores([]float32{42.0, 84.0})
		wantShrunk := []float32{42.0, 84.0}
		if got := cpu.Cores(); !slices.Equal(got, wantShrunk) {
			t.Fatalf("Cores() after shrink = %v, want %v", got, wantShrunk)
		}
		if cpu.LogicalCoreCount != 2 {
			t.Fatalf("LogicalCoreCount after shrink = %d, want 2", cpu.LogicalCoreCount)
		}
		if cpu.PerCore[2] != 0 || cpu.PerCore[3] != 0 {
			t.Fatalf("stale slots not cleared: [%v, %v]", cpu.PerCore[2], cpu.PerCore[3])
		}
	})

	t.Run("caps PerCore at MaxLogicalCores while preserving LogicalCoreCount", func(t *testing.T) {
		t.Parallel()
		const hostThreads = collector.MaxLogicalCores + 64 // e.g. 192-thread workstation
		oversized := make([]float32, hostThreads)
		for i := range oversized {
			oversized[i] = float32(i % 100)
		}

		var cpu collector.CPUMetrics
		cpu.SetCores(oversized)
		if int(cpu.CoreCount) != collector.MaxLogicalCores {
			t.Fatalf("CoreCount = %d, want %d", cpu.CoreCount, collector.MaxLogicalCores)
		}
		if int(cpu.LogicalCoreCount) != hostThreads {
			t.Fatalf("LogicalCoreCount = %d, want %d", cpu.LogicalCoreCount, hostThreads)
		}
		if got := len(cpu.Cores()); got != collector.MaxLogicalCores {
			t.Fatalf("len(Cores()) = %d, want %d", got, collector.MaxLogicalCores)
		}

		// Simulate corrupt/manual CoreCount larger than array capacity.
		cpu.CoreCount = collector.MaxLogicalCores + 500
		if got := len(cpu.Cores()); got != collector.MaxLogicalCores {
			t.Fatalf("len(Cores()) with oversized CoreCount = %d, want %d", got, collector.MaxLogicalCores)
		}
	})

	t.Run("value copy does not alias PerCore backing storage", func(t *testing.T) {
		t.Parallel()
		var original collector.Snapshot
		original.Timestamp = time.Now()
		original.Uptime = 2 * time.Hour
		original.CPU.SetCores([]float32{10, 20, 30})
		original.Network.LocalIP = netip.MustParseAddr("192.168.1.42")
		original.Network.InterfaceName = "eth0"

		cloned := original
		original.CPU.SetCores([]float32{99, 98, 97})
		original.Network.InterfaceName = "wlan0"

		wantClone := []float32{10, 20, 30}
		if got := cloned.CPU.Cores(); !slices.Equal(got, wantClone) {
			t.Fatalf("cloned Snapshot mutated via original: got %v, want %v", got, wantClone)
		}
		if cloned.Network.InterfaceName != "eth0" {
			t.Fatalf("cloned InterfaceName = %q, want %q", cloned.Network.InterfaceName, "eth0")
		}
	})
}

func TestCPUMetrics_SetCoresZeroAllocs(t *testing.T) {
	input := []float32{12.5, 34.0, 56.2, 78.9, 91.0, 0.0, 100.0, 44.4}
	var cpu collector.CPUMetrics
	allocs := testing.AllocsPerRun(1000, func() {
		cpu.SetCores(input)
		_ = cpu.Cores()
	})
	if allocs != 0 {
		t.Fatalf("SetCores/Cores allocs = %v, want 0", allocs)
	}
}

func TestClampPercent(t *testing.T) {
	t.Parallel()

	negZero := float32(math.Copysign(0, -1))
	tests := []struct {
		name  string
		input float32
		want  float32
	}{
		{name: "normal midrange", input: 42.5, want: 42.5},
		{name: "zero", input: 0, want: 0},
		{name: "negative zero normalized", input: negZero, want: 0},
		{name: "negative clamped to zero", input: -12.3, want: 0},
		{name: "above hundred clamped", input: 100.5, want: 100},
		{name: "nan mapped to zero", input: float32(math.NaN()), want: 0},
		{name: "negative infinity mapped to zero", input: float32(math.Inf(-1)), want: 0},
		{name: "positive infinity mapped to hundred", input: float32(math.Inf(1)), want: 100},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := collector.ClampPercent(tc.input)
			if got != tc.want {
				t.Fatalf("ClampPercent(%v) = %v, want %v", tc.input, got, tc.want)
			}
			if got == 0 && math.Signbit(float64(got)) {
				t.Fatalf("ClampPercent(%v) returned negative zero", tc.input)
			}
		})
	}
}

func TestClampRate(t *testing.T) {
	t.Parallel()

	negZero := math.Copysign(0, -1)
	tests := []struct {
		name  string
		input float64
		want  float64
	}{
		{name: "positive rate preserved", input: 1048576.5, want: 1048576.5},
		{name: "zero", input: 0, want: 0},
		{name: "negative zero normalized", input: negZero, want: 0},
		{name: "negative delta clamped", input: -512.0, want: 0},
		{name: "nan mapped to zero", input: math.NaN(), want: 0},
		{name: "positive infinity mapped to zero", input: math.Inf(1), want: 0},
		{name: "negative infinity mapped to zero", input: math.Inf(-1), want: 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := collector.ClampRate(tc.input)
			if got != tc.want {
				t.Fatalf("ClampRate(%v) = %v, want %v", tc.input, got, tc.want)
			}
			if got == 0 && math.Signbit(got) {
				t.Fatalf("ClampRate(%v) returned negative zero", tc.input)
			}
		})
	}
}

func TestDiskMetrics_ActiveVolumesAndNetworkMetrics_Adapters(t *testing.T) {
	t.Parallel()

	var disk collector.DiskMetrics
	if got := disk.ActiveVolumes(); len(got) != 0 {
		t.Fatalf("zero ActiveVolumes() len = %d, want 0", len(got))
	}
	disk.Volumes[0] = collector.DiskVolume{Mount: "/", TotalBytes: 100}
	disk.Volumes[1] = collector.DiskVolume{Mount: "/Volumes/Data", Label: "Data", TotalBytes: 200}
	disk.VolumeCount = 2
	if got := disk.ActiveVolumes(); len(got) != 2 || got[0].Mount != "/" || got[1].Mount != "/Volumes/Data" {
		t.Fatalf("ActiveVolumes() = %+v, want 2 volumes", got)
	}
	disk.VolumeCount = collector.MaxDiskVolumes + 10
	if got := len(disk.ActiveVolumes()); got != collector.MaxDiskVolumes {
		t.Fatalf("clamped ActiveVolumes() len = %d, want %d", got, collector.MaxDiskVolumes)
	}

	var netM collector.NetworkMetrics
	if got := netM.Adapters(); len(got) != 0 {
		t.Fatalf("zero Adapters() len = %d, want 0", len(got))
	}
	netM.AvailableAdapters[0] = "en0"
	netM.AvailableAdapters[1] = "en5"
	netM.AdapterCount = 2
	if got := netM.Adapters(); !slices.Equal(got, []string{"en0", "en5"}) {
		t.Fatalf("Adapters() = %v, want [en0 en5]", got)
	}
	netM.AdapterCount = collector.MaxNetworkAdapters + 10
	if got := len(netM.Adapters()); got != collector.MaxNetworkAdapters {
		t.Fatalf("clamped Adapters() len = %d, want %d", got, collector.MaxNetworkAdapters)
	}

	var gpu collector.GPUMetrics
	if _, ok := gpu.Active(); ok {
		t.Fatal("zero GPUMetrics.Active() = true, want false")
	}
	if got := gpu.ActiveAdapters(); len(got) != 0 {
		t.Fatalf("zero ActiveAdapters() len = %d, want 0", len(got))
	}
	gpu.Adapters[0] = collector.GPUAdapterMetrics{ID: "gpu0", Name: "RTX 4070", UtilPercent: 55, IsDiscrete: true, Valid: true}
	gpu.Adapters[1] = collector.GPUAdapterMetrics{ID: "gpu1", Name: "UHD 770", UtilPercent: 10, Valid: true}
	gpu.Count = 2
	gpu.ActiveIndex = 1
	gpu.Available = true
	if got := gpu.ActiveAdapters(); len(got) != 2 || got[0].ID != "gpu0" || got[1].ID != "gpu1" {
		t.Fatalf("ActiveAdapters() = %+v, want 2 adapters", got)
	}
	if active, ok := gpu.Active(); !ok || active.ID != "gpu1" {
		t.Fatalf("Active() = (%+v, %v), want gpu1", active, ok)
	}
	// Out-of-bounds ActiveIndex falls back safely to index 0.
	gpu.ActiveIndex = 99
	if active, ok := gpu.Active(); !ok || active.ID != "gpu0" {
		t.Fatalf("out-of-bounds Active() = (%+v, %v), want fallback gpu0", active, ok)
	}
	gpu.Count = collector.MaxGPUs + 10
	if got := len(gpu.ActiveAdapters()); got != collector.MaxGPUs {
		t.Fatalf("clamped ActiveAdapters() len = %d, want %d", got, collector.MaxGPUs)
	}
}
