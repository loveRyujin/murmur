package collector_test

import (
	"testing"

	"murmur/internal/collector"
)

func BenchmarkRingBuffer_Push(b *testing.B) {
	rb := collector.NewRingBuffer()
	b.ReportAllocs()

	var sample float32 = 42.5
	for b.Loop() {
		rb.Push(sample)
	}
}

func BenchmarkRingBuffer_PushAndReadSeries(b *testing.B) {
	rb := collector.NewRingBuffer()
	for i := range collector.HistoryPoints {
		rb.Push(float32(i))
	}
	b.ReportAllocs()

	for b.Loop() {
		rb.Push(65.2)
		_ = rb.Version()
		s := rb.Series()
		_, _ = rb.MinMax()
		_ = s[0][collector.HistoryPoints-1]
	}
}
