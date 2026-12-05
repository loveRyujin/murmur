package theme

import (
	"math"
	"strconv"
	"time"

	"murmur/internal/collector"
	"murmur/internal/model"
)

// ScratchSize is the fixed byte capacity sufficient to format any single
// percentage, byte count, byte ratio, throughput rate, or host uptime produced
// by this package without growing or escaping a stack buffer.
const ScratchSize = 32

const (
	// maxPercentDecimals caps fractional digits in [AppendPercent] so callers
	// cannot trigger unbounded buffer growth or negative-precision shortest mode
	// in strconv.AppendFloat.
	maxPercentDecimals = 6

	// maxDisplayRate caps finite float64 throughput rates at 9999.0 EB/s so
	// adversarial or synthetic inputs (such as math.MaxFloat64) remain bounded
	// within [ScratchSize] and never overflow fixed-point integer rounding.
	maxDisplayRate = 9999.0 * float64(uint64(1)<<60)

	// maxDisplayBitRate caps finite float64 bit throughput rates at 9999.0 Ebps
	// (decimal SI 1000^6) so formatted strings stay bounded within [ScratchSize].
	maxDisplayBitRate = 9999.0 * 1e18
)

var (
	byteUnits    = [...]string{"B", "KB", "MB", "GB", "TB", "PB", "EB"}
	rateUnits    = [...]string{"B/s", "KB/s", "MB/s", "GB/s", "TB/s", "PB/s", "EB/s"}
	bitRateUnits = [...]string{"bps", "Kbps", "Mbps", "Gbps", "Tbps", "Pbps", "Ebps"}
	pow10Table   = [maxPercentDecimals + 1]uint64{
		1,
		10,
		100,
		1_000,
		10_000,
		100_000,
		1_000_000,
	}
)

// Scratch is a stack-friendly fixed-size byte buffer for zero-allocation metric
// formatting on 1 Hz UI wakeup paths.
//
// Every Scratch method returns a []byte slice backed by s itself; the returned
// slice aliases s and remains valid only until the next call on s. Pass the
// slice to [StringIfChanged] or convert via string(...) before reusing s.
type Scratch [ScratchSize]byte

// Percent formats pct into s[:0] via [AppendPercent] and returns a slice
// aliasing s (valid until the next call on s).
func (s *Scratch) Percent(pct float32, decimals int) []byte {
	return AppendPercent(s[:0], pct, decimals)
}

// Bytes formats bytes into s[:0] via [AppendBytes] and returns a slice aliasing
// s (valid until the next call on s).
func (s *Scratch) Bytes(bytes uint64) []byte {
	return AppendBytes(s[:0], bytes)
}

// ByteRatio formats used and total into s[:0] via [AppendByteRatio] and returns
// a slice aliasing s (valid until the next call on s).
func (s *Scratch) ByteRatio(used, total uint64) []byte {
	return AppendByteRatio(s[:0], used, total)
}

// Rate formats bytesPerSec into s[:0] via [AppendRate] and returns a slice
// aliasing s (valid until the next call on s).
func (s *Scratch) Rate(bytesPerSec float64) []byte {
	return AppendRate(s[:0], bytesPerSec)
}

// RateWithUnit formats bytesPerSec in unit into s[:0] via [AppendRateWithUnit]
// and returns a slice aliasing s (valid until the next call on s).
func (s *Scratch) RateWithUnit(bytesPerSec float64, unit model.NetUnit) []byte {
	return AppendRateWithUnit(s[:0], bytesPerSec, unit)
}

// Uptime formats d into s[:0] via [AppendUptime] and returns a slice aliasing s
// (valid until the next call on s).
func (s *Scratch) Uptime(d time.Duration) []byte {
	return AppendUptime(s[:0], d)
}

// BatteryDuration formats remaining battery seconds into s[:0] via
// [AppendBatteryDuration] and returns a slice aliasing s.
func (s *Scratch) BatteryDuration(seconds int32) []byte {
	return AppendBatteryDuration(s[:0], seconds)
}

// Watts formats milliwatts into s[:0] via [AppendWatts] and returns a slice
// aliasing s.
func (s *Scratch) Watts(milliwatts int32) []byte {
	return AppendWatts(s[:0], milliwatts)
}

