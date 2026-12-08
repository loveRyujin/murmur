package collector_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"math"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"murmur/internal/collector"
	"murmur/internal/platform"
)

type stubHostProvider struct {
	uptime atomic.Int64
	err    error
}

func (h *stubHostProvider) Uptime(ctx context.Context) (time.Duration, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if h.err != nil {
		return 0, h.err
	}
	return time.Duration(h.uptime.Load()), nil
}

type mockRig struct {
	cpu     *stubCPUProvider
	mem     *stubMemoryProvider
	net     *countingNetProvider
	disk    *countingDiskProvider
	battery *stubBatteryProvider
	gpu     *stubGPUReader
	host    *stubHostProvider
}

type stubBatteryProvider struct {
	mu    sync.Mutex
	state collector.BatteryMetrics
	err   error
	calls int
}

func (b *stubBatteryProvider) Read(ctx context.Context) (collector.BatteryMetrics, error) {
	if err := ctx.Err(); err != nil {
		return collector.BatteryMetrics{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls++
	if b.err != nil {
		return collector.BatteryMetrics{}, b.err
	}
	return b.state, nil
}

type countingNetProvider struct {
	mu       sync.Mutex
	ifaces   []collector.NetworkInterface
	sent     uint64
	recv     uint64
	stepSent uint64
	stepRecv uint64
	ioErr    error
}

func (c *countingNetProvider) Interfaces(ctx context.Context) ([]collector.NetworkInterface, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ifaces, nil
}

func (c *countingNetProvider) IOCounters(ctx context.Context) ([]collector.NetworkIOCounter, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ioErr != nil {
		return nil, c.ioErr
	}
	c.sent += c.stepSent
	c.recv += c.stepRecv
	return []collector.NetworkIOCounter{
		{Name: "en0", BytesSent: c.sent, BytesRecv: c.recv},
	}, nil
}

type countingDiskProvider struct {
	mu         sync.Mutex
	partitions []collector.DiskPartition
	usage      collector.DiskUsageSample
	read       uint64
	write      uint64
	stepRead   uint64
	stepWrite  uint64
	ioErr      error
}

func (d *countingDiskProvider) Partitions(ctx context.Context) ([]collector.DiskPartition, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.partitions, nil
}

func (d *countingDiskProvider) Usage(ctx context.Context, _ string) (collector.DiskUsageSample, error) {
	if err := ctx.Err(); err != nil {
		return collector.DiskUsageSample{}, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.usage, nil
}

func (d *countingDiskProvider) IOCounters(ctx context.Context) ([]collector.DiskIOCounter, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ioErr != nil {
		return nil, d.ioErr
	}
	d.read += d.stepRead
	d.write += d.stepWrite
	return []collector.DiskIOCounter{
		{Name: "disk0", ReadBytes: d.read, WriteBytes: d.write},
	}, nil
}

func newMockRig() *mockRig {
	r := &mockRig{
		cpu: &stubCPUProvider{
			total:        []float64{28.5},
			perCore:      []float64{20.0, 37.0},
			logicalCores: 2,
		},
		mem: &stubMemoryProvider{
			vm: collector.VirtualMemorySample{
				TotalBytes:     16 << 30,
				UsedBytes:      8 << 30,
				AvailableBytes: 8 << 30,
				UsedPercent:    50.0,
			},
			swap: collector.SwapMemorySample{
				TotalBytes:  4 << 30,
				UsedBytes:   1 << 30,
				UsedPercent: 25.0,
			},
		},
		net: &countingNetProvider{
			ifaces: []collector.NetworkInterface{
				{Name: "en0", Flags: net.FlagUp, Addrs: []string{"192.168.1.99/24"}},
			},
			sent:     10_000,
			recv:     20_000,
			stepSent: 1_000,
			stepRecv: 4_000,
		},
		disk: &countingDiskProvider{
			usage: collector.DiskUsageSample{
				TotalBytes:  512 << 30,
				UsedBytes:   256 << 30,
				FreeBytes:   256 << 30,
				UsedPercent: 50.0,
			},
			read:      50_000,
			write:     80_000,
			stepRead:  2_000,
			stepWrite: 6_000,
		},
		battery: &stubBatteryProvider{},
		gpu: &stubGPUReader{
			adapters: []platform.GPUAdapterStatus{
				{
					ID:             "0x0000000000012345",
					Name:           "NVIDIA GeForce RTX 4070",
					UtilPercent:    34,
					VRAMUsedBytes:  3 << 30,
					VRAMTotalBytes: 12 << 30,
					IsDiscrete:     true,
					Valid:          true,
				},
			},
		},
		host: &stubHostProvider{},
	}
	r.host.uptime.Store(int64(3 * time.Hour))
	return r
}

func (r *mockRig) newSamplerConfig(mb *collector.SnapshotMailbox) collector.SamplerConfig {
	return collector.SamplerConfig{
		Mailbox: mb,
		CPU:     collector.NewCPUProbe(r.cpu),
		Memory:  collector.NewMemoryProbe(r.mem),
		Network: collector.NewNetworkProbe(r.net),
		Disk:    collector.NewDiskProbeWithOS(r.disk, "darwin", ""),
		Battery: collector.NewBatteryProbe(r.battery),
		GPU:     collector.NewGPUProbeWithDemandGating(r.gpu, false),
		Host:    r.host,
	}
}

func TestSampler_IntervalDefaultsAndClamping(t *testing.T) {
	t.Parallel()

	rig := newMockRig()

	sDefault := collector.NewSampler(rig.newSamplerConfig(nil))
	if got := sDefault.Interval(); got != collector.DefaultSampleInterval {
		t.Fatalf("default Interval() = %v, want %v", got, collector.DefaultSampleInterval)
	}

	cfgTooSmall := rig.newSamplerConfig(nil)
	cfgTooSmall.Interval = 15 * time.Millisecond
	sClamped := collector.NewSampler(cfgTooSmall)
	if got := sClamped.Interval(); got != collector.MinSampleInterval {
		t.Fatalf("clamped initial Interval() = %v, want %v", got, collector.MinSampleInterval)
	}

	cfgNegative := rig.newSamplerConfig(nil)
	cfgNegative.Interval = -2 * time.Second
	sNegative := collector.NewSampler(cfgNegative)
	if got := sNegative.Interval(); got != collector.MinSampleInterval {
		t.Fatalf("negative initial Interval() = %v, want %v", got, collector.MinSampleInterval)
	}

	sDefault.SetInterval(25 * time.Millisecond)
	if got := sDefault.Interval(); got != collector.MinSampleInterval {
		t.Fatalf("SetInterval(25ms) = %v, want %v", got, collector.MinSampleInterval)
	}

	sDefault.SetInterval(0)
	if got := sDefault.Interval(); got != collector.MinSampleInterval {
		t.Fatalf("SetInterval(0) = %v, want %v", got, collector.MinSampleInterval)
	}

	sDefault.SetInterval(250 * time.Millisecond)
	if got := sDefault.Interval(); got != 250*time.Millisecond {
		t.Fatalf("SetInterval(250ms) = %v, want 250ms", got)
	}
}

func TestSampler_SynctestImmediateSamplePeriodicTicksAndShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newMockRig()
		mb := collector.NewSnapshotMailbox()

		var sampleCount atomic.Int32
		cfg := rig.newSamplerConfig(mb)
		cfg.Interval = time.Second
		cfg.OnSample = func(_ *collector.Snapshot) {
			sampleCount.Add(1)
		}
		sampler := collector.NewSampler(cfg)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		var wg sync.WaitGroup
		wg.Go(func() {
			sampler.Run(ctx)
		})

		// Startup sample must fire immediately at t=0 before any clock advance.
		synctest.Wait()
		if got := sampleCount.Load(); got != 1 {
			t.Fatalf("startup sampleCount = %d, want 1", got)
		}

		var snap collector.Snapshot
		seq, ok := mb.Consume(&snap)
		if !ok || seq != 1 {
			t.Fatalf("startup Consume() = (%d, %v), want (1, true)", seq, ok)
		}
		if snap.CPU.TotalPercent != 28.5 || snap.Memory.UsedPercent != 50.0 {
			t.Fatalf("unexpected startup snapshot: CPU=%v MEM=%v", snap.CPU.TotalPercent, snap.Memory.UsedPercent)
		}
		if snap.Network.LocalIP != netip.MustParseAddr("192.168.1.99") {
			t.Fatalf("startup LocalIP = %v, want 192.168.1.99", snap.Network.LocalIP)
		}
		if snap.Network.UploadBytesPerSec != 0 || snap.Disk.ReadBytesPerSec != 0 {
			t.Fatalf("startup delta rates = (up=%v, read=%v), want (0, 0)",
				snap.Network.UploadBytesPerSec, snap.Disk.ReadBytesPerSec)
		}

		// Advance 1s: tick #2 computes exact 1.0s monotonic byte deltas.
		time.Sleep(time.Second)
		synctest.Wait()
		if got := sampleCount.Load(); got != 2 {
			t.Fatalf("after 1s sampleCount = %d, want 2", got)
		}
		seq, ok = mb.Consume(&snap)
		if !ok || seq != 2 {
			t.Fatalf("tick 2 Consume() = (%d, %v), want (2, true)", seq, ok)
		}
		if math.Abs(snap.Network.UploadBytesPerSec-1_000) > 1e-6 || math.Abs(snap.Network.DownloadBytesPerSec-4_000) > 1e-6 {
			t.Fatalf("tick 2 net rates = (%v, %v), want (1000, 4000)",
				snap.Network.UploadBytesPerSec, snap.Network.DownloadBytesPerSec)
		}
		if math.Abs(snap.Disk.ReadBytesPerSec-2_000) > 1e-6 || math.Abs(snap.Disk.WriteBytesPerSec-6_000) > 1e-6 {
			t.Fatalf("tick 2 disk rates = (%v, %v), want (2000, 6000)",
				snap.Disk.ReadBytesPerSec, snap.Disk.WriteBytesPerSec)
		}

		// Advance 3 more seconds -> 3 additional ticks (total 5).
		for range 3 {
			time.Sleep(time.Second)
			synctest.Wait()
		}
		if got := sampleCount.Load(); got != 5 {
			t.Fatalf("after 4s sampleCount = %d, want 5", got)
		}

		// Cancel context and verify Run exits promptly without extra ticks.
		cancel()
		wg.Wait()

		time.Sleep(5 * time.Second)
		synctest.Wait()
		if got := sampleCount.Load(); got != 5 {
			t.Fatalf("post-cancel sampleCount = %d, want 5", got)
		}
	})
}

