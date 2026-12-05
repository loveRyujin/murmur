package collector_test

import (
	"context"
	"net"
	"testing"
	"time"

	"murmur/internal/collector"
	"murmur/internal/platform"
)

type benchProvider struct {
	cpuTotal []float64
	cpuCores []float64
	vm       collector.VirtualMemorySample
	swap     collector.SwapMemorySample
	ifaces   []collector.NetworkInterface
	netIO    []collector.NetworkIOCounter
	diskUse  collector.DiskUsageSample
	diskIO   []collector.DiskIOCounter
	gpus     []platform.GPUAdapterStatus
}

func newBenchProvider() *benchProvider {
	return &benchProvider{
		cpuTotal: []float64{34.5},
		cpuCores: []float64{12.0, 24.0, 36.0, 48.0, 22.0, 31.0, 49.0, 54.0},
		vm: collector.VirtualMemorySample{
			TotalBytes:     32 << 30,
			UsedBytes:      14 << 30,
			AvailableBytes: 18 << 30,
			UsedPercent:    43.75,
		},
		swap: collector.SwapMemorySample{
			TotalBytes:  8 << 30,
			UsedBytes:   1 << 30,
			UsedPercent: 12.5,
		},
		ifaces: []collector.NetworkInterface{
			{Name: "lo0", Flags: net.FlagUp | net.FlagLoopback, Addrs: []string{"127.0.0.1/8"}},
			{Name: "en0", Flags: net.FlagUp | net.FlagBroadcast, Addrs: []string{"fe80::1%en0/64", "192.168.1.42/24"}},
		},
		netIO: []collector.NetworkIOCounter{
			{Name: "lo0", BytesSent: 1000, BytesRecv: 1000},
			{Name: "en0", BytesSent: 100_000, BytesRecv: 500_000},
		},
		diskUse: collector.DiskUsageSample{
			TotalBytes:  1 << 40,
			UsedBytes:   400 << 30,
			FreeBytes:   624 << 30,
			UsedPercent: 39.06,
		},
		diskIO: []collector.DiskIOCounter{
			{Name: "disk0", ReadBytes: 250_000, WriteBytes: 125_000},
		},
		gpus: []platform.GPUAdapterStatus{
			{
				ID:              "0x0000000000012345",
				Name:            "NVIDIA GeForce RTX 4070",
				UtilPercent:     36,
				VRAMUsedBytes:   4 << 30,
				VRAMTotalBytes:  12 << 30,
				SharedUsedBytes: 256 << 20,
				IsDiscrete:      true,
				Valid:           true,
			},
		},
	}
}

func (b *benchProvider) Percent(_ context.Context, perCPU bool) ([]float64, error) {
	if perCPU {
		return b.cpuCores, nil
	}
	return b.cpuTotal, nil
}

func (b *benchProvider) LogicalCores(_ context.Context) (int, error) {
	return len(b.cpuCores), nil
}

func (b *benchProvider) VirtualMemory(_ context.Context) (collector.VirtualMemorySample, error) {
	return b.vm, nil
}

func (b *benchProvider) SwapMemory(_ context.Context) (collector.SwapMemorySample, error) {
	return b.swap, nil
}

func (b *benchProvider) Interfaces(_ context.Context) ([]collector.NetworkInterface, error) {
	return b.ifaces, nil
}

func (b *benchProvider) DiskUsage(_ context.Context, _ string) (collector.DiskUsageSample, error) {
	return b.diskUse, nil
}

type benchNetAdapter struct{ *benchProvider }

func (a benchNetAdapter) IOCounters(_ context.Context) ([]collector.NetworkIOCounter, error) {
	a.netIO[1].BytesSent += 2048
	a.netIO[1].BytesRecv += 8192
	return a.netIO, nil
}

type benchDiskAdapter struct{ *benchProvider }

func (a benchDiskAdapter) Partitions(_ context.Context) ([]collector.DiskPartition, error) {
	return nil, nil
}

func (a benchDiskAdapter) Usage(ctx context.Context, path string) (collector.DiskUsageSample, error) {
	return a.DiskUsage(ctx, path)
}

func (a benchDiskAdapter) IOCounters(_ context.Context) ([]collector.DiskIOCounter, error) {
	a.diskIO[0].ReadBytes += 4096
	a.diskIO[0].WriteBytes += 4096
	return a.diskIO, nil
}

func (b *benchProvider) Uptime(_ context.Context) (time.Duration, error) {
	return 24 * time.Hour, nil
}