// StringIfChanged returns prev without allocating when len(prev) == len(next)
// and every byte matches, and allocates a fresh immutable string copy only when
// the formatted text changed.
//
// Explicit length and byte comparison guarantees zero heap allocations on
// unchanged ticks regardless of compiler string-comparison peephole
// optimizations, while returning immutable Go strings (never unsafe.String
// views over mutable buffers) preserves Viva's immediate-mode text and memo
// cache invalidation semantics.
func StringIfChanged(prev string, next []byte) string {
	if len(prev) != len(next) {
		return string(next)
	}
	for i, b := range next {
		if prev[i] != b {
			return string(next)
		}
	}
	return prev
}

// AppendPercent appends pct rounded half-away from zero at decimals fractional
// digits (clamped to [0, 6]) followed by '%' to dst (for example "42%" or
// "42.5%").
//
// Inputs are sanitized into [0, 100] via [collector.ClampPercent], mapping NaN,
// negative values, and -0.0 to 0 and values above 100 or +Inf to 100. Rounding
// uses the same fixed-point half-away rule as [LevelForDisplayed],
// [AppendBytes], and [AppendRate].
func AppendPercent(dst []byte, pct float32, decimals int) []byte {
	scaled, prec := quantizePercent(pct, decimals)
	scale := pow10Table[prec]
	dst = strconv.AppendUint(dst, scaled/scale, 10)
	if prec > 0 {
		dst = append(dst, '.')
		frac := scaled % scale
		for p := prec - 1; p > 0; p-- {
			if frac < pow10Table[p] {
				dst = append(dst, '0')
			}
		}
		dst = strconv.AppendUint(dst, frac, 10)
	}
	return append(dst, '%')
}

// FormatPercent returns [AppendPercent] as a new string for non-hot-path callers.
func FormatPercent(pct float32, decimals int) string {
	var buf Scratch
	return string(AppendPercent(buf[:0], pct, decimals))
}

// AppendBytes appends a human-readable 1024-based byte quantity to dst (for
// example "512 B", "420 KB", "14.2 GB", or "1.5 TB").
//
// Quantities in B and KB render as rounded whole integers; MB through EB render
// with one decimal place. Values that round up to 1024 of a unit automatically
// promote to 1.0 of the next unit.
func AppendBytes(dst []byte, bytes uint64) []byte {
	scaled, unitIdx := scaleBinary(float64(bytes))
	dst = appendScaledValue(dst, scaled, unitIdx)
	dst = append(dst, ' ')
	return append(dst, byteUnits[unitIdx]...)
}

// FormatBytes returns [AppendBytes] as a new string for non-hot-path callers.
func FormatBytes(bytes uint64) string {
	var buf Scratch
	return string(AppendBytes(buf[:0], bytes))
}

// AppendByteRatio appends used and total scaled to a shared 1024-based unit
// determined by max(used, total) (for example "14.2 / 32.0 GB").
func AppendByteRatio(dst []byte, used, total uint64) []byte {
	ref := max(used, total)
	_, unitIdx := scaleBinary(float64(ref))
	divisor := float64(uint64(1) << (unitIdx * 10))

	dst = appendScaledValue(dst, float64(used)/divisor, unitIdx)
	dst = append(dst, " / "...)
	dst = appendScaledValue(dst, float64(total)/divisor, unitIdx)
	dst = append(dst, ' ')
	return append(dst, byteUnits[unitIdx]...)
}

// FormatByteRatio returns [AppendByteRatio] as a new string for non-hot-path
// callers.
func FormatByteRatio(used, total uint64) string {
	var buf Scratch
	return string(AppendByteRatio(buf[:0], used, total))
}

// AppendRate appends bytesPerSec as a human-readable 1024-based throughput rate
// (for example "0 B/s", "840 KB/s", "12.4 MB/s", or "1.1 GB/s").
//
// Inputs are sanitized via [collector.ClampRate], mapping NaN, ±Inf, and
// non-positive values to "0 B/s".
func AppendRate(dst []byte, bytesPerSec float64) []byte {
	rate := min(collector.ClampRate(bytesPerSec), maxDisplayRate)
	scaled, unitIdx := scaleBinary(rate)
	dst = appendScaledValue(dst, scaled, unitIdx)
	dst = append(dst, ' ')
	return append(dst, rateUnits[unitIdx]...)
}