func TestSampler_SynctestDynamicSetInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newMockRig()
		mb := collector.NewSnapshotMailbox()

		var sampleCount atomic.Int32
		cfg := rig.newSamplerConfig(mb)
		cfg.Interval = 5 * time.Second
		cfg.OnSample = func(_ *collector.Snapshot) {
			sampleCount.Add(1)
		}
		sampler := collector.NewSampler(cfg)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		var wg sync.WaitGroup
		wg.Go(func() {
			sampler.Run(ctx)
		})

		// Startup sample #1 at t=0.
		synctest.Wait()
		if got := sampleCount.Load(); got != 1 {
			t.Fatalf("startup sampleCount = %d, want 1", got)
		}

		// Dynamically tighten cadence from 5s down to 200ms while blocked on ticker.
		sampler.SetInterval(200 * time.Millisecond)
		synctest.Wait()

		for want := int32(2); want <= 4; want++ {
			time.Sleep(200 * time.Millisecond)
			synctest.Wait()
			if got := sampleCount.Load(); got != want {
				t.Fatalf("at 200ms step sampleCount = %d, want %d", got, want)
			}
		}

		// Sub-minimum SetInterval(10ms) clamps to 100ms.
		sampler.SetInterval(10 * time.Millisecond)
		synctest.Wait()
		if got := sampler.Interval(); got != collector.MinSampleInterval {
			t.Fatalf("Interval() = %v, want %v", got, collector.MinSampleInterval)
		}

		time.Sleep(99 * time.Millisecond)
		synctest.Wait()
		if got := sampleCount.Load(); got != 4 {
			t.Fatalf("before 100ms clamped boundary sampleCount = %d, want 4", got)
		}

		time.Sleep(time.Millisecond)
		synctest.Wait()
		if got := sampleCount.Load(); got != 5 {
			t.Fatalf("at 100ms clamped boundary sampleCount = %d, want 5", got)
		}

		cancel()
		wg.Wait()
	})
}

