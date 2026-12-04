package collector

import "math"

// HistoryPoints is the fixed number of rolling samples retained by [RingBuffer]
// (60 seconds at the default 1 Hz sampling interval).
const HistoryPoints = 60

// noCopy may be embedded into structs that must not be copied after first use.
// go vet's copylocks analyzer flags value copies of types containing noCopy.
type noCopy struct{}

func (*noCopy) Lock()   {}
func (*noCopy) Unlock() {}

// RingBuffer maintains a fixed-capacity, contiguous sliding window of float32
// samples ([HistoryPoints]float32) designed for zero-allocation Viva chart
// rendering.
//
// RingBuffer is single-writer and NOT safe for concurrent use; own, mutate, and
// read it exclusively on the Viva UI main thread. Its zero value is ready to
// use. Do not copy a RingBuffer by value after first use.
type RingBuffer struct {
	noCopy  noCopy
	view    [HistoryPoints]float32
	series  [1][]float32
	count   int
	version uint32
}

// NewRingBuffer returns an initialized [RingBuffer] with its single-series
// chart descriptor pre-bound to its contiguous backing array.
func NewRingBuffer() *RingBuffer {
	b := &RingBuffer{}
	b.series[0] = b.view[:]
	return b
}

// Push appends val to the right edge of the rolling window, shifting older
// samples left in place without heap allocations and incrementing
// [RingBuffer.Version]. Non-finite values (NaN, ±Inf) and -0.0 are normalized
// to +0.
func (b *RingBuffer) Push(val float32) {
	f := float64(val)
	if math.IsNaN(f) || math.IsInf(f, 0) || val == 0 {
		val = 0
	}
	copy(b.view[:HistoryPoints-1], b.view[1:])
	b.view[HistoryPoints-1] = val
	if b.count < HistoryPoints {
		b.count++
	}
	b.version++
}

// Version returns a monotonic change counter incremented on every
// [RingBuffer.Push] and [RingBuffer.Reset]. Assign it directly to Viva's
// AreaChart.Version so cached axis labels and tooltips invalidate whenever the
// in-place backing array mutates.
func (b *RingBuffer) Version() uint32 {
	return b.version
}

// Values returns the full [HistoryPoints]-element contiguous slice in
// chronological order (oldest at index 0, newest at index HistoryPoints-1).
// Prior to filling, leading slots contain 0.
func (b *RingBuffer) Values() []float32 {
	return b.view[:]
}

// Series returns a pre-allocated single-series [][]float32 view suitable for
// assigning directly to Viva's AreaChart.Values without allocating. It
// unconditionally binds b.series[0] to b.view[:] so the returned slice always
// addresses b's own backing array.
func (b *RingBuffer) Series() [][]float32 {
	b.series[0] = b.view[:]
	return b.series[:]
}

// ActiveValues returns only the samples pushed since creation or the last
// [RingBuffer.Reset], up to [HistoryPoints] elements in chronological order.
func (b *RingBuffer) ActiveValues() []float32 {
	n := min(b.count, HistoryPoints)
	return b.view[HistoryPoints-n:]
}

// Latest returns the most recently pushed sample and true, or (0, false) if no
// samples have been recorded.
func (b *RingBuffer) Latest() (float32, bool) {
	if b.count <= 0 {
		return 0, false
	}
	return b.view[HistoryPoints-1], true
}

// MinMax returns the minimum and maximum values across all active samples, or
// (0, 0) when empty.
func (b *RingBuffer) MinMax() (minVal, maxVal float32) {
	active := b.ActiveValues()
	if len(active) == 0 {
		return 0, 0
	}
	minVal = active[0]
	maxVal = active[0]
	for _, v := range active[1:] {
		minVal = min(minVal, v)
		maxVal = max(maxVal, v)
	}
	return minVal, maxVal
}

// Len returns the number of active samples currently stored in [0, HistoryPoints].
func (b *RingBuffer) Len() int {
	return min(b.count, HistoryPoints)
}

// Cap returns the fixed sample capacity ([HistoryPoints]).
func (b *RingBuffer) Cap() int {
	return HistoryPoints
}

// Reset zeroes all stored samples, resets [RingBuffer.Len] to 0, and increments
// [RingBuffer.Version] while preserving the slice header bound by
// [RingBuffer.Series].
func (b *RingBuffer) Reset() {
	clear(b.view[:])
	b.count = 0
	b.version++
}
