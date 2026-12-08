package collector_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"murmur/internal/collector"
	"murmur/internal/platform"
)

func TestProcessMailbox_PublishAndConsume(t *testing.T) {
	t.Parallel()

	t.Run("empty mailbox returns zero seq and false", func(t *testing.T) {
		t.Parallel()
		var mb collector.ProcessMailbox
		var dst collector.ProcessSnapshot
		dst.TopCPUCount = 3

		seq, ok := mb.Consume(&dst)
		if ok || seq != 0 {
			t.Fatalf("Consume() on empty = (%d, %v), want (0, false)", seq, ok)
		}
		if dst.TopCPUCount != 3 {
			t.Fatalf("dst mutated on empty Consume: TopCPUCount = %d, want 3", dst.TopCPUCount)
		}
	})

	t.Run("publish consume and deduplication", func(t *testing.T) {
		t.Parallel()
		mb := collector.NewProcessMailbox()

		var src collector.ProcessSnapshot
		src.Timestamp = time.Unix(1700000000, 0)
		src.TopCPUCount = 2
		src.TopCPU[0] = collector.ProcessEntry{PID: 10, Name: "chrome", CPUPercent: 18.4, MemBytes: 2 << 30}
		src.TopCPU[1] = collector.ProcessEntry{PID: 20, Name: "gopls", CPUPercent: 4.6, MemBytes: 512 << 20}
		src.TopMemCount = 1
		src.TopMem[0] = src.TopCPU[0]
		mb.Publish(&src)

		// Mutate producer scratch after Publish to confirm value isolation.
		src.TopCPU[0].Name = "mutated"
		src.TopCPU[0].CPUPercent = 99.0

		var dst collector.ProcessSnapshot
		seq, ok := mb.Consume(&dst)
		if !ok || seq != 1 {
			t.Fatalf("first Consume() = (%d, %v), want (1, true)", seq, ok)
		}
		cpus := dst.TopCPUSlice()
		if len(cpus) != 2 || cpus[0].Name != "chrome" || cpus[0].CPUPercent != 18.4 {
			t.Fatalf("unexpected TopCPU slice: %+v", cpus)
		}
		mems := dst.TopMemSlice()
		if len(mems) != 1 || mems[0].PID != 10 {
			t.Fatalf("unexpected TopMem slice: %+v", mems)
		}

		// Second Consume without a new publication reports idle.
		if seq2, ok2 := mb.Consume(&dst); ok2 || seq2 != 1 {
			t.Fatalf("second Consume() = (%d, %v), want (1, false)", seq2, ok2)
		}
	})

	t.Run("nil guards and rapid coalescing", func(t *testing.T) {
		t.Parallel()
		mb := collector.NewProcessMailbox()
		mb.Publish(nil)

		var dst collector.ProcessSnapshot
		if seq, ok := mb.Consume(&dst); ok || seq != 0 {
			t.Fatalf("Consume after Publish(nil) = (%d, %v), want (0, false)", seq, ok)
		}

		for i := range 4 {
			var s collector.ProcessSnapshot
			s.TopCPUCount = 1
			s.TopCPU[0] = collector.ProcessEntry{PID: int32(i + 1), Name: "p"}
			mb.Publish(&s)
		}

		if seq, ok := mb.Consume(nil); ok || seq != 4 {
			t.Fatalf("Consume(nil) = (%d, %v), want (4, false)", seq, ok)
		}

		seq, ok := mb.Consume(&dst)
		if !ok || seq != 4 || dst.TopCPU[0].PID != 4 {
			t.Fatalf("Consume(&dst) = (%d, %v, pid=%d), want (4, true, 4)", seq, ok, dst.TopCPU[0].PID)
		}
	})
}