func TestSampler_SynctestPartialProbeErrorResilience(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newMockRig()
		errSwapDown := errors.New("pdh swap unavailable")
		errDiskIODown := errors.New("disk ioctl unsupported")
		rig.mem.swapErr = errSwapDown
		rig.disk.ioErr = errDiskIODown

		mb := collector.NewSnapshotMailbox()
		var logBuf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn}))

		var sampleCount atomic.Int32
		var errCount atomic.Int32
		var lastErr atomic.Value

		cfg := rig.newSamplerConfig(mb)
		cfg.Interval = 500 * time.Millisecond
		cfg.Logger = logger
		cfg.OnSample = func(_ *collector.Snapshot) {
			sampleCount.Add(1)
		}
		cfg.OnError = func(err error) {
			lastErr.Store(err)
			errCount.Add(1)
		}
		sampler := collector.NewSampler(cfg)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		var wg sync.WaitGroup
		wg.Go(func() {
			sampler.Run(ctx)
		})

		synctest.Wait()
		time.Sleep(500 * time.Millisecond)
		synctest.Wait()

		cancel()
		wg.Wait()

		if got := sampleCount.Load(); got != 2 {
			t.Fatalf("sampleCount = %d, want 2 surviving publications", got)
		}
		if got := errCount.Load(); got != 1 {
			t.Fatalf("errCount = %d, want 1 deduplicated error callback", got)
		}

		recordedErr, _ := lastErr.Load().(error)
		if !errors.Is(recordedErr, errSwapDown) || !errors.Is(recordedErr, errDiskIODown) {
			t.Fatalf("OnError = %v, want joined swap + disk IO errors", recordedErr)
		}

		var dst collector.Snapshot
		if _, ok := mb.Consume(&dst); !ok {
			t.Fatal("Mailbox did not receive surviving partial Snapshot")
		}
		if dst.CPU.TotalPercent != 28.5 || dst.Memory.TotalBytes != 16<<30 || dst.Disk.TotalBytes != 512<<30 {
			t.Fatalf("surviving metrics missing from partial Snapshot: %+v", dst)
		}
		if !strings.Contains(logBuf.String(), "collector sample incomplete") || !strings.Contains(logBuf.String(), "streak=1") {
			t.Fatalf("expected structured warning log with streak=1, got %q", logBuf.String())
		}
	})
}

type syncedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestSampler_SynctestErrorDeduplicationReminderAndRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newMockRig()
		errA := errors.New("pdh swap counter unavailable")
		errB := errors.New("disk ioctl failed")
		rig.disk.mu.Lock()
		rig.disk.ioErr = errA
		rig.disk.mu.Unlock()

		var logBuf syncedBuffer
		logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))

		var errCount atomic.Int32
		var lastErr atomic.Value

		cfg := rig.newSamplerConfig(collector.NewSnapshotMailbox())
		cfg.Interval = time.Second
		cfg.Logger = logger
		cfg.OnError = func(err error) {
			lastErr.Store(err)
			errCount.Add(1)
		}
		sampler := collector.NewSampler(cfg)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		var wg sync.WaitGroup
		wg.Go(func() {
			sampler.Run(ctx)
		})

		// Tick 1: initial failure transition fires OnError and logs streak=1.
		synctest.Wait()
		if got := errCount.Load(); got != 1 {
			t.Fatalf("tick 1 errCount = %d, want 1", got)
		}
		if got := logBuf.String(); !strings.Contains(got, "streak=1") {
			t.Fatalf("tick 1 log missing streak=1: %q", got)
		}

		// Ticks 2..(DefaultErrorReminderTicks-1): identical error stays suppressed.
		for range collector.DefaultErrorReminderTicks - 2 {
			time.Sleep(time.Second)
			synctest.Wait()
		}
		if got := errCount.Load(); got != 1 {
			t.Fatalf("before reminder boundary errCount = %d, want 1", got)
		}

		// Tick DefaultErrorReminderTicks (300): reminder fires with streak=300.
		time.Sleep(time.Second)
		synctest.Wait()
		if got := errCount.Load(); got != 2 {
			t.Fatalf("at reminder tick errCount = %d, want 2", got)
		}
		if got := logBuf.String(); !strings.Contains(got, "streak=300") {
			t.Fatalf("reminder log missing streak=300: %q", got)
		}

		// Tick 301: identical error is suppressed again.
		time.Sleep(time.Second)
		synctest.Wait()
		if got := errCount.Load(); got != 2 {
			t.Fatalf("after reminder tick errCount = %d, want 2", got)
		}

		// Tick 302: error changes from errA -> errB -> reports transition immediately with streak=1.
		rig.disk.mu.Lock()
		rig.disk.ioErr = errB
		rig.disk.mu.Unlock()
		time.Sleep(time.Second)
		synctest.Wait()
		if got := errCount.Load(); got != 3 {
			t.Fatalf("after error transition errCount = %d, want 3", got)
		}
		if got, _ := lastErr.Load().(error); !errors.Is(got, errB) {
			t.Fatalf("transition lastErr = %v, want errors.Is(_, %v)", got, errB)
		}

		// Tick 303: clear error -> logs recovery once with previous_streak=1.
		rig.disk.mu.Lock()
		rig.disk.ioErr = nil
		rig.disk.mu.Unlock()
		time.Sleep(time.Second)
		synctest.Wait()
		if got := errCount.Load(); got != 3 {
			t.Fatalf("on recovery errCount = %d, want 3", got)
		}
		if got := logBuf.String(); strings.Count(got, "collector recovered") != 1 || !strings.Contains(got, "previous_streak=1") {
			t.Fatalf("expected single recovery log with previous_streak=1, got %q", got)
		}

		// Tick 304: continued healthy ticks do not re-log recovery.
		time.Sleep(time.Second)
		synctest.Wait()
		if got := strings.Count(logBuf.String(), "collector recovered"); got != 1 {
			t.Fatalf("recovery log count = %d, want 1", got)
		}

		// Tick 305: error recurs after recovery -> reported again immediately.
		rig.disk.mu.Lock()
		rig.disk.ioErr = errA
		rig.disk.mu.Unlock()
		time.Sleep(time.Second)
		synctest.Wait()
		if got := errCount.Load(); got != 4 {
			t.Fatalf("post-recovery recurrence errCount = %d, want 4", got)
		}

		cancel()
		wg.Wait()
	})
}

