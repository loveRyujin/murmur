package theme_test

import (
	"math"
	"testing"
	"time"
	"unsafe"

	"murmur/internal/model"
	"murmur/internal/ui/theme"
)

const (
	kib = uint64(1) << 10
	mib = uint64(1) << 20
	gib = uint64(1) << 30
	tib = uint64(1) << 40
	pib = uint64(1) << 50
	eib = uint64(1) << 60
)

func TestScratchAndStringIfChanged(t *testing.T) {
	t.Parallel()

	var s theme.Scratch
	if got := string(s.Percent(42.5, 1)); got != "42.5%" {
		t.Fatalf("Scratch.Percent = %q, want %q", got, "42.5%")
	}
	if got := string(s.Bytes(512)); got != "512 B" {
		t.Fatalf("Scratch.Bytes = %q, want %q", got, "512 B")
	}
	if got := string(s.ByteRatio(16*gib, 32*gib)); got != "16.0 / 32.0 GB" {
		t.Fatalf("Scratch.ByteRatio = %q, want %q", got, "16.0 / 32.0 GB")
	}
	if got := string(s.Rate(840 * float64(kib))); got != "840 KB/s" {
		t.Fatalf("Scratch.Rate = %q, want %q", got, "840 KB/s")
	}
	if got := string(s.Uptime(45 * time.Minute)); got != "45m" {
		t.Fatalf("Scratch.Uptime = %q, want %q", got, "45m")
	}

	prev := theme.FormatUptime(3*24*time.Hour + 4*time.Hour + 12*time.Minute)
	same := theme.StringIfChanged(prev, s.Uptime(3*24*time.Hour+4*time.Hour+12*time.Minute+30*time.Second))
	if unsafe.StringData(same) != unsafe.StringData(prev) {
		t.Fatal("StringIfChanged allocated a new string when content was unchanged")
	}

	changed := theme.StringIfChanged(prev, s.Uptime(3*24*time.Hour+4*time.Hour+13*time.Minute))
	if changed != "3d 04h 13m" {
		t.Fatalf("StringIfChanged same-len diff = %q, want %q", changed, "3d 04h 13m")
	}

	diffLen := theme.StringIfChanged(prev, s.Uptime(45*time.Minute))
	if diffLen != "45m" {
		t.Fatalf("StringIfChanged diff-len = %q, want %q", diffLen, "45m")
	}

	// Verify all Append* functions preserve existing prefix bytes and accept nil dst.
	if got := string(theme.AppendBytes([]byte("ram="), 512)); got != "ram=512 B" {
		t.Fatalf("AppendBytes with prefix = %q, want %q", got, "ram=512 B")
	}
	if got := string(theme.AppendByteRatio([]byte("mem="), 16*gib, 32*gib)); got != "mem=16.0 / 32.0 GB" {
		t.Fatalf("AppendByteRatio with prefix = %q, want %q", got, "mem=16.0 / 32.0 GB")
	}
	if got := string(theme.AppendRate(nil, 0)); got != "0 B/s" {
		t.Fatalf("AppendRate(nil, 0) = %q, want %q", got, "0 B/s")
	}
	if got := string(theme.AppendUptime([]byte("up "), 4*time.Hour+12*time.Minute)); got != "up 4h 12m" {
		t.Fatalf("AppendUptime with prefix = %q, want %q", got, "up 4h 12m")
	}
}