func TestProcessMailbox_ConcurrentPublishConsume(t *testing.T) {
	t.Parallel()

	const totalTicks = 1500
	mb := collector.NewProcessMailbox()
	var producerDone atomic.Bool
	var wg sync.WaitGroup

	wg.Go(func() {
		var s collector.ProcessSnapshot
		s.TopCPUCount = 1
		s.TopMemCount = 1
		for i := uint64(1); i <= totalTicks; i++ {
			s.TopCPU[0] = collector.ProcessEntry{PID: int32(i), Name: "worker", CPUPercent: float32(i % 100), MemBytes: i * 1024}
			s.TopMem[0] = s.TopCPU[0]
			mb.Publish(&s)
		}
		producerDone.Store(true)
	})

	wg.Go(func() {
		var dst collector.ProcessSnapshot
		var lastSeq uint64
		for {
			done := producerDone.Load()
			seq, ok := mb.Consume(&dst)
			if ok {
				if seq <= lastSeq {
					t.Errorf("non-monotonic seq: got %d after %d", seq, lastSeq)
					return
				}
				lastSeq = seq
				pid := uint64(dst.TopCPU[0].PID)
				if dst.TopMem[0].MemBytes != pid*1024 {
					t.Errorf("torn ProcessSnapshot read: pid=%d mem=%d", pid, dst.TopMem[0].MemBytes)
					return
				}
			}
			if done && seq == totalTicks {
				return
			}
		}
	})

	wg.Wait()
}

func TestProcessMailbox_ZeroAllocs(t *testing.T) {
	mb := collector.NewProcessMailbox()
	var src collector.ProcessSnapshot
	src.TopCPUCount = 2
	src.TopCPU[0] = collector.ProcessEntry{PID: 101, Name: "chrome", CPUPercent: 18.4, MemBytes: 3 << 30}
	src.TopCPU[1] = collector.ProcessEntry{PID: 202, Name: "gopls", CPUPercent: 4.2, MemBytes: 600 << 20}
	src.TopMemCount = 2
	src.TopMem = src.TopCPU
	var dst collector.ProcessSnapshot

	allocs := testing.AllocsPerRun(1000, func() {
		mb.Publish(&src)
		_, _ = mb.Consume(&dst)
		_, _ = mb.Consume(&dst)
	})
	if allocs != 0 {
		t.Fatalf("ProcessMailbox Publish/Consume allocs = %v, want 0", allocs)
	}
}

func BenchmarkProcessMailbox_PublishConsume(b *testing.B) {
	mb := collector.NewProcessMailbox()
	var src collector.ProcessSnapshot
	src.TopCPUCount = collector.MaxTopProcesses
	src.TopMemCount = collector.MaxTopProcesses
	for i := range collector.MaxTopProcesses {
		src.TopCPU[i] = collector.ProcessEntry{PID: int32(100 + i), Name: "proc", CPUPercent: float32(20 - i), MemBytes: uint64(i+1) << 28}
		src.TopMem[i] = src.TopCPU[i]
	}
	var dst collector.ProcessSnapshot

	b.ReportAllocs()
	for b.Loop() {
		mb.Publish(&src)
		_, _ = mb.Consume(&dst)
	}
}

type stubProcessProvider struct {
	calls atomic.Int32
	mu    sync.Mutex
	snap  platform.TopProcessesSnapshot
	err   error
}

func (p *stubProcessProvider) SampleTopProcesses(ctx context.Context) (platform.TopProcessesSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return platform.TopProcessesSnapshot{}, err
	}
	n := p.calls.Add(1)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return platform.TopProcessesSnapshot{}, p.err
	}
	s := p.snap
	s.Timestamp = time.Now()
	if s.TopCPUCount == 0 {
		s.CPUReady = true
		s.TopCPUCount = 1
		s.TopCPU[0] = platform.ProcessInfo{PID: n, Name: "chrome", CPUPercent: 18.4, MemBytes: 2 << 30}
		s.TopMemCount = 1
		s.TopMem[0] = s.TopCPU[0]
	}
	return s, nil
}