func TestSampler_SynctestConcurrentRunIgnoredAndRestartable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newMockRig()
		var sampleCount atomic.Int32
		cfg := rig.newSamplerConfig(collector.NewSnapshotMailbox())
		cfg.Interval = time.Second
		cfg.OnSample = func(_ *collector.Snapshot) {
			sampleCount.Add(1)
		}
		sampler := collector.NewSampler(cfg)

		ctx1, cancel1 := context.WithCancel(t.Context())
		defer cancel1()

		var wg sync.WaitGroup
		wg.Go(func() {
			sampler.Run(ctx1)
		})
		synctest.Wait()
		if got := sampleCount.Load(); got != 1 {
			t.Fatalf("first Run startup sampleCount = %d, want 1", got)
		}

		// Second concurrent Run must return immediately without sampling.
		sampler.Run(ctx1)
		if got := sampleCount.Load(); got != 1 {
			t.Fatalf("after duplicate Run sampleCount = %d, want 1", got)
		}

		time.Sleep(time.Second)
		synctest.Wait()
		if got := sampleCount.Load(); got != 2 {
			t.Fatalf("after 1s sampleCount = %d, want 2", got)
		}

		cancel1()
		wg.Wait()

		// After first Run exits, a subsequent Run succeeds normally.
		ctx2, cancel2 := context.WithCancel(t.Context())
		defer cancel2()
		wg.Go(func() {
			sampler.Run(ctx2)
		})
		synctest.Wait()
		if got := sampleCount.Load(); got != 3 {
			t.Fatalf("restarted Run startup sampleCount = %d, want 3", got)
		}

		cancel2()
		wg.Wait()
	})
}

type blockingHostProvider struct {
	mu      sync.Mutex
	block   bool
	entered chan struct{}
	release chan struct{}
	uptime  time.Duration
	err     error
}

func (b *blockingHostProvider) arm() (entered <-chan struct{}, release chan struct{}) {
	b.mu.Lock()
	defer b.mu.Unlock()
	ent := make(chan struct{})
	rel := make(chan struct{})
	b.block = true
	b.entered = ent
	b.release = rel
	return ent, rel
}

func (b *blockingHostProvider) Uptime(_ context.Context) (time.Duration, error) {
	b.mu.Lock()
	block := b.block
	entered := b.entered
	release := b.release
	uptime := b.uptime
	err := b.err
	if block {
		b.block = false
	}
	b.mu.Unlock()

	if block {
		close(entered)
		<-release
	}
	return uptime, err
}

func TestSampler_NilAndCanceledContexts(t *testing.T) {
	t.Parallel()

	rig := newMockRig()
	mb := collector.NewSnapshotMailbox()
	var onSampleCount atomic.Int32
	cfg := rig.newSamplerConfig(mb)
	cfg.OnSample = func(_ *collector.Snapshot) {
		onSampleCount.Add(1)
	}
	sampler := collector.NewSampler(cfg)

	var nilCtx context.Context
	// Run with nil ctx must return immediately without sampling.
	sampler.Run(nilCtx)

	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	// Run with already-canceled ctx must return immediately without sampling.
	sampler.Run(canceledCtx)

	// CollectOnce with already-canceled ctx must return context.Canceled without publishing.
	if _, err := sampler.CollectOnce(canceledCtx); !errors.Is(err, context.Canceled) {
		t.Fatalf("CollectOnce(canceled) error = %v, want context.Canceled", err)
	}
	if got := onSampleCount.Load(); got != 0 {
		t.Fatalf("onSampleCount after nil/canceled calls = %d, want 0", got)
	}
	var dst collector.Snapshot
	if _, ok := mb.Consume(&dst); ok {
		t.Fatal("Mailbox unexpectedly published after nil/canceled calls")
	}

	// CollectOnce with nil ctx normalizes to context.Background() and publishes once.
	snap, err := sampler.CollectOnce(nilCtx)
	if err != nil {
		t.Fatalf("CollectOnce(nil) unexpected error = %v", err)
	}
	if snap.CPU.TotalPercent != 28.5 || onSampleCount.Load() != 1 {
		t.Fatalf("CollectOnce(nil) snap=%+v onSample=%d", snap, onSampleCount.Load())
	}
}

