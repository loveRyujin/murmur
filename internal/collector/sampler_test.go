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
	cpu  *stubCPUProvider
	mem  *stubMemoryProvider
	net  *countingNetProvider
	disk *countingDiskProvider
	host *stubHostProvider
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
	mu        sync.Mutex
	usage     collector.DiskUsageSample
	read      uint64
	write     uint64
	stepRead  uint64
	stepWrite uint64
	ioErr     error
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

	// Allow at least one scheduled Run tick alongside concurrent callers, then cancel.
	time.Sleep(120 * time.Millisecond)
	cancel()
	wg.Wait()

	if callbacks.Load() == 0 {
		t.Fatal("expected at least one OnSample invocation")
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