func TestSampler_SynctestDemandGatedProcessSampling(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newMockRig()
		proc := &stubProcessProvider{}
		var procCallbacks atomic.Int32

		cfg := rig.newSamplerConfig(collector.NewSnapshotMailbox())
		cfg.Interval = time.Second
		cfg.Process = proc
		cfg.OnProcessSample = func(_ *collector.ProcessSnapshot) {
			procCallbacks.Add(1)
		}
		sampler := collector.NewSampler(cfg)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		var wg sync.WaitGroup
		wg.Go(func() {
			sampler.Run(ctx)
		})

		// Disabled by default: run 5 seconds + TriggerProcessSample -> ZERO calls.
		synctest.Wait()
		sampler.TriggerProcessSample()
		for range 5 {
			time.Sleep(time.Second)
			synctest.Wait()
		}
		if got := proc.calls.Load(); got != 0 {
			t.Fatalf("process provider calls while disabled = %d, want 0", got)
		}
		if got := procCallbacks.Load(); got != 0 {
			t.Fatalf("OnProcessSample calls while disabled = %d, want 0", got)
		}

		// Enable and trigger immediately: must sample immediately without waiting 2s.
		sampler.SetProcessSampling(true)
		sampler.TriggerProcessSample()
		synctest.Wait()
		if got := proc.calls.Load(); got != 1 {
			t.Fatalf("after immediate TriggerProcessSample calls = %d, want 1", got)
		}
		if got := procCallbacks.Load(); got != 1 {
			t.Fatalf("OnProcessSample after trigger = %d, want 1", got)
		}

		var procSnap collector.ProcessSnapshot
		seq, ok := sampler.ProcessMailbox().Consume(&procSnap)
		if !ok || seq != 1 || procSnap.TopCPUCount != 1 || procSnap.TopCPU[0].Name != "chrome" {
			t.Fatalf("ProcessMailbox.Consume() = (%d, %v, %+v), want seq=1 chrome", seq, ok, procSnap)
		}

		// Advance 1s: still < 2s cadence, so no second process sample yet.
		time.Sleep(time.Second)
		synctest.Wait()
		if got := proc.calls.Load(); got != 1 {
			t.Fatalf("after 1s (< 2s cadence) process calls = %d, want 1", got)
		}

		// Advance another 1s (total 2s): second process sample fires.
		time.Sleep(time.Second)
		synctest.Wait()
		if got := proc.calls.Load(); got != 2 {
			t.Fatalf("after 2s cadence process calls = %d, want 2", got)
		}
		if seq, ok := sampler.ProcessMailbox().Consume(&procSnap); !ok || seq != 2 {
			t.Fatalf("second ProcessMailbox.Consume() = (%d, %v), want (2, true)", seq, ok)
		}

		// Disable process sampling: zero further process calls even over 6 seconds.
		sampler.SetProcessSampling(false)
		sampler.TriggerProcessSample()
		synctest.Wait()
		for range 6 {
			time.Sleep(time.Second)
			synctest.Wait()
		}
		if got := proc.calls.Load(); got != 2 {
			t.Fatalf("process calls after disabling = %d, want 2", got)
		}

		// Provider error while enabled publishes Unavailable: true so the UI
		// displays an unavailable notice instead of hanging on loading forever,
		// then clears Unavailable on the next successful sample.
		proc.mu.Lock()
		proc.err = errors.New("access denied")
		proc.mu.Unlock()
		sampler.SetProcessSampling(true)
		sampler.TriggerProcessSample()
		synctest.Wait()
		if got := proc.calls.Load(); got != 3 {
			t.Fatalf("process calls on error trigger = %d, want 3", got)
		}
		if seq, ok := sampler.ProcessMailbox().Consume(&procSnap); !ok || seq != 3 || !procSnap.Unavailable {
			t.Fatalf("ProcessMailbox after error = (seq=%d, ok=%v, unavailable=%v), want (3, true, true)", seq, ok, procSnap.Unavailable)
		}

		proc.mu.Lock()
		proc.err = nil
		proc.mu.Unlock()
		time.Sleep(collector.DefaultProcessSampleInterval)
		synctest.Wait()
		if seq, ok := sampler.ProcessMailbox().Consume(&procSnap); !ok || seq != 4 || procSnap.Unavailable || !procSnap.CPUReady {
			t.Fatalf("ProcessMailbox after recovery = (seq=%d, ok=%v, unavailable=%v, cpuReady=%v), want (4, true, false, true)",
				seq, ok, procSnap.Unavailable, procSnap.CPUReady)
		}

		cancel()
		wg.Wait()
	})
}

type blockingProcessProvider struct {
	entered   chan struct{}
	cancelCnt atomic.Int32
}

func (b *blockingProcessProvider) SampleTopProcesses(ctx context.Context) (platform.TopProcessesSnapshot, error) {
	select {
	case b.entered <- struct{}{}:
	default:
	}
	<-ctx.Done()
	b.cancelCnt.Add(1)
	return platform.TopProcessesSnapshot{}, ctx.Err()
}