func TestSampler_SynctestMidCollectCancellationDoesNotPublish(t *testing.T) {
	t.Run("CollectOnce canceled mid-collect returns ctx.Err and skips Mailbox publish", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			rig := newMockRig()
			host := &blockingHostProvider{uptime: time.Hour}
			entered, release := host.arm()

			mb := collector.NewSnapshotMailbox()
			var onSampleCount atomic.Int32
			cfg := rig.newSamplerConfig(mb)
			cfg.Host = host
			cfg.OnSample = func(_ *collector.Snapshot) {
				onSampleCount.Add(1)
			}
			sampler := collector.NewSampler(cfg)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			var gotSnap collector.Snapshot
			var gotErr error
			var wg sync.WaitGroup
			wg.Go(func() {
				gotSnap, gotErr = sampler.CollectOnce(ctx)
			})

			<-entered
			cancel()
			close(release)
			wg.Wait()

			if !errors.Is(gotErr, context.Canceled) {
				t.Fatalf("CollectOnce() error = %v, want context.Canceled", gotErr)
			}
			if !gotSnap.Timestamp.IsZero() {
				t.Fatalf("CollectOnce() canceled snap = %+v, want zero", gotSnap)
			}
			if onSampleCount.Load() != 0 {
				t.Fatalf("onSampleCount = %d, want 0", onSampleCount.Load())
			}
			var dst collector.Snapshot
			if _, ok := mb.Consume(&dst); ok {
				t.Fatal("Mailbox published a snapshot despite mid-collect cancellation")
			}
		})
	})

	t.Run("Run canceled during startup probe exits without publishing or reporting error", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			rig := newMockRig()
			host := &blockingHostProvider{uptime: time.Hour}
			entered, release := host.arm()

			mb := collector.NewSnapshotMailbox()
			var sampleCount, errCount atomic.Int32
			cfg := rig.newSamplerConfig(mb)
			cfg.Host = host
			cfg.OnSample = func(_ *collector.Snapshot) { sampleCount.Add(1) }
			cfg.OnError = func(_ error) { errCount.Add(1) }
			sampler := collector.NewSampler(cfg)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			var wg sync.WaitGroup
			wg.Go(func() {
				sampler.Run(ctx)
			})

			<-entered
			cancel()
			close(release)
			wg.Wait()

			if sampleCount.Load() != 0 || errCount.Load() != 0 {
				t.Fatalf("startup-canceled counts = (samples=%d, errs=%d), want (0, 0)",
					sampleCount.Load(), errCount.Load())
			}
			var dst collector.Snapshot
			if _, ok := mb.Consume(&dst); ok {
				t.Fatal("Mailbox published snapshot during startup cancellation")
			}
		})
	})

	t.Run("Run canceled during periodic probe exits without further publish", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			rig := newMockRig()
			host := &blockingHostProvider{uptime: time.Hour}

			mb := collector.NewSnapshotMailbox()
			var sampleCount, errCount atomic.Int32
			cfg := rig.newSamplerConfig(mb)
			cfg.Interval = time.Second
			cfg.Host = host
			cfg.OnSample = func(_ *collector.Snapshot) { sampleCount.Add(1) }
			cfg.OnError = func(_ error) { errCount.Add(1) }
			sampler := collector.NewSampler(cfg)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			var wg sync.WaitGroup
			wg.Go(func() {
				sampler.Run(ctx)
			})

			// Startup tick #1 completes normally.
			synctest.Wait()
			if got := sampleCount.Load(); got != 1 {
				t.Fatalf("startup sampleCount = %d, want 1", got)
			}

			// Arm blocking gate for periodic tick #2, advance 1s, then cancel mid-probe.
			entered, release := host.arm()
			time.Sleep(time.Second)
			<-entered
			cancel()
			close(release)
			wg.Wait()

			if sampleCount.Load() != 1 || errCount.Load() != 0 {
				t.Fatalf("periodic-canceled counts = (samples=%d, errs=%d), want (1, 0)",
					sampleCount.Load(), errCount.Load())
			}
			var dst collector.Snapshot
			seq, ok := mb.Consume(&dst)
			if !ok || seq != 1 {
				t.Fatalf("Mailbox.Consume() = (%d, %v), want (1, true)", seq, ok)
			}
		})
	})
}

func TestSampler_SynctestIntervalChangeOnTickerPath(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newMockRig()
		host := &blockingHostProvider{uptime: time.Hour}

		var sampleCount atomic.Int32
		cfg := rig.newSamplerConfig(collector.NewSnapshotMailbox())
		cfg.Interval = time.Second
		cfg.Host = host
		cfg.OnSample = func(_ *collector.Snapshot) {
			sampleCount.Add(1)
		}
		sampler := collector.NewSampler(cfg)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		var wg sync.WaitGroup
		wg.Go(func() {
			sampler.Run(ctx)
		})
		synctest.Wait()

		// Repeatedly race ticker readiness against SetInterval while runTick is
		// blocked so the ticker.C interval-reconciliation branch is exercised.
		for i := range 16 {
			entered, release := host.arm()
			time.Sleep(sampler.Interval())
			<-entered

			// Let the next tick become pending while blocked, then mutate interval.
			time.Sleep(sampler.Interval())
			if i%2 == 0 {
				sampler.SetInterval(200 * time.Millisecond)
			} else {
				sampler.SetInterval(500 * time.Millisecond)
			}
			close(release)
			synctest.Wait()
		}

		cancel()
		wg.Wait()

		if got := sampleCount.Load(); got < 17 {
			t.Fatalf("sampleCount = %d, want >= 17", got)
		}
	})
}

func TestSampler_HostUptimeFailurePartialSurvivalAndClamp(t *testing.T) {
	t.Parallel()

	t.Run("host uptime error zeroes Uptime while publishing all other metrics", func(t *testing.T) {
		t.Parallel()
		rig := newMockRig()
		errUptimeBoom := errors.New("host uptime syscall failed")
		rig.host.err = errUptimeBoom

		mb := collector.NewSnapshotMailbox()
		sampler := collector.NewSampler(rig.newSamplerConfig(mb))

		snap, err := sampler.CollectOnce(t.Context())
		if !errors.Is(err, errUptimeBoom) {
			t.Fatalf("CollectOnce() error = %v, want errors.Is(_, %v)", err, errUptimeBoom)
		}
		if snap.Uptime != 0 {
			t.Fatalf("snap.Uptime = %v, want 0 on host error", snap.Uptime)
		}
		if snap.CPU.TotalPercent != 28.5 || snap.Memory.TotalBytes != 16<<30 ||
			snap.Network.LocalIP != netip.MustParseAddr("192.168.1.99") || snap.Disk.TotalBytes != 512<<30 {
			t.Fatalf("surviving metrics missing on host uptime error: %+v", snap)
		}
		var consumed collector.Snapshot
		if seq, ok := mb.Consume(&consumed); !ok || seq != 1 {
			t.Fatalf("Mailbox.Consume() = (%d, %v), want (1, true)", seq, ok)
		}
		if consumed.Uptime != 0 || consumed.Memory.TotalBytes != 16<<30 {
			t.Fatalf("consumed snapshot mismatch: %+v", consumed)
		}
	})

	t.Run("negative host uptime clamps to zero without error", func(t *testing.T) {
		t.Parallel()
		rig := newMockRig()
		rig.host.uptime.Store(int64(-5 * time.Second))

		sampler := collector.NewSampler(rig.newSamplerConfig(nil))
		snap, err := sampler.CollectOnce(t.Context())
		if err != nil {
			t.Fatalf("CollectOnce() unexpected error = %v", err)
		}
		if snap.Uptime != 0 {
			t.Fatalf("snap.Uptime = %v, want 0 for negative uptime", snap.Uptime)
		}
	})
}