// FormatRate returns [AppendRate] as a new string for non-hot-path callers.
func FormatRate(bytesPerSec float64) string {
	var buf Scratch
	return string(AppendRate(buf[:0], bytesPerSec))
}

// AppendRateWithUnit appends bytesPerSec formatted in unit to dst without heap
// allocations:
//   - [model.NetUnitBits]: multiplies bytesPerSec by 8 and formats with decimal
//     1000 scaling ("0 bps", "800 Kbps", "19.2 Mbps", "1.0 Gbps").
//   - [model.NetUnitBytes] (or any invalid unit): delegates to [AppendRate]
//     ("0 B/s", "840 KB/s", "12.4 MB/s", "1.1 GB/s").
func AppendRateWithUnit(dst []byte, bytesPerSec float64, unit model.NetUnit) []byte {
	if unit != model.NetUnitBits {
		return AppendRate(dst, bytesPerSec)
	}
	rate := collector.ClampRate(bytesPerSec)
	var bitsPerSec float64
	if rate >= maxDisplayBitRate/8 {
		bitsPerSec = maxDisplayBitRate
	} else {
		bitsPerSec = rate * 8
	}
	scaled, unitIdx := scaleDecimal(bitsPerSec)
	dst = appendScaledValue(dst, scaled, unitIdx)
	dst = append(dst, ' ')
	return append(dst, bitRateUnits[unitIdx]...)
}

// FormatRateWithUnit returns [AppendRateWithUnit] as a new string for
// non-hot-path callers.
func FormatRateWithUnit(bytesPerSec float64, unit model.NetUnit) string {
	var buf Scratch
	return string(AppendRateWithUnit(buf[:0], bytesPerSec, unit))
}

// AppendUptime appends host uptime d in compact day/hour/minute notation (for
// example "0m", "45m", "4h 12m", or "3d 04h 12m").
//
// Non-positive durations and sub-minute durations render as "0m". Subordinate
// hour and minute fields following a larger unit are zero-padded to two digits
// so tabular header widths remain stable across minute rollovers.
func AppendUptime(dst []byte, d time.Duration) []byte {
	if d <= 0 {
		return append(dst, "0m"...)
	}
	totalMinutes := int64(d / time.Minute)
	if totalMinutes == 0 {
		return append(dst, "0m"...)
	}

	days := totalMinutes / (24 * 60)
	remMinutes := totalMinutes % (24 * 60)
	hours := int(remMinutes / 60)
	mins := int(remMinutes % 60)

	if days > 0 {
		dst = strconv.AppendInt(dst, days, 10)
		dst = append(dst, 'd', ' ')
		dst = appendTwoDigits(dst, hours)
		dst = append(dst, 'h', ' ')
		dst = appendTwoDigits(dst, mins)
		return append(dst, 'm')
	}
	if hours > 0 {
		dst = strconv.AppendInt(dst, int64(hours), 10)
		dst = append(dst, 'h', ' ')
		dst = appendTwoDigits(dst, mins)
		return append(dst, 'm')
	}
	dst = strconv.AppendInt(dst, int64(mins), 10)
	return append(dst, 'm')
}

// FormatUptime returns [AppendUptime] as a new string for non-hot-path callers.
func FormatUptime(d time.Duration) string {
	var buf Scratch
	return string(AppendUptime(buf[:0], d))
}

// AppendBatteryDuration appends a compact battery remaining duration in hours
// and minutes (for example "4h 20m", "4h", "45m", or "1m" for positive
// sub-minute estimates) without heap allocations. Non-positive values render as
// "0m".
func AppendBatteryDuration(dst []byte, seconds int32) []byte {
	if seconds <= 0 {
		return append(dst, "0m"...)
	}
	totalMinutes := int(seconds) / 60
	if totalMinutes == 0 {
		totalMinutes = 1
	}
	hours := totalMinutes / 60
	mins := totalMinutes % 60
	if hours > 0 {
		dst = strconv.AppendInt(dst, int64(hours), 10)
		dst = append(dst, 'h')
		if mins > 0 {
			dst = append(dst, ' ')
			dst = appendTwoDigits(dst, mins)
			dst = append(dst, 'm')
		}
		return dst
	}
	dst = strconv.AppendInt(dst, int64(mins), 10)
	return append(dst, 'm')
}

