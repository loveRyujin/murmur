package theme_test

import (
	"math"
	"testing"
	"time"

	"murmur/internal/ui/theme"
)

func BenchmarkAppendPercent(b *testing.B) {
	var buf theme.Scratch
	b.ReportAllocs()
	for b.Loop() {
		_ = theme.AppendPercent(buf[:0], 42.5, 1)
	}
}

func BenchmarkAppendBytes(b *testing.B) {
	var buf theme.Scratch
	used := uint64(math.Round(14.2 * float64(gib)))
	b.ReportAllocs()
	for b.Loop() {
		_ = theme.AppendBytes(buf[:0], used)
	}
}

func BenchmarkAppendByteRatio(b *testing.B) {
	var buf theme.Scratch
	used := uint64(math.Round(14.2 * float64(gib)))
	const total = 32 * gib
	b.ReportAllocs()
	for b.Loop() {
		_ = theme.AppendByteRatio(buf[:0], used, total)
	}
}

func BenchmarkAppendRate(b *testing.B) {
	var buf theme.Scratch
	rate := 12.4 * float64(mib)
	b.ReportAllocs()
	for b.Loop() {
		_ = theme.AppendRate(buf[:0], rate)
	}
}

func BenchmarkAppendUptime(b *testing.B) {
	var buf theme.Scratch
	const d = 3*24*time.Hour + 4*time.Hour + 12*time.Minute
	b.ReportAllocs()
	for b.Loop() {
		_ = theme.AppendUptime(buf[:0], d)
	}
}

func BenchmarkSteadyStateTickStrings(b *testing.B) {
	var s theme.Scratch
	used := uint64(math.Round(14.2 * float64(gib)))
	const (
		total  = 32 * gib
		uptime = 3*24*time.Hour + 4*time.Hour + 12*time.Minute
	)
	cpuText := theme.FormatPercent(18, 0)
	memText := theme.FormatByteRatio(used, total)
	upText := theme.FormatRate(0)
	downText := theme.FormatRate(0)
	uptimeText := theme.FormatUptime(uptime)

	b.ReportAllocs()
	for b.Loop() {
		cpuText = theme.StringIfChanged(cpuText, s.Percent(18, 0))
		memText = theme.StringIfChanged(memText, s.ByteRatio(used, total))
		upText = theme.StringIfChanged(upText, s.Rate(0))
		downText = theme.StringIfChanged(downText, s.Rate(0))
		uptimeText = theme.StringIfChanged(uptimeText, s.Uptime(uptime+25*time.Second))
	}
	_, _, _, _, _ = cpuText, memText, upText, downText, uptimeText
}