func TestAppendAndFormatPercent(t *testing.T) {
	t.Parallel()

	negZero := float32(math.Copysign(0, -1))
	tests := []struct {
		name     string
		pct      float32
		decimals int
		want     string
	}{
		{name: "integer percent", pct: 42, decimals: 0, want: "42%"},
		{name: "half-away midpoint integer 42.5", pct: 42.5, decimals: 0, want: "43%"},
		{name: "half-away midpoint integer 43.5", pct: 43.5, decimals: 0, want: "44%"},
		{name: "one decimal percent", pct: 42.5, decimals: 1, want: "42.5%"},
		{name: "half-away one decimal 12.25", pct: 12.25, decimals: 1, want: "12.3%"},
		{name: "two decimals percent", pct: 7.25, decimals: 2, want: "7.25%"},
		{name: "leading fractional zeros padded", pct: 7.05, decimals: 2, want: "7.05%"},
		{name: "three leading fractional zeros", pct: 0, decimals: 3, want: "0.000%"},
		{name: "rollover 99.96 at 0dp to 100%", pct: 99.96, decimals: 0, want: "100%"},
		{name: "rollover 99.96 at 1dp to 100.0%", pct: 99.96, decimals: 1, want: "100.0%"},
		{name: "zero percent", pct: 0, decimals: 0, want: "0%"},
		{name: "negative zero normalized", pct: negZero, decimals: 1, want: "0.0%"},
		{name: "negative clamped to zero", pct: -12.4, decimals: 0, want: "0%"},
		{name: "nan clamped to zero", pct: float32(math.NaN()), decimals: 1, want: "0.0%"},
		{name: "negative infinity clamped to zero", pct: float32(math.Inf(-1)), decimals: 0, want: "0%"},
		{name: "positive infinity clamped to hundred", pct: float32(math.Inf(1)), decimals: 1, want: "100.0%"},
		{name: "above hundred clamped", pct: 135.8, decimals: 0, want: "100%"},
		{name: "negative decimals clamped to zero", pct: 42.4, decimals: -3, want: "42%"},
		{name: "excessive decimals capped at six", pct: 12.5, decimals: 99, want: "12.500000%"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			prefix := []byte("cpu=")
			gotSlice := theme.AppendPercent(prefix, tc.pct, tc.decimals)
			if got := string(gotSlice); got != "cpu="+tc.want {
				t.Fatalf("AppendPercent(prefix, %v, %d) = %q, want %q", tc.pct, tc.decimals, got, "cpu="+tc.want)
			}
			if got := theme.FormatPercent(tc.pct, tc.decimals); got != tc.want {
				t.Fatalf("FormatPercent(%v, %d) = %q, want %q", tc.pct, tc.decimals, got, tc.want)
			}
		})
	}
}

func TestAppendAndFormatBytes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		bytes uint64
		want  string
	}{
		{name: "zero bytes", bytes: 0, want: "0 B"},
		{name: "small bytes", bytes: 512, want: "512 B"},
		{name: "max whole bytes", bytes: 1023, want: "1023 B"},
		{name: "exact one kilobyte", bytes: kib, want: "1 KB"},
		{name: "kilobytes integer", bytes: 420 * kib, want: "420 KB"},
		{name: "kb boundary below rollover", bytes: 1023*kib + 511, want: "1023 KB"},
		{name: "kb boundary promotes to mb", bytes: 1023*kib + 512, want: "1.0 MB"},
		{name: "megabytes one decimal", bytes: uint64(math.Round(64.5 * float64(mib))), want: "64.5 MB"},
		{name: "mb boundary promotes to gb", bytes: gib - 1, want: "1.0 GB"},
		{name: "gigabytes one decimal", bytes: uint64(math.Round(14.2 * float64(gib))), want: "14.2 GB"},
		{name: "terabytes one decimal", bytes: uint64(math.Round(1.5 * float64(tib))), want: "1.5 TB"},
		{name: "petabytes one decimal", bytes: 2 * pib, want: "2.0 PB"},
		{name: "max uint64 exabytes", bytes: math.MaxUint64, want: "16.0 EB"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var buf theme.Scratch
			gotBytes := theme.AppendBytes(buf[:0], tc.bytes)
			if len(gotBytes) > theme.ScratchSize {
				t.Fatalf("AppendBytes length %d exceeded ScratchSize %d", len(gotBytes), theme.ScratchSize)
			}
			if got := string(gotBytes); got != tc.want {
				t.Fatalf("AppendBytes(%d) = %q, want %q", tc.bytes, got, tc.want)
			}
			if got := theme.FormatBytes(tc.bytes); got != tc.want {
				t.Fatalf("FormatBytes(%d) = %q, want %q", tc.bytes, got, tc.want)
			}
		})
	}
}

func TestAppendAndFormatByteRatio(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		used  uint64
		total uint64
		want  string
	}{
		{name: "zero swap disabled", used: 0, total: 0, want: "0 / 0 B"},
		{name: "bytes ratio", used: 256, total: 512, want: "256 / 512 B"},
		{name: "kilobytes ratio", used: 128 * kib, total: 512 * kib, want: "128 / 512 KB"},
		{name: "architecture spec memory ratio", used: uint64(math.Round(14.2 * float64(gib))), total: 32 * gib, want: "14.2 / 32.0 GB"},
		{name: "small used in total gb unit", used: 512 * mib, total: 16 * gib, want: "0.5 / 16.0 GB"},
		{name: "tiny nonzero used rounds to 0.0 in gb unit", used: 40 * mib, total: 16 * gib, want: "0.0 / 16.0 GB"},
		{name: "boundary promotion shared unit", used: 512 * kib, total: mib - 1, want: "0.5 / 1.0 MB"},
		{name: "used exceeding total uses max scale", used: 2 * tib, total: 512 * gib, want: "2.0 / 0.5 TB"},
		{name: "max uint64 ratio", used: 8 * eib, total: math.MaxUint64, want: "8.0 / 16.0 EB"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var buf theme.Scratch
			gotBytes := theme.AppendByteRatio(buf[:0], tc.used, tc.total)
			if len(gotBytes) > theme.ScratchSize {
				t.Fatalf("AppendByteRatio length %d exceeded ScratchSize %d", len(gotBytes), theme.ScratchSize)
			}
			if got := string(gotBytes); got != tc.want {
				t.Fatalf("AppendByteRatio(%d, %d) = %q, want %q", tc.used, tc.total, got, tc.want)
			}
			if got := theme.FormatByteRatio(tc.used, tc.total); got != tc.want {
				t.Fatalf("FormatByteRatio(%d, %d) = %q, want %q", tc.used, tc.total, got, tc.want)
			}
		})
	}
}