func TestSampler_ConcurrentRaceStress(t *testing.T) {
	t.Parallel()

	rig := newMockRig()
	mb := collector.NewSnapshotMailbox()
	cfg := rig.newSamplerConfig(mb)
	cfg.Interval = collector.MinSampleInterval

	var callbacks atomic.Int64
	cfg.OnSample = func(snap *collector.Snapshot) {
		if snap.CPU.TotalPercent < 0 || snap.CPU.TotalPercent > 100 {
			t.Errorf("invalid CPU TotalPercent in OnSample: %v", snap.CPU.TotalPercent)
		}
		callbacks.Add(1)
	}

	sampler := collector.NewSampler(cfg)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var wg sync.WaitGroup
	wg.Go(func() {
		sampler.Run(ctx)
	})

	// Concurrent dynamic interval writers.
	for i := range 4 {
		wg.Go(func() {
			for j := range 50 {
				d := time.Duration(80+(i*10+j)%150) * time.Millisecond
				sampler.SetInterval(d)
				_ = sampler.Interval()
			}
		})
	}

	// Concurrent CollectOnce callers and Mailbox consumers.
	wg.Go(func() {
		var dst collector.Snapshot
		for range 30 {
			if _, err := sampler.CollectOnce(ctx); err != nil && !errors.Is(err, context.Canceled) {
				t.Errorf("concurrent CollectOnce() error = %v", err)
				return
			}
			_, _ = mb.Consume(&dst)
		}
	})

	// Exercise concurrent Run, SetInterval, CollectOnce, and Mailbox.Consume under -race.
	time.Sleep(120 * time.Millisecond)
	cancel()
	wg.Wait()

	if callbacks.Load() < 30 {
		t.Fatalf("callbacks = %d, want >= 30 from concurrent CollectOnce and Run", callbacks.Load())
	}
}

func TestSampler_CollectOnceHostSmoke(t *testing.T) {
	t.Parallel()

	mb := collector.NewSnapshotMailbox()
	var onSampleCount atomic.Int32

	sampler := collector.NewSampler(collector.SamplerConfig{
		Mailbox: mb,
		OnSample: func(_ *collector.Snapshot) {
			onSampleCount.Add(1)
		},
	})

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	snap, err := sampler.CollectOnce(ctx)
	if err != nil {
		// Log partial probe warnings on restricted CI sandboxes while verifying
		// core user-mode probes still succeeded without crashing.
		t.Logf("host CollectOnce returned partial error: %v", err)
	}

	if snap.Timestamp.IsZero() {
		t.Fatal("host Snapshot.Timestamp is zero")
	}
	if snap.Uptime <= 0 {
		t.Fatalf("host Snapshot.Uptime = %v, want > 0", snap.Uptime)
	}
	if snap.CPU.LogicalCoreCount == 0 {
		t.Fatal("host CPU.LogicalCoreCount = 0, want >= 1")
	}
	if snap.CPU.TotalPercent < 0 || snap.CPU.TotalPercent > 100 {
		t.Fatalf("host CPU.TotalPercent = %v out of [0, 100]", snap.CPU.TotalPercent)
	}
	if snap.Memory.TotalBytes == 0 {
		t.Fatal("host Memory.TotalBytes = 0, want > 0")
	}
	if snap.Memory.UsedPercent < 0 || snap.Memory.UsedPercent > 100 {
		t.Fatalf("host Memory.UsedPercent = %v out of [0, 100]", snap.Memory.UsedPercent)
	}
	if snap.Disk.TotalBytes == 0 {
		t.Fatal("host Disk.TotalBytes = 0, want > 0")
	}
	if snap.Disk.UsedPercent < 0 || snap.Disk.UsedPercent > 100 {
		t.Fatalf("host Disk.UsedPercent = %v out of [0, 100]", snap.Disk.UsedPercent)
	}
	if onSampleCount.Load() != 1 {
		t.Fatalf("onSampleCount = %d, want 1", onSampleCount.Load())
	}

	var consumed collector.Snapshot
	seq, ok := mb.Consume(&consumed)
	if !ok || seq != 1 {
		t.Fatalf("Mailbox.Consume() = (%d, %v), want (1, true)", seq, ok)
	}
	if consumed.Memory.TotalBytes != snap.Memory.TotalBytes {
		t.Fatalf("consumed Memory.TotalBytes = %d, want %d", consumed.Memory.TotalBytes, snap.Memory.TotalBytes)
	}
}

func TestSampler_SetPinnedInterfaceAndPrimaryVolume(t *testing.T) {
	t.Parallel()

	netProv := &stubNetworkProvider{
		ifaces: []collector.NetworkInterface{
			{Name: "en0", Flags: net.FlagUp | net.FlagBroadcast, Addrs: []string{"192.168.1.10/24"}, Index: 1},
			{Name: "en5", Flags: net.FlagUp | net.FlagBroadcast, Addrs: []string{"10.0.0.5/24"}, Index: 2},
		},
		counters: []collector.NetworkIOCounter{
			{Name: "en0", BytesSent: 1000, BytesRecv: 2000},
			{Name: "en5", BytesSent: 500, BytesRecv: 800},
		},
	}
	diskProv := &stubDiskProvider{
		partitions: []collector.DiskPartition{
			{Device: "/dev/disk3s5", Mountpoint: "/System/Volumes/Data", Fstype: "apfs"},
			{Device: "/dev/disk4s1", Mountpoint: "/Volumes/Work", Fstype: "apfs"},
		},
		usageByPath: map[string]collector.DiskUsageSample{
			"/System/Volumes/Data": {TotalBytes: 1000, UsedBytes: 400, FreeBytes: 600, UsedPercent: 40},
			"/Volumes/Work":        {TotalBytes: 2000, UsedBytes: 1600, FreeBytes: 400, UsedPercent: 80},
		},
	}

	rig := newMockRig()
	sampler := collector.NewSampler(collector.SamplerConfig{
		Mailbox:         collector.NewSnapshotMailbox(),
		CPU:             collector.NewCPUProbe(rig.cpu),
		Memory:          collector.NewMemoryProbe(rig.mem),
		Network:         collector.NewNetworkProbe(netProv),
		Disk:            collector.NewDiskProbeWithOS(diskProv, "darwin", ""),
		Battery:         collector.NewBatteryProbe(rig.battery),
		GPU:             collector.NewGPUProbeWithDemandGating(rig.gpu, false),
		Host:            rig.host,
		PinnedInterface: "en5",
		PrimaryVolume:   "/Volumes/Work",
	})

	snap, err := sampler.CollectOnce(t.Context())
	if err != nil {
		t.Fatalf("initial CollectOnce() error = %v", err)
	}
	if snap.Network.InterfaceName != "en5" || snap.Network.PinnedOffline {
		t.Fatalf("initial pinned NIC = (%q, offline=%v), want (en5, false)", snap.Network.InterfaceName, snap.Network.PinnedOffline)
	}
	if snap.Disk.PrimaryMount != "/Volumes/Work" || snap.Disk.TotalBytes != 2000 {
		t.Fatalf("initial primary volume = (%q, total=%d), want (/Volumes/Work, 2000)", snap.Disk.PrimaryMount, snap.Disk.TotalBytes)
	}

	// Update live without restarting sampler.
	sampler.SetPinnedInterface("")
	sampler.SetPrimaryVolume("")

	snap2, err := sampler.CollectOnce(t.Context())
	if err != nil {
		t.Fatalf("updated CollectOnce() error = %v", err)
	}
	if snap2.Network.InterfaceName != "en0" {
		t.Fatalf("auto NIC = %q, want en0", snap2.Network.InterfaceName)
	}
	if snap2.Disk.PrimaryMount != "/" || snap2.Disk.TotalBytes != 1000 {
		t.Fatalf("auto primary volume = (%q, total=%d), want (/, 1000)", snap2.Disk.PrimaryMount, snap2.Disk.TotalBytes)
	}
}

