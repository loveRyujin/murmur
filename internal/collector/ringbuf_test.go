package collector_test

import (
	"math"
	"slices"
	"testing"

	"murmur/internal/collector"
)

func TestNewRingBuffer(t *testing.T) {
	t.Parallel()

	rb := collector.NewRingBuffer()
	if rb.Cap() != collector.HistoryPoints {
		t.Fatalf("Cap() = %d, want %d", rb.Cap(), collector.HistoryPoints)
	}
	if rb.Len() != 0 {
		t.Fatalf("Len() = %d, want 0", rb.Len())
	}
	if rb.Version() != 0 {
		t.Fatalf("Version() = %d, want 0", rb.Version())
	}
	if _, ok := rb.Latest(); ok {
		t.Fatal("Latest() reported ok on empty RingBuffer")
	}
	if got := len(rb.Values()); got != collector.HistoryPoints {
		t.Fatalf("len(Values()) = %d, want %d", got, collector.HistoryPoints)
	}
}

func TestRingBuffer_ZeroValueAndSeries(t *testing.T) {
	t.Parallel()

	var rb collector.RingBuffer
	s1 := rb.Series()
	if len(s1) != 1 || len(s1[0]) != collector.HistoryPoints {
		t.Fatalf("Series() shape = [%d][%d], want [1][%d]", len(s1), len(s1[0]), collector.HistoryPoints)
	}

	vals := rb.Values()
	if &s1[0][0] != &vals[0] {
		t.Fatal("Series()[0] does not point to Values() backing array")
	}

	rb.Push(33.5)
	if got := s1[0][collector.HistoryPoints-1]; got != 33.5 {
		t.Fatalf("bound Series()[0] tail = %v, want 33.5", got)
	}

	s2 := rb.Series()
	if &s1[0] != &s2[0] || &s2[0][0] != &vals[0] {
		t.Fatal("repeated Series() calls did not reuse pre-allocated series descriptor")
	}
}

func TestRingBuffer_Version(t *testing.T) {
	t.Parallel()

	var rb collector.RingBuffer
	if got := rb.Version(); got != 0 {
		t.Fatalf("initial Version() = %d, want 0", got)
	}

	// Reset on an empty buffer still bumps version so chart caches invalidate.
	rb.Reset()
	if got := rb.Version(); got != 1 {
		t.Fatalf("Version() after empty Reset() = %d, want 1", got)
	}

	const pushes = collector.HistoryPoints + 10
	for i := range pushes {
		rb.Push(float32(i))
		want := uint32(2 + i)
		if got := rb.Version(); got != want {
			t.Fatalf("Version() after push %d = %d, want %d", i+1, got, want)
		}
	}

	beforeReset := rb.Version()
	rb.Reset()
	if got := rb.Version(); got != beforeReset+1 {
		t.Fatalf("Version() after populated Reset() = %d, want %d", got, beforeReset+1)
	}
}

func TestRingBuffer_PushAndRollingWindow(t *testing.T) {
	t.Parallel()

	t.Run("partial fill right-aligns active values and left-pads zeros", func(t *testing.T) {
		t.Parallel()
		rb := collector.NewRingBuffer()
		rb.Push(10)
		rb.Push(20)
		rb.Push(30)

		if rb.Len() != 3 {
			t.Fatalf("Len() = %d, want 3", rb.Len())
		}
		if !slices.Equal(rb.ActiveValues(), []float32{10, 20, 30}) {
			t.Fatalf("ActiveValues() = %v, want [10 20 30]", rb.ActiveValues())
		}
		vals := rb.Values()
		for i := range collector.HistoryPoints - 3 {
			if vals[i] != 0 {
				t.Fatalf("Values()[%d] = %v, want leading 0", i, vals[i])
			}
		}
		if !slices.Equal(vals[collector.HistoryPoints-3:], []float32{10, 20, 30}) {
			t.Fatalf("Values() tail = %v, want [10 20 30]", vals[collector.HistoryPoints-3:])
		}
	})

	t.Run("overflow evicts oldest samples in fifo order", func(t *testing.T) {
		t.Parallel()
		rb := collector.NewRingBuffer()
		const totalPushed = collector.HistoryPoints + 25
		for i := range totalPushed {
			rb.Push(float32(i + 1))
		}

		if rb.Len() != collector.HistoryPoints {
			t.Fatalf("Len() = %d, want %d", rb.Len(), collector.HistoryPoints)
		}
		vals := rb.Values()
		for i := range collector.HistoryPoints {
			want := float32(26 + i)
			if vals[i] != want {
				t.Fatalf("Values()[%d] = %v, want %v", i, vals[i], want)
			}
		}
		latest, ok := rb.Latest()
		if !ok || latest != float32(totalPushed) {
			t.Fatalf("Latest() = (%v, %v), want (%v, true)", latest, ok, totalPushed)
		}
	})

	t.Run("non-finite samples sanitize to positive zero", func(t *testing.T) {
		t.Parallel()
		rb := collector.NewRingBuffer()
		rb.Push(float32(math.NaN()))
		rb.Push(float32(math.Inf(1)))
		rb.Push(float32(math.Inf(-1)))
		rb.Push(float32(math.Copysign(0, -1)))

		for i, v := range rb.ActiveValues() {
			if v != 0 || math.Signbit(float64(v)) {
				t.Fatalf("ActiveValues()[%d] = %v (signbit=%v), want +0", i, v, math.Signbit(float64(v)))
			}
		}
	})
}