func TestSampler_SynctestSlowProcessScanDoesNotStall1HzAndCancels(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newMockRig()
		proc := &blockingProcessProvider{entered: make(chan struct{}, 4)}
		var coreSamples atomic.Int32
		var procSamples atomic.Int32

		cfg := rig.newSamplerConfig(collector.NewSnapshotMailbox())
		cfg.Interval = time.Second
		cfg.Process = proc
		cfg.ProcessInterval = 2 * time.Second
		cfg.ProcessTimeout = collector.DefaultProcessSampleTimeout
		cfg.OnSample = func(_ *collector.Snapshot) {
			coreSamples.Add(1)
		}
		cfg.OnProcessSample = func(_ *collector.ProcessSnapshot) {
			procSamples.Add(1)
		}
		sampler := collector.NewSampler(cfg)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		var wg sync.WaitGroup
		wg.Go(func() {
			sampler.Run(ctx)
		})

		// Startup core tick #1 at t=0.
		synctest.Wait()
		if got := coreSamples.Load(); got != 1 {
			t.Fatalf("startup coreSamples = %d, want 1", got)
		}

		// Enable process sampling and trigger immediately: blocking provider enters immediately.
		sampler.SetProcessSampling(true)
		sampler.TriggerProcessSample()
		<-proc.entered
		synctest.Wait()

		// Advance 1s while process scan is STILL blocked (timeout is 1500ms):
		// core 1 Hz metrics MUST tick on schedule without stalling!
		time.Sleep(time.Second)
		synctest.Wait()
		if got := coreSamples.Load(); got != 2 {
			t.Fatalf("coreSamples at t=1s during blocked process scan = %d, want 2", got)
		}
		if got := proc.cancelCnt.Load(); got != 0 {
			t.Fatalf("process scan canceled early at t=1s (timeout 1500ms)")
		}

		// Advance 500ms to hit 1500ms per-scan timeout: scan aborts and publishes Unavailable=true.
		time.Sleep(500 * time.Millisecond)
		synctest.Wait()
		if got := proc.cancelCnt.Load(); got != 1 {
			t.Fatalf("cancelCnt after 1500ms timeout = %d, want 1", got)
		}
		var ps collector.ProcessSnapshot
		if _, ok := sampler.ProcessMailbox().Consume(&ps); !ok || !ps.Unavailable {
			t.Fatalf("after timeout ProcessMailbox = (ok=%v, unavailable=%v), want (true, true)", ok, ps.Unavailable)
		}

		// Trigger a second blocked scan, then immediately call SetProcessSampling(false):
		// in-flight scanCtx MUST cancel immediately without publishing spurious Unavailable.
		sampler.TriggerProcessSample()
		<-proc.entered
		synctest.Wait()
		beforeDisablePub := procSamples.Load()
		sampler.SetProcessSampling(false)
		synctest.Wait()
		if got := proc.cancelCnt.Load(); got != 2 {
			t.Fatalf("SetProcessSampling(false) did not immediately cancel in-flight scan: cancelCnt = %d, want 2", got)
		}
		if got := procSamples.Load(); got != beforeDisablePub {
			t.Fatalf("SetProcessSampling(false) published spurious snapshot: %d -> %d", beforeDisablePub, got)
		}

		cancel()
		wg.Wait()
	})
}

type gpuFilterCloserProcessProvider struct {
	mu         sync.Mutex
	filterIDs  []string
	closeCount int
	snap       platform.TopProcessesSnapshot
}

