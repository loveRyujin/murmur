//go:build windows

package platform

import (
	"testing"
	"unsafe"
)

func TestWindowsBatteryStructABILayout(t *testing.T) {
	t.Parallel()

	var sbs systemBatteryState
	if got := unsafe.Sizeof(sbs); got != 32 {
		t.Fatalf("sizeof(systemBatteryState) = %d, want 32", got)
	}
	if got := unsafe.Offsetof(sbs.AcOnLine); got != 0 {
		t.Errorf("offsetof(AcOnLine) = %d, want 0", got)
	}
	if got := unsafe.Offsetof(sbs.BatteryPresent); got != 1 {
		t.Errorf("offsetof(BatteryPresent) = %d, want 1", got)
	}
	if got := unsafe.Offsetof(sbs.Charging); got != 2 {
		t.Errorf("offsetof(Charging) = %d, want 2", got)
	}
	if got := unsafe.Offsetof(sbs.Discharging); got != 3 {
		t.Errorf("offsetof(Discharging) = %d, want 3", got)
	}
	if got := unsafe.Offsetof(sbs.Spare1); got != 4 {
		t.Errorf("offsetof(Spare1) = %d, want 4", got)
	}
	if got := unsafe.Offsetof(sbs.Tag); got != 7 {
		t.Errorf("offsetof(Tag) = %d, want 7", got)
	}
	if got := unsafe.Offsetof(sbs.MaxCapacity); got != 8 {
		t.Errorf("offsetof(MaxCapacity) = %d, want 8", got)
	}
	if got := unsafe.Offsetof(sbs.RemainingCapacity); got != 12 {
		t.Errorf("offsetof(RemainingCapacity) = %d, want 12", got)
	}
	if got := unsafe.Offsetof(sbs.Rate); got != 16 {
		t.Errorf("offsetof(Rate) = %d, want 16", got)
	}
	if got := unsafe.Offsetof(sbs.EstimatedTime); got != 20 {
		t.Errorf("offsetof(EstimatedTime) = %d, want 20", got)
	}
	if got := unsafe.Offsetof(sbs.DefaultAlert1); got != 24 {
		t.Errorf("offsetof(DefaultAlert1) = %d, want 24", got)
	}
	if got := unsafe.Offsetof(sbs.DefaultAlert2); got != 28 {
		t.Errorf("offsetof(DefaultAlert2) = %d, want 28", got)
	}

	var sps systemPowerStatus
	if got := unsafe.Sizeof(sps); got != 12 {
		t.Fatalf("sizeof(systemPowerStatus) = %d, want 12", got)
	}
	if got := unsafe.Offsetof(sps.BatteryLifeTime); got != 4 {
		t.Errorf("offsetof(BatteryLifeTime) = %d, want 4", got)
	}
	if got := unsafe.Offsetof(sps.BatteryFullLifeTime); got != 8 {
		t.Errorf("offsetof(BatteryFullLifeTime) = %d, want 8", got)
	}
}
