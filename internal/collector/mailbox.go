package collector

import "sync"

// SnapshotMailbox provides a thread-safe, zero-allocation single-slot handoff
// between the background metrics sampler and the Viva UI main thread.
//
// Typical steady-state 1 Hz flow:
//  1. The background sampler populates a reusable [Snapshot], calls
//     [SnapshotMailbox.Publish], and wakes the UI via Viva's
//     Invalidator.Invalidate().
//  2. On the UI main thread inside Config.OnWake, the consumer calls
//     [SnapshotMailbox.Consume] into its own [Snapshot] value, avoiding the
//     closure + ~720 B heap escape incurred by Invalidator.Post(func()).
//
// Its zero value is ready to use. Do not copy a SnapshotMailbox after first use.
type SnapshotMailbox struct {
	mu       sync.Mutex
	latest   Snapshot
	seq      uint64
	consumed uint64
}

// NewSnapshotMailbox returns an empty, ready-to-use [SnapshotMailbox].
func NewSnapshotMailbox() *SnapshotMailbox {
	return &SnapshotMailbox{}
}

// Publish stores a value copy of *src as the latest reading and increments the
// monotonic publication sequence number. Rapid publications before the UI
// thread wakes coalesce cleanly into the newest snapshot without allocating or
// blocking the sampler.
//
// Passing a nil src is a no-op.
func (m *SnapshotMailbox) Publish(src *Snapshot) {
	if src == nil {
		return
	}
	m.mu.Lock()
	m.latest = *src
	m.seq++
	m.mu.Unlock()
}

// Consume copies the newest unconsumed snapshot into *dst, records its sequence
// number as consumed, and returns (seq, true). If no snapshot has ever been
// published, no new snapshot has arrived since the previous Consume, or dst is
// nil, Consume leaves *dst untouched and returns (seq, false).
func (m *SnapshotMailbox) Consume(dst *Snapshot) (seq uint64, ok bool) {
	m.mu.Lock()
	seq = m.seq
	if dst == nil || seq == 0 || seq == m.consumed {
		m.mu.Unlock()
		return seq, false
	}
	*dst = m.latest
	m.consumed = seq
	m.mu.Unlock()
	return seq, true
}