// FormatBatteryDuration returns [AppendBatteryDuration] as a new string for
// non-hot-path callers.
func FormatBatteryDuration(seconds int32) string {
	var buf Scratch
	return string(AppendBatteryDuration(buf[:0], seconds))
}

// AppendWatts appends a milliwatt power magnitude formatted to one decimal
// place in watts (for example "14.2 W") without heap allocations. Non-positive
// inputs render as "0.0 W".
func AppendWatts(dst []byte, milliwatts int32) []byte {
	if milliwatts <= 0 {
		return append(dst, "0.0 W"...)
	}
	tenths := (int64(milliwatts) + 50) / 100
	dst = strconv.AppendInt(dst, tenths/10, 10)
	dst = append(dst, '.', byte('0'+tenths%10))
	return append(dst, " W"...)
}

// FormatWatts returns [AppendWatts] as a new string for non-hot-path callers.
func FormatWatts(milliwatts int32) string {
	var buf Scratch
	return string(AppendWatts(buf[:0], milliwatts))
}

// scaleBinary reduces non-negative val by powers of 1024 into byteUnits,
// promoting across unit boundaries whenever fixed-precision rounding reaches
// 1024 of the active unit.
func scaleBinary(val float64) (scaled float64, unitIdx int) {
	u := 0
	for u < len(byteUnits)-1 && val >= 1024 {
		val /= 1024
		u++
	}
	for u < len(byteUnits)-1 {
		if u <= 1 {
			if math.Round(val) < 1024 {
				break
			}
		} else if math.Round(val*10) < 10240 {
			break
		}
		val /= 1024
		u++
	}
	return val, u
}

// scaleDecimal reduces non-negative val by powers of 1000 into bitRateUnits,
// promoting across unit boundaries whenever fixed-precision rounding reaches
// 1000 of the active unit.
func scaleDecimal(val float64) (scaled float64, unitIdx int) {
	u := 0
	for u < len(bitRateUnits)-1 && val >= 1000 {
		val /= 1000
		u++
	}
	for u < len(bitRateUnits)-1 {
		if u <= 1 {
			if math.Round(val) < 1000 {
				break
			}
		} else if math.Round(val*10) < 10000 {
			break
		}
		val /= 1000
		u++
	}
	return val, u
}

// appendScaledValue appends val rounded to 0 decimals for B/KB (unitIdx <= 1)
// or 1 decimal place for MB..EB (unitIdx >= 2).
func appendScaledValue(dst []byte, val float64, unitIdx int) []byte {
	if unitIdx <= 1 {
		return strconv.AppendUint(dst, uint64(math.Round(val)), 10)
	}
	tenths := uint64(math.Round(val * 10))
	dst = strconv.AppendUint(dst, tenths/10, 10)
	return append(dst, '.', byte('0'+tenths%10))
}

// quantizePercent clamps pct into [0, 100] and rounds half-away from zero at
// decimals fractional digits (clamped to [0, maxPercentDecimals]), returning
// the scaled integer units in [0, 100*10^prec] and the clamped precision.
func quantizePercent(pct float32, decimals int) (scaled uint64, prec int) {
	clamped := collector.ClampPercent(pct)
	prec = max(0, min(decimals, maxPercentDecimals))
	scale := pow10Table[prec]
	scaled = uint64(math.Round(float64(clamped) * float64(scale)))
	maxScaled := 100 * scale
	if scaled > maxScaled {
		scaled = maxScaled
	}
	return scaled, prec
}

// appendTwoDigits appends v in [0, 99] as two ASCII decimal digits with a
// leading zero when v < 10.
func appendTwoDigits(dst []byte, v int) []byte {
	return append(dst, byte('0'+v/10), byte('0'+v%10))
}
