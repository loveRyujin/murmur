package collector

import "sync"

// ProcessMailbox provides a thread-safe, zero-allocation single-slot handoff
// for demand-gated [ProcessSnapshot] updates between the background sampler and
// the Viva UI main thread.
//
// Its zero value is ready to use. Do not copy a ProcessMailbox after first use.
type ProcessMailbox struct {
	mu       sync.Mutex
	latest   ProcessSnapshot
	seq      uint64
	consumed uint64
}

// NewProcessMailbox returns an empty, ready-to-use [ProcessMailbox].
func NewProcessMailbox() *ProcessMailbox {
	return &ProcessMailbox{}
}

// Publish stores a value copy of *src as the latest top-process reading and
// increments the monotonic publication sequence number. Passing a nil src is a
// no-op.
func (m *ProcessMailbox) Publish(src *ProcessSnapshot) {
	if src == nil {
		return
	}
	m.mu.Lock()
	m.latest = *src
	m.seq++
	m.mu.Unlock()
}

// Consume copies the newest unconsumed process snapshot into *dst, records its
// sequence number as consumed, and returns (seq, true). If no snapshot has ever
// been published, no new snapshot has arrived since the previous Consume, or
// dst is nil, Consume leaves *dst untouched and returns (seq, false).
func (m *ProcessMailbox) Consume(dst *ProcessSnapshot) (seq uint64, ok bool) {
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