func (p *gpuFilterCloserProcessProvider) SampleTopProcesses(ctx context.Context) (platform.TopProcessesSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return platform.TopProcessesSnapshot{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.snap
	s.Timestamp = time.Now()
	return s, nil
}

func (p *gpuFilterCloserProcessProvider) SetGPUAdapterID(id string) {
	p.mu.Lock()
	p.filterIDs = append(p.filterIDs, id)
	p.mu.Unlock()
}

func (p *gpuFilterCloserProcessProvider) Close() error {
	p.mu.Lock()
	p.closeCount++
	p.mu.Unlock()
	return nil
}

func TestSampler_ForwardsGPUFilterAndClosesProcessSampler(t *testing.T) {
	t.Parallel()

	rig := newMockRig()
	gpuReader := &stubGPUReader{
		adapters: []platform.GPUAdapterStatus{
			{ID: "0x0000000000012345", Name: "RTX 4070", UtilPercent: 30, VRAMTotalBytes: 12 << 30, IsDiscrete: true, Valid: true},
			{ID: "0x000000000000beef", Name: "Intel UHD", UtilPercent: 5, VRAMTotalBytes: 128 << 20, IsDiscrete: false, Valid: true},
		},
	}
	proc := &gpuFilterCloserProcessProvider{
		snap: platform.TopProcessesSnapshot{
			CPUReady:     true,
			GPUSupported: true,
			TopGPUCount:  2,
			TopGPU: [platform.MaxTopProcesses]platform.ProcessInfo{
				{PID: 42, Name: "game.exe", VRAMBytes: 3 << 30},
				{PID: 10, Name: "dwm.exe", VRAMBytes: 512 << 20},
			},
		},
	}

	cfg := rig.newSamplerConfig(collector.NewSnapshotMailbox())
	cfg.GPU = collector.NewGPUProbeWithDemandGating(gpuReader, false)
	cfg.Process = proc
	sampler := collector.NewSampler(cfg)

	if _, err := sampler.CollectOnce(t.Context()); err != nil {
		t.Fatalf("CollectOnce() error = %v", err)
	}
	// Active auto GPU (dGPU) forwarded to process sampler.
	proc.mu.Lock()
	gotIDs := append([]string(nil), proc.filterIDs...)
	proc.mu.Unlock()
	if len(gotIDs) != 1 || gotIDs[0] != "0x0000000000012345" {
		t.Fatalf("filterIDs after initial CollectOnce = %v, want [0x0000000000012345]", gotIDs)
	}

	// Pinning integrated GPU immediately updates process filter.
	sampler.SetPinnedGPU("0x000000000000beef")
	// Switching back to Auto restores auto dGPU filter immediately.
	sampler.SetPinnedGPU("")

	proc.mu.Lock()
	gotIDs = append([]string(nil), proc.filterIDs...)
	proc.mu.Unlock()
	wantIDs := []string{"0x0000000000012345", "0x000000000000beef", "0x0000000000012345"}
	if len(gotIDs) != len(wantIDs) {
		t.Fatalf("filterIDs = %v, want %v", gotIDs, wantIDs)
	}
	for i := range wantIDs {
		if gotIDs[i] != wantIDs[i] {
			t.Fatalf("filterIDs = %v, want %v", gotIDs, wantIDs)
		}
	}

	// Verify TopGPU propagation through ProcessMailbox.
	ctx, cancel := context.WithCancel(t.Context())
	sampler.SetProcessSampling(true)
	doneCh := make(chan struct{})
	cfg2 := rig.newSamplerConfig(collector.NewSnapshotMailbox())
	cfg2.GPU = collector.NewGPUProbeWithDemandGating(gpuReader, false)
	cfg2.Process = proc
	cfg2.OnProcessSample = func(_ *collector.ProcessSnapshot) {
		select {
		case doneCh <- struct{}{}:
		default:
		}
	}
	sampler2 := collector.NewSampler(cfg2)
	sampler2.SetProcessSampling(true)
	var wg sync.WaitGroup
	wg.Go(func() { sampler2.Run(ctx) })
	<-doneCh
	var ps collector.ProcessSnapshot
	if _, ok := sampler2.ProcessMailbox().Consume(&ps); !ok || !ps.GPUSupported || len(ps.TopGPUSlice()) != 2 {
		t.Fatalf("ProcessMailbox TopGPU = (supported=%v len=%d), want (true, 2)", ps.GPUSupported, len(ps.TopGPUSlice()))
	}
	if ps.TopGPUSlice()[0].Name != "game.exe" || ps.TopGPUSlice()[0].VRAMBytes != 3<<30 {
		t.Fatalf("TopGPU[0] = %+v, want game.exe 3 GiB", ps.TopGPUSlice()[0])
	}
	cancel()
	wg.Wait()

	// Sampler.Close closes process sampler exactly once (idempotent).
	if err := sampler.Close(); err != nil {
		t.Fatalf("first Close() error = %v", err)
	}
	if err := sampler.Close(); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}
	proc.mu.Lock()
	closes := proc.closeCount
	proc.mu.Unlock()
	if closes != 1 {
		t.Fatalf("process sampler closeCount = %d, want 1", closes)
	}
}
