package platform

import (
	"context"
	"math"
	"math/bits"
)

const (
	winBatteryUnknownTime uint32 = math.MaxUint32 // BATTERY_UNKNOWN_TIME (0xFFFFFFFF)
	winBatteryUnknownRate int32  = math.MinInt32  // BATTERY_UNKNOWN_RATE (0x80000000)

	winACLineOffline byte = 0
	winACLineOnline  byte = 1

	winBatteryFlagCharging  byte = 0x08
	winBatteryFlagNoBattery byte = 0x80
	winBatteryFlagUnknown   byte = 0xFF

	winBatteryPercentUnknown byte = 0xFF
)

// BatteryStatus holds a normalized, user-mode snapshot of host battery and
// external power telemetry.
//
// Zero value indicates no battery is present (typical on desktop hosts).
type BatteryStatus struct {
	Present          bool    // false on hosts with no battery or UPS detected
	ACOnline         bool    // true when external AC power is connected
	Charging         bool    // true while the battery is actively charging
	Discharging      bool    // true while the battery is actively discharging
	Percent          float32 // charge level clamped to [0, 100]
	RemainingSeconds int32   // estimated seconds remaining; -1 means unknown/calculating
	PowerMilliwatts  int32   // positive charge/discharge power magnitude in mW; 0 when unavailable
	HasPowerRate     bool    // true when PowerMilliwatts reflects a valid reading
}

// ReadBatteryStatus queries the host OS for current battery and AC power state
// in user mode without requiring administrator privileges.
func ReadBatteryStatus(ctx context.Context) (BatteryStatus, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return BatteryStatus{}, err
		}
	}
	return platformReadBatteryStatus(ctx)
}

type windowsBatteryStateRaw struct {
	AcOnLine          byte
	BatteryPresent    byte
	Charging          byte
	Discharging       byte
	MaxCapacity       uint32
	RemainingCapacity uint32
	Rate              int32
	EstimatedTime     uint32
}

type windowsPowerStatusRaw struct {
	ACLineStatus       byte
	BatteryFlag        byte
	BatteryLifePercent byte
	BatteryLifeTime    uint32
}

// buildWindowsBatteryStatus merges Win32 CallNtPowerInformation(SystemBatteryState)
// and GetSystemPowerStatus readings into a normalized [BatteryStatus].
func buildWindowsBatteryStatus(
	nt windowsBatteryStateRaw,
	ntOK bool,
	sps windowsPowerStatusRaw,
	spsOK bool,
) BatteryStatus {
	if ntOK {
		if nt.BatteryPresent == 0 {
			return BatteryStatus{Present: false}
		}

		st := BatteryStatus{
			Present:          true,
			ACOnline:         nt.AcOnLine != 0,
			Charging:         nt.Charging != 0,
			Discharging:      nt.Discharging != 0,
			RemainingSeconds: -1,
		}

		if nt.MaxCapacity > 0 {
			st.Percent = float32((float64(nt.RemainingCapacity) * 100.0) / float64(nt.MaxCapacity))
		} else if spsOK && sps.BatteryLifePercent <= 100 {
			st.Percent = float32(sps.BatteryLifePercent)
		}

		if nt.EstimatedTime > 0 &&
			nt.EstimatedTime != winBatteryUnknownTime &&
			nt.EstimatedTime <= math.MaxInt32 &&
			(st.Discharging || st.Charging) {
			st.RemainingSeconds = int32(nt.EstimatedTime)
		} else if spsOK &&
			st.Discharging &&
			sps.BatteryLifeTime > 0 &&
			sps.BatteryLifeTime != winBatteryUnknownTime &&
			sps.BatteryLifeTime <= math.MaxInt32 {
			st.RemainingSeconds = int32(sps.BatteryLifeTime)
		}

		if nt.Rate != 0 && nt.Rate != winBatteryUnknownRate {
			mw := nt.Rate
			if mw < 0 {
				mw = -mw
			}
			st.PowerMilliwatts = mw
			st.HasPowerRate = true
		}

		return normalizeBatteryStatus(st)
	}

	if !spsOK {
		return BatteryStatus{Present: false}
	}
	if sps.BatteryFlag == winBatteryFlagUnknown || (sps.BatteryFlag&winBatteryFlagNoBattery) != 0 {
		return BatteryStatus{Present: false}
	}

	acOnline := sps.ACLineStatus == winACLineOnline
	charging := (sps.BatteryFlag & winBatteryFlagCharging) != 0
	discharging := sps.ACLineStatus == winACLineOffline && !charging

	st := BatteryStatus{
		Present:          true,
		ACOnline:         acOnline,
		Charging:         charging,
		Discharging:      discharging,
		RemainingSeconds: -1,
	}
	if sps.BatteryLifePercent <= 100 && sps.BatteryLifePercent != winBatteryPercentUnknown {
		st.Percent = float32(sps.BatteryLifePercent)
	}
	if discharging &&
		sps.BatteryLifeTime > 0 &&
		sps.BatteryLifeTime != winBatteryUnknownTime &&
		sps.BatteryLifeTime <= math.MaxInt32 {
		st.RemainingSeconds = int32(sps.BatteryLifeTime)
	}
	return normalizeBatteryStatus(st)
}

func normalizeBatteryStatus(st BatteryStatus) BatteryStatus {
	if !st.Present {
		return BatteryStatus{Present: false}
	}
	st.Percent = clampBatteryPercent(st.Percent)
	if st.Charging && st.Discharging {
		if st.ACOnline {
			st.Discharging = false
		} else {
			st.Charging = false
		}
	}
	if st.RemainingSeconds < 0 {
		st.RemainingSeconds = -1
	}
	if !st.HasPowerRate || st.PowerMilliwatts <= 0 {
		st.PowerMilliwatts = 0
		st.HasPowerRate = false
	}
	return st
}

func clampBatteryPercent(pct float32) float32 {
	if math.IsNaN(float64(pct)) || pct <= 0 {
		return 0
	}
	if pct >= 100 {
		return 100
	}
	return pct
}

// computePowerMilliwatts computes |amperageMA * voltageMV| / 1000 without
// 64-bit integer overflow, returning (0, false) when either input is zero or
// voltage is non-positive.
func computePowerMilliwatts(amperageMA int64, voltageMV uint64) (int32, bool) {
	if amperageMA == 0 || voltageMV == 0 {
		return 0, false
	}
	var absMA uint64
	if amperageMA < 0 {
		// Negating in uint64 handles math.MinInt64 cleanly without overflow.
		absMA = uint64(-amperageMA)
	} else {
		absMA = uint64(amperageMA)
	}
	hi, lo := bits.Mul64(absMA, voltageMV)
	if hi >= 1000 {
		return math.MaxInt32, true
	}
	mw, _ := bits.Div64(hi, lo, 1000)
	if mw == 0 {
		return 0, false
	}
	if mw > math.MaxInt32 {
		return math.MaxInt32, true
	}
	return int32(mw), true
}
