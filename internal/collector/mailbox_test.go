package collector_test

import (
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"murmur/internal/collector"
)

func TestSnapshotMailbox_PublishAndConsume(t *testing.T) {
	t.Parallel()

	t.Run("empty mailbox returns zero seq and false", func(t *testing.T) {
		t.Parallel()
		var mb collector.SnapshotMailbox
		var dst collector.Snapshot
		dst.Uptime = 99 * time.Second

		seq, ok := mb.Consume(&dst)
		if ok || seq != 0 {
			t.Fatalf("Consume() on empty = (%d, %v), want (0, false)", seq, ok)
		}
		if dst.Uptime != 99*time.Second {
			t.Fatalf("dst mutated on empty Consume: got %v, want 99s", dst.Uptime)
		}
	})

	t.Run("publish consume and idle wakeup deduplication", func(t *testing.T) {
		t.Parallel()
		mb := collector.NewSnapshotMailbox()

		var src collector.Snapshot
		src.Uptime = 10 * time.Minute
		src.CPU.TotalPercent = 37.5
		src.CPU.SetCores([]float32{20, 40, 60})
		src.Network.InterfaceName = "en0"
		src.Network.LocalIP = netip.MustParseAddr("10.0.0.8")
		mb.Publish(&src)

		// Mutating producer scratch after Publish must not leak into mailbox.
		src.CPU.SetCores([]float32{99, 99, 99})
		src.Network.InterfaceName = "mutated"

		var dst collector.Snapshot
		seq, ok := mb.Consume(&dst)
		if !ok || seq != 1 {
			t.Fatalf("first Consume() = (%d, %v), want (1, true)", seq, ok)
		}
		if dst.CPU.TotalPercent != 37.5 || !slices.Equal(dst.CPU.Cores(), []float32{20, 40, 60}) {
			t.Fatalf("unexpected CPU payload: total=%v cores=%v", dst.CPU.TotalPercent, dst.CPU.Cores())
		}
		if dst.Network.InterfaceName != "en0" {
			t.Fatalf("InterfaceName = %q, want %q", dst.Network.InterfaceName, "en0")
		}

		// Spurious OnWake before next sampler tick must report (1, false).
		dst.CPU.TotalPercent = 12.0
		seq, ok = mb.Consume(&dst)
		if ok || seq != 1 {
			t.Fatalf("second Consume() without new publish = (%d, %v), want (1, false)", seq, ok)
		}
		if dst.CPU.TotalPercent != 12.0 {
			t.Fatalf("dst overwritten on idle Consume: got %v, want 12.0", dst.CPU.TotalPercent)
		}
	})

	t.Run("coalesces rapid publications and guards nil pointers", func(t *testing.T) {
		t.Parallel()
		mb := collector.NewSnapshotMailbox()

		mb.Publish(nil)
		var dst collector.Snapshot
		if seq, ok := mb.Consume(&dst); ok || seq != 0 {
			t.Fatalf("after Publish(nil), Consume() = (%d, %v), want (0, false)", seq, ok)
		}

		for i := range 3 {
			var s collector.Snapshot
			s.Memory.UsedBytes = uint64(i + 1)
			mb.Publish(&s)
		}

		// Nil dst must not swallow pending sequence 3.
		if seq, ok := mb.Consume(nil); ok || seq != 3 {
			t.Fatalf("Consume(nil) = (%d, %v), want (3, false)", seq, ok)
		}

		seq, ok := mb.Consume(&dst)
		if !ok || seq != 3 {
			t.Fatalf("Consume(&dst) = (%d, %v), want (3, true)", seq, ok)
		}
		if dst.Memory.UsedBytes != 3 {
			t.Fatalf("UsedBytes = %d, want 3", dst.Memory.UsedBytes)
		}
	})
}

func TestSnapshotMailbox_ConcurrentPublishConsume(t *testing.T) {
	t.Parallel()

	const totalTicks = 2000
	mb := collector.NewSnapshotMailbox()
	var producerDone atomic.Bool
	var wg sync.WaitGroup

	wg.Go(func() {
		var s collector.Snapshot
		s.Network.LocalIP = netip.MustParseAddr("192.168.1.10")
		s.Network.InterfaceName = "eth0"
		for i := uint64(1); i <= totalTicks; i++ {
			s.Network.TotalSentBytes = i
			s.Network.TotalRecvBytes = i * 7
			s.CPU.PerCore[0] = float32(i % 100)
			s.CPU.CoreCount = 1
			s.CPU.LogicalCoreCount = 1
			mb.Publish(&s)
		}
		producerDone.Store(true)
	})

	wg.Go(func() {
		var dst collector.Snapshot
		var lastSeq uint64
		for {
			done := producerDone.Load()
			seq, ok := mb.Consume(&dst)
			if ok {
				if seq <= lastSeq {
					t.Errorf("non-monotonic sequence: got %d after %d", seq, lastSeq)
					return
				}
				lastSeq = seq
				sent := dst.Network.TotalSentBytes
				if dst.Network.TotalRecvBytes != sent*7 {
					t.Errorf("torn NetworkMetrics read: sent=%d recv=%d", sent, dst.Network.TotalRecvBytes)
					return
				}
				if dst.CPU.PerCore[0] != float32(sent%100) {
					t.Errorf("torn CPUMetrics read: sent=%d core0=%v", sent, dst.CPU.PerCore[0])
					return
				}
			}
			if done && seq == totalTicks {
				return
			}
		}
	})

	wg.Wait()

	var final collector.Snapshot
	if seq, ok := mb.Consume(&final); ok || seq != totalTicks {
		t.Fatalf("post-drain Consume() = (%d, %v), want (%d, false)", seq, ok, totalTicks)
	}
}

func TestSnapshotMailbox_ZeroAllocs(t *testing.T) {
	mb := collector.NewSnapshotMailbox()
	var src collector.Snapshot
	src.CPU.SetCores([]float32{15.5, 42.0, 73.2, 88.1})
	src.Network.InterfaceName = "en0"
	var dst collector.Snapshot

	allocs := testing.AllocsPerRun(1000, func() {
		mb.Publish(&src)
		_, _ = mb.Consume(&dst)
		_, _ = mb.Consume(&dst)
	})
	if allocs != 0 {
		t.Fatalf("SnapshotMailbox Publish/Consume allocs = %v, want 0", allocs)
	}
}