func TestSampler_GPUSelectionDemandGatingAndClose(t *testing.T) {
	t.Parallel()

	rig := newMockRig()
	gpuReader := &stubGPUReader{
		adapters: []platform.GPUAdapterStatus{
			{ID: "igpu-0", Name: "Intel UHD 770", UtilPercent: 12, VRAMTotalBytes: 128 << 20, IsDiscrete: false, Valid: true},
			{ID: "dgpu-1", Name: "NVIDIA RTX 4070", UtilPercent: 61, VRAMTotalBytes: 12 << 30, IsDiscrete: true, Valid: true},
		},
	}
	cfg := rig.newSamplerConfig(collector.NewSnapshotMailbox())
	cfg.GPU = collector.NewGPUProbeWithDemandGating(gpuReader, true)
	cfg.PinnedGPU = "igpu-0"

	sampler := collector.NewSampler(cfg)

	// Demand-gated inactive: zero GPU reader calls.
	snap0, err := sampler.CollectOnce(t.Context())
	if err != nil {
		t.Fatalf("inactive CollectOnce() error = %v", err)
	}
	if snap0.GPU.Available || gpuReader.samples != 0 {
		t.Fatalf("inactive GPU = (avail=%v, samples=%d), want (false, 0)", snap0.GPU.Available, gpuReader.samples)
	}

	// Activate GPU sampling -> respects initial PinnedGPU ("igpu-0").
	sampler.SetGPUActive(true)
	snap1, err := sampler.CollectOnce(t.Context())
	if err != nil {
		t.Fatalf("active CollectOnce() error = %v", err)
	}
	active1, ok := snap1.GPU.Active()
	if !ok || active1.ID != "igpu-0" {
		t.Fatalf("pinned GPU active = (%+v, %v), want igpu-0", active1, ok)
	}

	// Live switch back to Auto ("") -> picks discrete dgpu-1.
	sampler.SetPinnedGPU("")
	snap2, err := sampler.CollectOnce(t.Context())
	if err != nil {
		t.Fatalf("auto CollectOnce() error = %v", err)
	}
	active2, ok := snap2.GPU.Active()
	if !ok || active2.ID != "dgpu-1" {
		t.Fatalf("auto GPU active = (%+v, %v), want dgpu-1", active2, ok)
	}

	// Sampler.Close releases underlying GPUReader exactly once.
	if err := sampler.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if err := sampler.Close(); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}
	if gpuReader.closes != 1 {
		t.Fatalf("gpuReader.closes = %d, want 1", gpuReader.closes)
	}
}

type gpuControlProcessProvider struct {
	mu           sync.Mutex
	enabledCalls []bool
	filterIDs    []string
	snap         platform.TopProcessesSnapshot
	err          error
}

func (p *gpuControlProcessProvider) SampleTopProcesses(ctx context.Context) (platform.TopProcessesSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return platform.TopProcessesSnapshot{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return platform.TopProcessesSnapshot{}, p.err
	}
	s := p.snap
	s.Timestamp = time.Now()
	return s, nil
}

func (p *gpuControlProcessProvider) SetGPUProcessEnabled(enabled bool) {
	p.mu.Lock()
	p.enabledCalls = append(p.enabledCalls, enabled)
	p.mu.Unlock()
}

func (p *gpuControlProcessProvider) SetGPUAdapterID(id string) {
	p.mu.Lock()
	p.filterIDs = append(p.filterIDs, id)
	p.mu.Unlock()
}

type blockingOnceGPUReader struct {
	entered  chan struct{}
	release  chan struct{}
	adapters []platform.GPUAdapterStatus
}