func TestRingBuffer_MinMaxAndReset(t *testing.T) {
	t.Parallel()

	t.Run("empty positive and reset behavior", func(t *testing.T) {
		t.Parallel()
		rb := collector.NewRingBuffer()
		if minV, maxV := rb.MinMax(); minV != 0 || maxV != 0 {
			t.Fatalf("empty MinMax() = (%v, %v), want (0, 0)", minV, maxV)
		}

		series := rb.Series()
		for _, v := range []float32{45.0, 12.5, 88.0, 31.0} {
			rb.Push(v)
		}
		if minV, maxV := rb.MinMax(); minV != 12.5 || maxV != 88.0 {
			t.Fatalf("MinMax() = (%v, %v), want (12.5, 88.0)", minV, maxV)
		}

		rb.Reset()
		if rb.Len() != 0 {
			t.Fatalf("Len() after Reset() = %d, want 0", rb.Len())
		}
		if _, ok := rb.Latest(); ok {
			t.Fatal("Latest() ok = true after Reset(), want false")
		}
		for i, v := range series[0] {
			if v != 0 {
				t.Fatalf("Series()[0][%d] after Reset() = %v, want 0", i, v)
			}
		}

		// Verify previously bound Series() slice still observes new pushes after Reset().
		rb.Push(77.0)
		if got := series[0][collector.HistoryPoints-1]; got != 77.0 {
			t.Fatalf("bound Series()[0] tail after Reset+Push = %v, want 77.0", got)
		}
	})

	t.Run("all-negative and mixed-sign MinMax", func(t *testing.T) {
		t.Parallel()
		rb := collector.NewRingBuffer()
		for _, v := range []float32{-42.5, -10.0, -88.25, -19.0} {
			rb.Push(v)
		}
		if minV, maxV := rb.MinMax(); minV != -88.25 || maxV != -10.0 {
			t.Fatalf("all-negative MinMax() = (%v, %v), want (-88.25, -10.0)", minV, maxV)
		}

		rb.Reset()
		for _, v := range []float32{-15.5, 0, 24.25} {
			rb.Push(v)
		}
		if minV, maxV := rb.MinMax(); minV != -15.5 || maxV != 24.25 {
			t.Fatalf("mixed-sign MinMax() = (%v, %v), want (-15.5, 24.25)", minV, maxV)
		}
	})
}

func TestRingBuffer_ZeroAllocsSteadyState(t *testing.T) {
	rb := collector.NewRingBuffer()
	series := rb.Series()

	allocs := testing.AllocsPerRun(1000, func() {
		rb.Push(54.3)
		_ = rb.Version()
		_ = rb.Series()
		_ = rb.Values()
		_ = rb.ActiveValues()
		_, _ = rb.Latest()
		_, _ = rb.MinMax()
		_ = series[0][collector.HistoryPoints-1]
	})
	if allocs != 0 {
		t.Fatalf("steady-state RingBuffer operations allocated %v times/op, want 0", allocs)
	}
}
