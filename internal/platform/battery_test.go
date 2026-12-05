package platform

import (
	"context"
	"math"
	"testing"
)

func TestBuildWindowsBatteryStatus(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		nt    windowsBatteryStateRaw
		ntOK  bool
		sps   windowsPowerStatusRaw
		spsOK bool
		want  BatteryStatus
	}{
		{
			name: "desktop host without battery",
			nt: windowsBatteryStateRaw{
				AcOnLine:       1,
				BatteryPresent: 0,
			},
			ntOK: true,
			want: BatteryStatus{Present: false},
		},
		{
			name: "discharging laptop with full NtPowerInformation data",
			nt: windowsBatteryStateRaw{
				AcOnLine:          0,
				BatteryPresent:    1,
				Charging:          0,
				Discharging:       1,
				MaxCapacity:       60000,
				RemainingCapacity: 45000,
				Rate:              -14200,
				EstimatedTime:     15600,
			},
			ntOK: true,
			want: BatteryStatus{
				Present:          true,
				ACOnline:         false,
				Charging:         false,
				Discharging:      true,
				Percent:          75,
				RemainingSeconds: 15600,
				PowerMilliwatts:  14200,
				HasPowerRate:     true,
			},
		},
		{
			name: "charging laptop with unknown time sentinel and unknown rate sentinel",
			nt: windowsBatteryStateRaw{
				AcOnLine:          1,
				BatteryPresent:    1,
				Charging:          1,
				Discharging:       0,
				MaxCapacity:       50000,
				RemainingCapacity: 40000,
				Rate:              math.MinInt32,  // BATTERY_UNKNOWN_RATE (0x80000000)
				EstimatedTime:     math.MaxUint32, // BATTERY_UNKNOWN_TIME (0xFFFFFFFF)
			},
			ntOK: true,
			want: BatteryStatus{
				Present:          true,
				ACOnline:         true,
				Charging:         true,
				Discharging:      false,
				Percent:          80,
				RemainingSeconds: -1,
				PowerMilliwatts:  0,
				HasPowerRate:     false,
			},
		},
		{
			name: "nt zero MaxCapacity and unknown time cross-checks GetSystemPowerStatus",
			nt: windowsBatteryStateRaw{
				AcOnLine:          0,
				BatteryPresent:    1,
				Discharging:       1,
				MaxCapacity:       0,
				RemainingCapacity: 0,
				Rate:              -11500,
				EstimatedTime:     math.MaxUint32,
			},
			ntOK: true,
			sps: windowsPowerStatusRaw{
				ACLineStatus:       0,
				BatteryFlag:        1,
				BatteryLifePercent: 62,
				BatteryLifeTime:    7200,
			},
			spsOK: true,
			want: BatteryStatus{
				Present:          true,
				ACOnline:         false,
				Charging:         false,
				Discharging:      true,
				Percent:          62,
				RemainingSeconds: 7200,
				PowerMilliwatts:  11500,
				HasPowerRate:     true,
			},
		},
		{
			name: "nt fails falls back to GetSystemPowerStatus charging",
			ntOK: false,
			sps: windowsPowerStatusRaw{
				ACLineStatus:       1,
				BatteryFlag:        winBatteryFlagCharging,
				BatteryLifePercent: 88,
				BatteryLifeTime:    math.MaxUint32,
			},
			spsOK: true,
			want: BatteryStatus{
				Present:          true,
				ACOnline:         true,
				Charging:         true,
				Discharging:      false,
				Percent:          88,
				RemainingSeconds: -1,
				PowerMilliwatts:  0,
				HasPowerRate:     false,
			},
		},
		{
			name: "nt fails and GetSystemPowerStatus reports no system battery",
			ntOK: false,
			sps: windowsPowerStatusRaw{
				ACLineStatus:       1,
				BatteryFlag:        winBatteryFlagNoBattery,
				BatteryLifePercent: winBatteryPercentUnknown,
				BatteryLifeTime:    math.MaxUint32,
			},
			spsOK: true,
			want:  BatteryStatus{Present: false},
		},
		{
			name: "remaining exceeds max capacity clamps to 100",
			nt: windowsBatteryStateRaw{
				AcOnLine:          1,
				BatteryPresent:    1,
				MaxCapacity:       50000,
				RemainingCapacity: 52000,
				Rate:              0,
				EstimatedTime:     0,
			},
			ntOK: true,
			want: BatteryStatus{
				Present:          true,
				ACOnline:         true,
				Percent:          100,
				RemainingSeconds: -1,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := buildWindowsBatteryStatus(tc.nt, tc.ntOK, tc.sps, tc.spsOK)
			if got != tc.want {
				t.Fatalf("buildWindowsBatteryStatus() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestComputePowerMilliwatts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		ma     int64
		mv     uint64
		wantMW int32
		wantOK bool
	}{
		{name: "zero current", ma: 0, mv: 12000, wantMW: 0, wantOK: false},
		{name: "zero voltage", ma: 1200, mv: 0, wantMW: 0, wantOK: false},
		{name: "discharging negative current", ma: -1300, mv: 11500, wantMW: 14950, wantOK: true},
		{name: "charging positive current", ma: 3000, mv: 12600, wantMW: 37800, wantOK: true},
		{name: "sub-milliwatt truncates to zero unavailable", ma: 1, mv: 500, wantMW: 0, wantOK: false},
		{name: "min int64 current saturates without overflow", ma: math.MinInt64, mv: 12000, wantMW: math.MaxInt32, wantOK: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mw, ok := computePowerMilliwatts(tc.ma, tc.mv)
			if mw != tc.wantMW || ok != tc.wantOK {
				t.Fatalf("computePowerMilliwatts(%d, %d) = (%d, %v), want (%d, %v)",
					tc.ma, tc.mv, mw, ok, tc.wantMW, tc.wantOK)
			}
		})
	}
}

func TestNormalizeBatteryStatus(t *testing.T) {
	t.Parallel()

	st := normalizeBatteryStatus(BatteryStatus{
		Present:          true,
		ACOnline:         true,
		Charging:         true,
		Discharging:      true,
		Percent:          float32(math.NaN()),
		RemainingSeconds: -50,
		PowerMilliwatts:  -100,
		HasPowerRate:     true,
	})
	want := BatteryStatus{
		Present:          true,
		ACOnline:         true,
		Charging:         true,
		Discharging:      false,
		Percent:          0,
		RemainingSeconds: -1,
		PowerMilliwatts:  0,
		HasPowerRate:     false,
	}
	if st != want {
		t.Fatalf("normalizeBatteryStatus() = %+v, want %+v", st, want)
	}
}

func TestReadBatteryStatus_HostSmoke(t *testing.T) {
	t.Parallel()

	st, err := ReadBatteryStatus(context.Background())
	if err != nil {
		t.Fatalf("ReadBatteryStatus(host) error = %v", err)
	}
	if st.Present {
		if st.Percent < 0 || st.Percent > 100 {
			t.Errorf("host battery Percent = %v, want [0, 100]", st.Percent)
		}
		if st.HasPowerRate && st.PowerMilliwatts <= 0 {
			t.Errorf("host battery HasPowerRate=true with PowerMilliwatts=%d", st.PowerMilliwatts)
		}
	}
}
