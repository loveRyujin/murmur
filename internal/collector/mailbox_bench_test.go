package collector_test

import (
	"testing"

	"murmur/internal/collector"
)

func BenchmarkSnapshotMailbox_Publish(b *testing.B) {
	mb := collector.NewSnapshotMailbox()
	var src collector.Snapshot
	src.CPU.SetCores([]float32{12.5, 25.0, 50.0, 75.0})
	src.Network.InterfaceName = "eth0"
	b.ReportAllocs()

	for b.Loop() {
		mb.Publish(&src)
	}
}

func BenchmarkSnapshotMailbox_PublishAndConsume(b *testing.B) {
	mb := collector.NewSnapshotMailbox()
	var src collector.Snapshot
	src.CPU.SetCores([]float32{12.5, 25.0, 50.0, 75.0})
	src.Network.InterfaceName = "eth0"
	var dst collector.Snapshot
	b.ReportAllocs()

	for b.Loop() {
		mb.Publish(&src)
		_, _ = mb.Consume(&dst)
	}
}

func BenchmarkSnapshotMailbox_ConsumeIdle(b *testing.B) {
	mb := collector.NewSnapshotMailbox()
	var src collector.Snapshot
	mb.Publish(&src)
	var dst collector.Snapshot
	_, _ = mb.Consume(&dst)
	b.ReportAllocs()

	for b.Loop() {
		_, _ = mb.Consume(&dst)
	}
}