func TestAppendAndFormatRate(t *testing.T) {
	t.Parallel()

	negZero := math.Copysign(0, -1)
	tests := []struct {
		name string
		rate float64
		want string
	}{
		{name: "zero rate", rate: 0, want: "0 B/s"},
		{name: "negative zero sanitized", rate: negZero, want: "0 B/s"},
		{name: "negative rate sanitized", rate: -1024, want: "0 B/s"},
		{name: "nan sanitized", rate: math.NaN(), want: "0 B/s"},
		{name: "positive infinity sanitized", rate: math.Inf(1), want: "0 B/s"},
		{name: "negative infinity sanitized", rate: math.Inf(-1), want: "0 B/s"},
		{name: "sub-kilobyte rate", rate: 512.2, want: "512 B/s"},
		{name: "byte rollover to kb", rate: 1023.7, want: "1 KB/s"},
		{name: "kilobytes per sec", rate: 840 * float64(kib), want: "840 KB/s"},
		{name: "kb rollover to mb", rate: 1023.8 * float64(kib), want: "1.0 MB/s"},
		{name: "megabytes per sec", rate: 12.4 * float64(mib), want: "12.4 MB/s"},
		{name: "gigabytes per sec", rate: 1.1 * float64(gib), want: "1.1 GB/s"},
		{name: "terabytes per sec", rate: 2.5 * float64(tib), want: "2.5 TB/s"},
		{name: "petabytes per sec", rate: 1.2 * float64(pib), want: "1.2 PB/s"},
		{name: "max float64 capped safely", rate: math.MaxFloat64, want: "9999.0 EB/s"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var buf theme.Scratch
			gotBytes := theme.AppendRate(buf[:0], tc.rate)
			if len(gotBytes) > theme.ScratchSize {
				t.Fatalf("AppendRate length %d exceeded ScratchSize %d", len(gotBytes), theme.ScratchSize)
			}
			if got := string(gotBytes); got != tc.want {
				t.Fatalf("AppendRate(%v) = %q, want %q", tc.rate, got, tc.want)
			}
			if got := theme.FormatRate(tc.rate); got != tc.want {
				t.Fatalf("FormatRate(%v) = %q, want %q", tc.rate, got, tc.want)
			}
		})
	}
}

func TestAppendAndFormatRateWithUnit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		rate float64
		unit model.NetUnit
		want string
	}{
		{name: "bytes mode delegates to AppendRate", rate: 12.4 * float64(mib), unit: model.NetUnitBytes, want: "12.4 MB/s"},
		{name: "invalid zero unit defaults to B/s", rate: 840 * float64(kib), unit: 0, want: "840 KB/s"},
		{name: "bits zero", rate: 0, unit: model.NetUnitBits, want: "0 bps"},
		{name: "bits nan sanitized", rate: math.NaN(), unit: model.NetUnitBits, want: "0 bps"},
		{name: "bits negative sanitized", rate: -100, unit: model.NetUnitBits, want: "0 bps"},
		{name: "bits sub-kbps", rate: 100, unit: model.NetUnitBits, want: "800 bps"},
		{name: "bits rollover to Kbps", rate: 125, unit: model.NetUnitBits, want: "1 Kbps"},
		{name: "bits Kbps integer", rate: 100_000, unit: model.NetUnitBits, want: "800 Kbps"},
		{name: "bits Kbps rollover to Mbps", rate: 124_950, unit: model.NetUnitBits, want: "1.0 Mbps"},
		{name: "bits Mbps one decimal", rate: 1_500_000, unit: model.NetUnitBits, want: "12.0 Mbps"},
		{name: "bits Gbps one decimal", rate: 150_000_000, unit: model.NetUnitBits, want: "1.2 Gbps"},
		{name: "bits max float64 capped safely", rate: math.MaxFloat64, unit: model.NetUnitBits, want: "9999.0 Ebps"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var buf theme.Scratch
			gotBytes := buf.RateWithUnit(tc.rate, tc.unit)
			if len(gotBytes) > theme.ScratchSize {
				t.Fatalf("AppendRateWithUnit length %d exceeded ScratchSize %d", len(gotBytes), theme.ScratchSize)
			}
			if got := string(gotBytes); got != tc.want {
				t.Fatalf("AppendRateWithUnit(%v, %v) = %q, want %q", tc.rate, tc.unit, got, tc.want)
			}
			if got := theme.FormatRateWithUnit(tc.rate, tc.unit); got != tc.want {
				t.Fatalf("FormatRateWithUnit(%v, %v) = %q, want %q", tc.rate, tc.unit, got, tc.want)
			}
		})
	}
}