func (b *benchProvider) Read(_ context.Context) (collector.BatteryMetrics, error) {
	return collector.BatteryMetrics{
		Present:          true,
		Discharging:      true,
		Percent:          72,
		RemainingSeconds: 4*3600 + 20*60,
		PowerMilliwatts:  14200,
		HasPowerRate:     true,
	}, nil
}

func (b *benchProvider) Sample(_ context.Context) ([]platform.GPUAdapterStatus, error) {
	return b.gpus, nil
}

func (b *benchProvider) Close() error {
	return nil
}

func BenchmarkProbes_SteadyState(b *testing.B) {
	bp := newBenchProvider()
	ctx := b.Context()

	b.Run("CPU", func(b *testing.B) {
		probe := collector.NewCPUProbe(bp)
		var dst collector.CPUMetrics
		_ = probe.Collect(ctx, &dst)
		b.ReportAllocs()
		for b.Loop() {
			_ = probe.Collect(ctx, &dst)
		}
	})

	b.Run("Memory", func(b *testing.B) {
		probe := collector.NewMemoryProbe(bp)
		var dst collector.MemoryMetrics
		_ = probe.Collect(ctx, &dst)
		b.ReportAllocs()
		for b.Loop() {
			_ = probe.Collect(ctx, &dst)
		}
	})

	b.Run("Network", func(b *testing.B) {
		probe := collector.NewNetworkProbe(benchNetAdapter{bp})
		now := time.Now()
		var dst collector.NetworkMetrics
		_ = probe.CollectAt(ctx, now, &dst)
		b.ReportAllocs()
		for b.Loop() {
			now = now.Add(time.Second)
			_ = probe.CollectAt(ctx, now, &dst)
		}
	})

	b.Run("Disk", func(b *testing.B) {
		probe := collector.NewDiskProbeWithOS(benchDiskAdapter{bp}, "darwin", "")
		now := time.Now()
		var dst collector.DiskMetrics
		_ = probe.CollectAt(ctx, now, &dst)
		b.ReportAllocs()
		for b.Loop() {
			now = now.Add(time.Second)
			_ = probe.CollectAt(ctx, now, &dst)
		}
	})
}

func BenchmarkSampler_CollectOncePublishConsume(b *testing.B) {
	bp := newBenchProvider()
	mb := collector.NewSnapshotMailbox()
	sampler := collector.NewSampler(collector.SamplerConfig{
		Mailbox: mb,
		CPU:     collector.NewCPUProbe(bp),
		Memory:  collector.NewMemoryProbe(bp),
		Network: collector.NewNetworkProbe(benchNetAdapter{bp}),
		Disk:    collector.NewDiskProbeWithOS(benchDiskAdapter{bp}, "darwin", ""),
		Battery: collector.NewBatteryProbe(bp),
		GPU:     collector.NewGPUProbeWithDemandGating(bp, false),
		Host:    bp,
	})

	ctx := b.Context()
	// Warm up baseline counters and cached interface name on first tick.
	if _, err := sampler.CollectOnce(ctx); err != nil {
		b.Fatalf("warmup CollectOnce() error = %v", err)
	}
	var dst collector.Snapshot
	_, _ = mb.Consume(&dst)

	b.ReportAllocs()
	for b.Loop() {
		if _, err := sampler.CollectOnce(ctx); err != nil {
			b.Fatalf("CollectOnce() error = %v", err)
		}
		_, _ = mb.Consume(&dst)
	}
}

// BenchmarkSampler_HostCollectOnce measures real host OS probe cost (syscalls,
// allocations, and wall time) using default gopsutil/v4 providers. Skipped
// under -short so CI fast runs stay deterministic and sub-second.
func BenchmarkSampler_HostCollectOnce(b *testing.B) {
	if testing.Short() {
		b.Skip("skipping real-host OS probe benchmark under -short")
	}

	mb := collector.NewSnapshotMailbox()
	sampler := collector.NewSampler(collector.SamplerConfig{Mailbox: mb})
	ctx := b.Context()

	// Warm up cached LogicalCores, NIC topology, and delta baselines.
	_, _ = sampler.CollectOnce(ctx)
	var dst collector.Snapshot
	_, _ = mb.Consume(&dst)

	b.ReportAllocs()
	for b.Loop() {
		_, _ = sampler.CollectOnce(ctx)
		_, _ = mb.Consume(&dst)
	}
}
