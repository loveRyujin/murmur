//go:build darwin

package platform

import (
	"context"
	"errors"
	"math"
	"testing"
)

func TestParseDarwinIORegBattery(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		output string
		want   BatteryStatus
		wantOK bool
	}{
		{
			name:   "empty output on desktop mac",
			output: "",
			want:   BatteryStatus{},
			wantOK: false,
		},
		{
			name: "battery not installed",
			output: `+-o AppleSmartBattery  <class AppleSmartBattery>
    {
      "BatteryInstalled" = No
      "ExternalConnected" = Yes
    }`,
			want:   BatteryStatus{Present: false},
			wantOK: true,
		},
		{
			name: "apple silicon discharging with two complement negative InstantAmperage",
			output: `+-o AppleSmartBattery  <class AppleSmartBattery>
    {
      "BatteryInstalled" = Yes
      "ExternalConnected" = No
      "IsCharging" = No
      "CurrentCapacity" = 64
      "MaxCapacity" = 100
      "AppleRawCurrentCapacity" = 5400
      "AppleRawMaxCapacity" = 8850
      "AvgTimeToEmpty" = 260
      "AvgTimeToFull" = 65535
      "InstantAmperage" = 18446744073709550316
      "Voltage" = 11500
      "BatteryData" = {"MaxCapacity"=50,"Voltage"=9999}
    }`,
			want: BatteryStatus{
				Present:          true,
				ACOnline:         false,
				Charging:         false,
				Discharging:      true,
				Percent:          64,
				RemainingSeconds: 260 * 60,
				PowerMilliwatts:  14950, // |-1300 mA * 11500 mV| / 1000
				HasPowerRate:     true,
			},
			wantOK: true,
		},
		{
			name: "apple silicon charging with AvgTimeToFull and positive InstantAmperage",
			output: `+-o AppleSmartBattery  <class AppleSmartBattery>
    {
      "BatteryInstalled" = Yes
      "ExternalConnected" = Yes
      "IsCharging" = Yes
      "CurrentCapacity" = 72
      "MaxCapacity" = 100
      "AvgTimeToEmpty" = 65535
      "AvgTimeToFull" = 45
      "InstantAmperage" = 2400
      "Voltage" = 12500
    }`,
			want: BatteryStatus{
				Present:          true,
				ACOnline:         true,
				Charging:         true,
				Discharging:      false,
				Percent:          72,
				RemainingSeconds: 45 * 60,
				PowerMilliwatts:  30000,
				HasPowerRate:     true,
			},
			wantOK: true,
		},
		{
			name: "plugged in holding at 80 percent with unknown 65535 time and zero amperage",
			output: `+-o AppleSmartBattery  <class AppleSmartBattery>
    {
      "BatteryInstalled" = Yes
      "ExternalConnected" = Yes
      "IsCharging" = No
      "FullyCharged" = No
      "CurrentCapacity" = 80
      "MaxCapacity" = 100
      "AvgTimeToEmpty" = 65535
      "AvgTimeToFull" = 65535
      "TimeRemaining" = 65535
      "InstantAmperage" = 0
      "Voltage" = 12346
    }`,
			want: BatteryStatus{
				Present:          true,
				ACOnline:         true,
				Charging:         false,
				Discharging:      false,
				Percent:          80,
				RemainingSeconds: -1,
				PowerMilliwatts:  0,
				HasPowerRate:     false,
			},
			wantOK: true,
		},
		{
			name: "intel mac raw mAh capacity with signed negative InstantAmperage",
			output: `+-o AppleSmartBattery  <class AppleSmartBattery>
    {
      "BatteryInstalled" = Yes
      "ExternalConnected" = No
      "IsCharging" = No
      "CurrentCapacity" = 4200
      "MaxCapacity" = 5000
      "AvgTimeToEmpty" = 65535
      "TimeRemaining" = 185
      "InstantAmperage" = -1200
      "Voltage" = 11200
    }`,
			want: BatteryStatus{
				Present:          true,
				ACOnline:         false,
				Charging:         false,
				Discharging:      true,
				Percent:          84,
				RemainingSeconds: 185 * 60,
				PowerMilliwatts:  13440,
				HasPowerRate:     true,
			},
			wantOK: true,
		},
		{
			name: "fallback to AppleRawCurrentCapacity and AppleRawMaxCapacity when MaxCapacity zero",
			output: `+-o AppleSmartBattery  <class AppleSmartBattery>
    {
      "BatteryInstalled" = Yes
      "ExternalConnected" = Yes
      "IsCharging" = No
      "CurrentCapacity" = 0
      "MaxCapacity" = 0
      "AppleRawCurrentCapacity" = 4000
      "AppleRawMaxCapacity" = 8000
      "Amperage" = 1000
      "AppleRawBatteryVoltage" = 12000
    }`,
			want: BatteryStatus{
				Present:          true,
				ACOnline:         true,
				Charging:         false,
				Discharging:      false,
				Percent:          50,
				RemainingSeconds: -1,
				PowerMilliwatts:  12000,
				HasPowerRate:     true,
			},
			wantOK: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := parseDarwinIORegBattery(tc.output)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v (got=%+v)", ok, tc.wantOK, got)
			}
			if !ok {
				return
			}
			if got.Present != tc.want.Present ||
				got.ACOnline != tc.want.ACOnline ||
				got.Charging != tc.want.Charging ||
				got.Discharging != tc.want.Discharging ||
				math.Abs(float64(got.Percent-tc.want.Percent)) > 0.01 ||
				got.RemainingSeconds != tc.want.RemainingSeconds ||
				got.PowerMilliwatts != tc.want.PowerMilliwatts ||
				got.HasPowerRate != tc.want.HasPowerRate {
				t.Fatalf("parseDarwinIORegBattery() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestParseDarwinPmsetBattery(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		output string
		want   BatteryStatus
		wantOK bool
	}{
		{
			name:   "desktop mac ac power header only",
			output: "Now drawing from 'AC Power'\n",
			want:   BatteryStatus{Present: false},
			wantOK: true,
		},
		{
			name:   "empty output",
			output: "",
			want:   BatteryStatus{},
			wantOK: false,
		},
		{
			name: "discharging with remaining time",
			output: "Now drawing from 'Battery Power'\n" +
				" -InternalBattery-0 (id=5439587)\t64%; discharging; 4:20 remaining present: true\n",
			want: BatteryStatus{
				Present:          true,
				ACOnline:         false,
				Charging:         false,
				Discharging:      true,
				Percent:          64,
				RemainingSeconds: 4*3600 + 20*60,
			},
			wantOK: true,
		},
		{
			name: "discharging with no estimate",
			output: "Now drawing from 'Battery Power'\n" +
				" -InternalBattery-0 (id=5439587)\t51%; discharging; (no estimate) present: true\n",
			want: BatteryStatus{
				Present:          true,
				ACOnline:         false,
				Charging:         false,
				Discharging:      true,
				Percent:          51,
				RemainingSeconds: -1,
			},
			wantOK: true,
		},
		{
			name: "charging with remaining time",
			output: "Now drawing from 'AC Power'\n" +
				" -InternalBattery-0 (id=5439587)\t72%; charging; 0:45 remaining present: true\n",
			want: BatteryStatus{
				Present:          true,
				ACOnline:         true,
				Charging:         true,
				Discharging:      false,
				Percent:          72,
				RemainingSeconds: 45 * 60,
			},
			wantOK: true,
		},
		{
			name: "plugged in not charging",
			output: "Now drawing from 'AC Power'\n" +
				" -InternalBattery-0 (id=5439587)\t80%; AC attached; not charging present: true\n",
			want: BatteryStatus{
				Present:          true,
				ACOnline:         true,
				Charging:         false,
				Discharging:      false,
				Percent:          80,
				RemainingSeconds: -1,
			},
			wantOK: true,
		},
		{
			name: "fully charged with 0:00 remaining",
			output: "Now drawing from 'AC Power'\n" +
				" -InternalBattery-0 (id=5439587)\t100%; charged; 0:00 remaining present: true\n",
			want: BatteryStatus{
				Present:          true,
				ACOnline:         true,
				Charging:         false,
				Discharging:      false,
				Percent:          100,
				RemainingSeconds: -1,
			},
			wantOK: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := parseDarwinPmsetBattery(tc.output)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v (got=%+v)", ok, tc.wantOK, got)
			}
			if !ok {
				return
			}
			if got != tc.want {
				t.Fatalf("parseDarwinPmsetBattery() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestReadDarwinBatteryStatus_FallbackAndErrors(t *testing.T) {
	t.Parallel()

	t.Run("ioreg error falls back to pmset", func(t *testing.T) {
		t.Parallel()
		st, err := readDarwinBatteryStatus(
			context.Background(),
			func(context.Context) (string, error) { return "", errors.New("ioreg missing") },
			func(context.Context) (string, error) {
				return "Now drawing from 'Battery Power'\n -InternalBattery-0 (id=1)\t55%; discharging; 2:10 remaining present: true\n", nil
			},
		)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if !st.Present || st.Percent != 55 || !st.Discharging || st.RemainingSeconds != 2*3600+10*60 {
			t.Fatalf("got = %+v", st)
		}
	})

	t.Run("empty ioreg falls back to pmset desktop", func(t *testing.T) {
		t.Parallel()
		st, err := readDarwinBatteryStatus(
			context.Background(),
			func(context.Context) (string, error) { return "", nil },
			func(context.Context) (string, error) { return "Now drawing from 'AC Power'\n", nil },
		)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if st.Present {
			t.Fatalf("desktop mac Present = true, want false")
		}
	})

	t.Run("malformed non-empty pmset output returns error", func(t *testing.T) {
		t.Parallel()
		_, err := readDarwinBatteryStatus(
			context.Background(),
			func(context.Context) (string, error) { return "", nil },
			func(context.Context) (string, error) { return "pmset: unexpected warning output\n", nil },
		)
		if err == nil {
			t.Fatal("expected error for malformed non-empty pmset output")
		}
	})

	t.Run("ioreg error with malformed pmset output wraps ioreg error", func(t *testing.T) {
		t.Parallel()
		ioregBoom := errors.New("ioreg unavailable")
		_, err := readDarwinBatteryStatus(
			context.Background(),
			func(context.Context) (string, error) { return "", ioregBoom },
			func(context.Context) (string, error) { return "unexpected pmset text\n", nil },
		)
		if !errors.Is(err, ioregBoom) {
			t.Fatalf("err = %v, want wrapped %v", err, ioregBoom)
		}
	})

	t.Run("empty ioreg and empty pmset returns no battery without error", func(t *testing.T) {
		t.Parallel()
		st, err := readDarwinBatteryStatus(
			context.Background(),
			func(context.Context) (string, error) { return "", nil },
			func(context.Context) (string, error) { return "   \n", nil },
		)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if st.Present {
			t.Fatalf("Present = true, want false")
		}
	})

	t.Run("both fail returns error", func(t *testing.T) {
		t.Parallel()
		_, err := readDarwinBatteryStatus(
			context.Background(),
			func(context.Context) (string, error) { return "", errors.New("ioreg fail") },
			func(context.Context) (string, error) { return "", errors.New("pmset fail") },
		)
		if err == nil {
			t.Fatal("expected error when both ioreg and pmset fail")
		}
	})

	t.Run("canceled context returns ctx err", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := ReadBatteryStatus(ctx)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("ReadBatteryStatus(canceled) err = %v, want context.Canceled", err)
		}
	})
}