func TestAppendAndFormatUptime(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		d    time.Duration
		want string
	}{
		{name: "zero duration", d: 0, want: "0m"},
		{name: "negative duration clamped", d: -5 * time.Minute, want: "0m"},
		{name: "min int64 duration clamped without overflow", d: time.Duration(math.MinInt64), want: "0m"},
		{name: "sub-minute duration", d: 59 * time.Second, want: "0m"},
		{name: "single digit minutes", d: 5 * time.Minute, want: "5m"},
		{name: "forty-five minutes", d: 45*time.Minute + 40*time.Second, want: "45m"},
		{name: "hours with padded single digit minutes", d: 4*time.Hour + 5*time.Minute, want: "4h 05m"},
		{name: "four hours twelve minutes", d: 4*time.Hour + 12*time.Minute, want: "4h 12m"},
		{name: "days with padded hours and minutes", d: 3*24*time.Hour + 4*time.Hour + 12*time.Minute, want: "3d 04h 12m"},
		{name: "exact day boundary", d: 24 * time.Hour, want: "1d 00h 00m"},
		{name: "max int64 duration", d: time.Duration(math.MaxInt64), want: "106751d 23h 47m"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var buf theme.Scratch
			gotBytes := theme.AppendUptime(buf[:0], tc.d)
			if len(gotBytes) > theme.ScratchSize {
				t.Fatalf("AppendUptime length %d exceeded ScratchSize %d", len(gotBytes), theme.ScratchSize)
			}
			if got := string(gotBytes); got != tc.want {
				t.Fatalf("AppendUptime(%v) = %q, want %q", tc.d, got, tc.want)
			}
			if got := theme.FormatUptime(tc.d); got != tc.want {
				t.Fatalf("FormatUptime(%v) = %q, want %q", tc.d, got, tc.want)
			}
		})
	}
}