func (r *blockingOnceGPUReader) Sample(ctx context.Context) ([]platform.GPUAdapterStatus, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.entered != nil {
		select {
		case r.entered <- struct{}{}:
		default:
		}
		select {
		case <-r.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return r.adapters, nil
}

func (r *blockingOnceGPUReader) Close() error { return nil }

func TestSampler_GPUProcessEnableGatingAndTransientError(t *testing.T) {
	t.Parallel()

	rig := newMockRig()
	proc := &gpuControlProcessProvider{
		snap: platform.TopProcessesSnapshot{
			CPUReady:     true,
			GPUSupported: true,
			TopGPUCount:  1,
			TopGPU: [platform.MaxTopProcesses]platform.ProcessInfo{
				{PID: 42, Name: "game.exe", VRAMBytes: 2 << 30},
			},
		},
	}

	sampled := make(chan struct{}, 8)
	cfg := rig.newSamplerConfig(collector.NewSnapshotMailbox())
	cfg.Process = proc
	cfg.ProcessInterval = 10 * time.Second
	cfg.OnProcessSample = func(_ *collector.ProcessSnapshot) {
		select {
		case sampled <- struct{}{}:
		default:
		}
	}
	sampler := collector.NewSampler(cfg)

	// NewSampler must initialize GPUProcessControl to disabled (false) so CPU/Mem tabs
	// incur zero GPU PDH overhead until TabGPU activates it.
	proc.mu.Lock()
	initCalls := append([]bool(nil), proc.enabledCalls...)
	proc.mu.Unlock()
	if len(initCalls) != 1 || initCalls[0] {
		t.Fatalf("initial SetGPUProcessEnabled calls = %v, want [false]", initCalls)
	}

	sampler.SetGPUProcessSampling(true)
	sampler.SetGPUProcessSampling(false)
	sampler.SetGPUProcessSampling(true)

	proc.mu.Lock()
	gotCalls := append([]bool(nil), proc.enabledCalls...)
	proc.mu.Unlock()
	wantCalls := []bool{false, true, false, true}
	if len(gotCalls) != len(wantCalls) {
		t.Fatalf("SetGPUProcessEnabled calls = %v, want %v", gotCalls, wantCalls)
	}
	for i := range wantCalls {
		if gotCalls[i] != wantCalls[i] {
			t.Fatalf("SetGPUProcessEnabled calls = %v, want %v", gotCalls, wantCalls)
		}
	}

	// Run process loop: first tick succeeds with GPUSupported=true; transient error
	// on second tick MUST preserve GPUSupported=true with Unavailable=true.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	sampler.SetProcessSampling(true)
	var wg sync.WaitGroup
	wg.Go(func() { sampler.Run(ctx) })

	<-sampled
	var ps collector.ProcessSnapshot
	if _, ok := sampler.ProcessMailbox().Consume(&ps); !ok || !ps.GPUSupported || ps.Unavailable {
		t.Fatalf("initial process snapshot = (ok=%v supported=%v unavail=%v), want (true, true, false)", ok, ps.GPUSupported, ps.Unavailable)
	}

	proc.mu.Lock()
	proc.err = errors.New("transient toolhelp failure")
	proc.mu.Unlock()
	sampler.TriggerProcessSample()
	<-sampled
	if _, ok := sampler.ProcessMailbox().Consume(&ps); !ok || !ps.Unavailable || !ps.GPUSupported {
		t.Fatalf("transient error snapshot = (ok=%v unavail=%v supported=%v), want (true, true, true)", ok, ps.Unavailable, ps.GPUSupported)
	}

	// Permanent PDH unavailability (err == nil, GPUSupported == false) clears GPUSupported.
	proc.mu.Lock()
	proc.err = nil
	proc.snap.GPUSupported = false
	proc.snap.TopGPUCount = 0
	proc.mu.Unlock()
	sampler.TriggerProcessSample()
	<-sampled
	if _, ok := sampler.ProcessMailbox().Consume(&ps); !ok || ps.Unavailable || ps.GPUSupported {
		t.Fatalf("pdh-unavailable snapshot = (ok=%v unavail=%v supported=%v), want (true, false, false)", ok, ps.Unavailable, ps.GPUSupported)
	}

	cancel()
	wg.Wait()
}

func TestSampler_SetPinnedGPU_NameResolutionAndPinGenRaceGuard(t *testing.T) {
	t.Parallel()

	rig := newMockRig()
	adapters := []platform.GPUAdapterStatus{
		{ID: "0x0000000000012345", Name: "NVIDIA RTX 4070", UtilPercent: 40, VRAMTotalBytes: 12 << 30, IsDiscrete: true, Valid: true},
		{ID: "0x000000000000beef", Name: "Intel UHD 770", UtilPercent: 5, VRAMTotalBytes: 128 << 20, IsDiscrete: false, Valid: true},
	}
	gpuReader := &stubGPUReader{adapters: adapters}
	proc := &gpuControlProcessProvider{}

	cfg := rig.newSamplerConfig(collector.NewSnapshotMailbox())
	cfg.GPU = collector.NewGPUProbeWithDemandGating(gpuReader, false)
	cfg.Process = proc
	sampler := collector.NewSampler(cfg)

	if _, err := sampler.CollectOnce(t.Context()); err != nil {
		t.Fatalf("initial CollectOnce() error = %v", err)
	}

	// Pinning by display Name resolves to its LUID ID immediately.
	sampler.SetPinnedGPU("Intel UHD 770")
	// Pinning an unknown non-LUID name must NOT overwrite the valid filter.
	sampler.SetPinnedGPU("Nonexistent Virtual Display")

	proc.mu.Lock()
	gotIDs := append([]string(nil), proc.filterIDs...)
	proc.mu.Unlock()
	wantIDs := []string{"0x0000000000012345", "0x000000000000beef"}
	if len(gotIDs) != len(wantIDs) || gotIDs[0] != wantIDs[0] || gotIDs[1] != wantIDs[1] {
		t.Fatalf("filterIDs = %v, want %v", gotIDs, wantIDs)
	}

	// Race guard: an in-flight CollectOnce returning stale active GPU must NOT
	// overwrite a newer SetPinnedGPU issued while gpu.Collect was blocked.
	blockingReader := &blockingOnceGPUReader{
		entered:  make(chan struct{}, 1),
		release:  make(chan struct{}),
		adapters: adapters,
	}
	proc2 := &gpuControlProcessProvider{}
	cfg2 := rig.newSamplerConfig(collector.NewSnapshotMailbox())
	cfg2.GPU = collector.NewGPUProbeWithDemandGating(blockingReader, false)
	cfg2.Process = proc2
	sampler2 := collector.NewSampler(cfg2)

	var wg sync.WaitGroup
	wg.Go(func() {
		_, _ = sampler2.CollectOnce(t.Context())
	})

	<-blockingReader.entered
	// UI switches GPU while CollectOnce is blocked mid-Sample (with stale Auto pin).
	sampler2.SetPinnedGPU("0x000000000000beef")
	close(blockingReader.release)
	wg.Wait()

	proc2.mu.Lock()
	raceIDs := append([]string(nil), proc2.filterIDs...)
	proc2.mu.Unlock()
	if len(raceIDs) != 1 || raceIDs[0] != "0x000000000000beef" {
		t.Fatalf("in-flight CollectOnce overwrote newer SetPinnedGPU: filterIDs = %v, want [0x000000000000beef]", raceIDs)
	}
}