func TestFormatters_ZeroAllocs(t *testing.T) {
	var s theme.Scratch
	used := uint64(math.Round(14.2 * float64(gib)))
	steadyUptime := theme.FormatUptime(3*24*time.Hour + 4*time.Hour + 12*time.Minute)
	steadyMem := theme.FormatByteRatio(used, 32*gib)

	t.Run("append percent zero allocs", func(t *testing.T) {
		allocs := testing.AllocsPerRun(1000, func() {
			_ = theme.AppendPercent(s[:0], 42.5, 1)
			_ = theme.AppendPercent(s[:0], 99.9, 0)
			_ = theme.AppendPercent(s[:0], float32(math.NaN()), 1)
		})
		if allocs != 0 {
			t.Fatalf("AppendPercent allocs = %v, want 0", allocs)
		}
	})

	t.Run("append bytes zero allocs", func(t *testing.T) {
		allocs := testing.AllocsPerRun(1000, func() {
			_ = theme.AppendBytes(s[:0], 512)
			_ = theme.AppendBytes(s[:0], 420*kib)
			_ = theme.AppendBytes(s[:0], 14*gib)
			_ = theme.AppendBytes(s[:0], math.MaxUint64)
		})
		if allocs != 0 {
			t.Fatalf("AppendBytes allocs = %v, want 0", allocs)
		}
	})

	t.Run("append byte ratio zero allocs", func(t *testing.T) {
		allocs := testing.AllocsPerRun(1000, func() {
			_ = theme.AppendByteRatio(s[:0], used, 32*gib)
			_ = theme.AppendByteRatio(s[:0], 0, 0)
		})
		if allocs != 0 {
			t.Fatalf("AppendByteRatio allocs = %v, want 0", allocs)
		}
	})

	t.Run("append rate zero allocs", func(t *testing.T) {
		allocs := testing.AllocsPerRun(1000, func() {
			_ = theme.AppendRate(s[:0], 0)
			_ = theme.AppendRate(s[:0], 840*float64(kib))
			_ = theme.AppendRate(s[:0], 12.4*float64(mib))
			_ = theme.AppendRate(s[:0], math.NaN())
			_ = theme.AppendRateWithUnit(s[:0], 0, model.NetUnitBits)
			_ = theme.AppendRateWithUnit(s[:0], 100_000, model.NetUnitBits)
			_ = theme.AppendRateWithUnit(s[:0], 12.4*float64(mib), model.NetUnitBits)
			_ = theme.AppendRateWithUnit(s[:0], math.MaxFloat64, model.NetUnitBits)
		})
		if allocs != 0 {
			t.Fatalf("AppendRate/AppendRateWithUnit allocs = %v, want 0", allocs)
		}
	})

	t.Run("append uptime zero allocs", func(t *testing.T) {
		allocs := testing.AllocsPerRun(1000, func() {
			_ = theme.AppendUptime(s[:0], 0)
			_ = theme.AppendUptime(s[:0], 45*time.Minute)
			_ = theme.AppendUptime(s[:0], 4*time.Hour+12*time.Minute)
			_ = theme.AppendUptime(s[:0], 3*24*time.Hour+4*time.Hour+12*time.Minute)
		})
		if allocs != 0 {
			t.Fatalf("AppendUptime allocs = %v, want 0", allocs)
		}
	})

	t.Run("scratch and unchanged string deduplication zero allocs", func(t *testing.T) {
		var sink string
		allocs := testing.AllocsPerRun(1000, func() {
			var local theme.Scratch
			sink = theme.StringIfChanged(steadyUptime, local.Uptime(3*24*time.Hour+4*time.Hour+12*time.Minute+15*time.Second))
			sink = theme.StringIfChanged(steadyMem, local.ByteRatio(used, 32*gib))
		})
		_ = sink
		if allocs != 0 {
			t.Fatalf("stack-local Scratch + StringIfChanged unchanged allocs = %v, want 0", allocs)
		}
	})

	t.Run("append battery duration and watts zero allocs", func(t *testing.T) {
		allocs := testing.AllocsPerRun(1000, func() {
			_ = theme.AppendBatteryDuration(s[:0], -1)
			_ = theme.AppendBatteryDuration(s[:0], 45*60)
			_ = theme.AppendBatteryDuration(s[:0], 4*3600+20*60)
			_ = theme.AppendWatts(s[:0], 0)
			_ = theme.AppendWatts(s[:0], 14200)
			_ = theme.AppendWatts(s[:0], 140000)
		})
		if allocs != 0 {
			t.Fatalf("AppendBatteryDuration/AppendWatts allocs = %v, want 0", allocs)
		}
	})
}

func TestAppendAndFormatBatteryHelpers(t *testing.T) {
	t.Parallel()

	durTests := []struct {
		secs int32
		want string
	}{
		{-10, "0m"},
		{0, "0m"},
		{30, "1m"},
		{60, "1m"},
		{45 * 60, "45m"},
		{4 * 3600, "4h"},
		{4*3600 + 5*60, "4h 05m"},
		{4*3600 + 20*60, "4h 20m"},
	}
	for _, tc := range durTests {
		if got := theme.FormatBatteryDuration(tc.secs); got != tc.want {
			t.Errorf("FormatBatteryDuration(%d) = %q, want %q", tc.secs, got, tc.want)
		}
		var s theme.Scratch
		if got := string(s.BatteryDuration(tc.secs)); got != tc.want {
			t.Errorf("Scratch.BatteryDuration(%d) = %q, want %q", tc.secs, got, tc.want)
		}
	}

	wattTests := []struct {
		mw   int32
		want string
	}{
		{-100, "0.0 W"},
		{0, "0.0 W"},
		{50, "0.1 W"},
		{14200, "14.2 W"},
		{14250, "14.3 W"},
		{140000, "140.0 W"},
	}
	for _, tc := range wattTests {
		if got := theme.FormatWatts(tc.mw); got != tc.want {
			t.Errorf("FormatWatts(%d) = %q, want %q", tc.mw, got, tc.want)
		}
		var s theme.Scratch
		if got := string(s.Watts(tc.mw)); got != tc.want {
			t.Errorf("Scratch.Watts(%d) = %q, want %q", tc.mw, got, tc.want)
		}
	}
}
