//go:build darwin

package platform

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	darwinBatteryTimeout    = 500 * time.Millisecond
	ioregUnknownTimeMinutes = 65535
)

func platformReadBatteryStatus(ctx context.Context) (BatteryStatus, error) {
	return readDarwinBatteryStatus(ctx, execDarwinIORegBattery, execDarwinPmsetBattery)
}

func readDarwinBatteryStatus(
	ctx context.Context,
	readIOReg func(context.Context) (string, error),
	readPmset func(context.Context) (string, error),
) (BatteryStatus, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return BatteryStatus{}, err
	}

	var ioregErr error
	if readIOReg != nil {
		cmdCtx, cancel := context.WithTimeout(ctx, darwinBatteryTimeout)
		out, err := readIOReg(cmdCtx)
		cancel()
		if err == nil {
			if st, ok := parseDarwinIORegBattery(out); ok {
				return st, nil
			}
		} else {
			if ctx.Err() != nil {
				return BatteryStatus{}, ctx.Err()
			}
			ioregErr = err
		}
	}

	if readPmset != nil {
		cmdCtx, cancel := context.WithTimeout(ctx, darwinBatteryTimeout)
		out, err := readPmset(cmdCtx)
		cancel()
		if err == nil {
			if st, ok := parseDarwinPmsetBattery(out); ok {
				return st, nil
			}
			if strings.TrimSpace(out) == "" && ioregErr == nil {
				return BatteryStatus{Present: false}, nil
			}
			if ioregErr != nil {
				return BatteryStatus{}, fmt.Errorf("platform: unparseable pmset battery output (ioreg=%w)", ioregErr)
			}
			return BatteryStatus{}, errors.New("platform: unparseable pmset battery output")
		}
		if ctx.Err() != nil {
			return BatteryStatus{}, ctx.Err()
		}
		if ioregErr != nil {
			return BatteryStatus{}, fmt.Errorf("platform: darwin battery probe failed: ioreg=%v, pmset=%w", ioregErr, err)
		}
		return BatteryStatus{}, fmt.Errorf("platform: pmset battery probe failed: %w", err)
	}

	if ioregErr != nil {
		return BatteryStatus{}, fmt.Errorf("platform: ioreg battery probe failed: %w", ioregErr)
	}
	return BatteryStatus{Present: false}, nil
}

func execDarwinIORegBattery(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-r", "-c", "AppleSmartBattery", "-w0").Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func execDarwinPmsetBattery(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "/usr/bin/pmset", "-g", "batt").Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// parseDarwinIORegBattery parses `ioreg -r -c AppleSmartBattery -w0` output in
// pure Go without regular expressions. Only top-level `"Key" = Value` property
// lines are inspected so nested dictionaries (e.g. BatteryData, AdapterDetails)
// never shadow top-level battery telemetry.
func parseDarwinIORegBattery(out string) (BatteryStatus, bool) {
	var (
		hasInstalled    bool
		installed       bool
		acOnline        bool
		charging        bool
		hasCurrentCap   bool
		currentCap      uint64
		hasMaxCap       bool
		maxCap          uint64
		hasRawCurrCap   bool
		rawCurrCap      uint64
		hasRawMaxCap    bool
		rawMaxCap       uint64
		hasTimeToEmpty  bool
		timeToEmpty     uint64
		hasTimeToFull   bool
		timeToFull      uint64
		hasTimeRem      bool
		timeRem         uint64
		hasInstAmp      bool
		instAmp         int64
		hasAmp          bool
		amp             int64
		voltageMV       uint64
		rawVoltageMV    uint64
		sawBatteryEntry bool
	)

	for rawLine := range strings.SplitSeq(out, "\n") {
		line := strings.TrimSpace(rawLine)
		if len(line) < 6 || line[0] != '"' {
			continue
		}
		key, val, ok := strings.Cut(line[1:], `" = `)
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)

		switch key {
		case "BatteryInstalled":
			if b, ok := parseIORegBool(val); ok {
				hasInstalled = true
				installed = b
				sawBatteryEntry = true
			}
		case "ExternalConnected":
			if b, ok := parseIORegBool(val); ok {
				acOnline = b
				sawBatteryEntry = true
			}
		case "IsCharging":
			if b, ok := parseIORegBool(val); ok {
				charging = b
				sawBatteryEntry = true
			}
		case "CurrentCapacity":
			if v, ok := parseIORegUint64(val); ok {
				hasCurrentCap = true
				currentCap = v
				sawBatteryEntry = true
			}
		case "MaxCapacity":
			if v, ok := parseIORegUint64(val); ok {
				hasMaxCap = true
				maxCap = v
				sawBatteryEntry = true
			}
		case "AppleRawCurrentCapacity":
			if v, ok := parseIORegUint64(val); ok {
				hasRawCurrCap = true
				rawCurrCap = v
				sawBatteryEntry = true
			}
		case "AppleRawMaxCapacity":
			if v, ok := parseIORegUint64(val); ok {
				hasRawMaxCap = true
				rawMaxCap = v
				sawBatteryEntry = true
			}
		case "AvgTimeToEmpty":
			if v, ok := parseIORegUint64(val); ok {
				hasTimeToEmpty = true
				timeToEmpty = v
			}
		case "AvgTimeToFull":
			if v, ok := parseIORegUint64(val); ok {
				hasTimeToFull = true
				timeToFull = v
			}
		case "TimeRemaining":
			if v, ok := parseIORegUint64(val); ok {
				hasTimeRem = true
				timeRem = v
			}
		case "InstantAmperage":
			if v, ok := parseIORegSignedInt64(val); ok {
				hasInstAmp = true
				instAmp = v
			}
		case "Amperage":
			if v, ok := parseIORegSignedInt64(val); ok {
				hasAmp = true
				amp = v
			}
		case "Voltage":
			if v, ok := parseIORegUint64(val); ok && v > 0 {
				voltageMV = v
			}
		case "AppleRawBatteryVoltage":
			if v, ok := parseIORegUint64(val); ok && v > 0 {
				rawVoltageMV = v
			}
		}
	}

	if !sawBatteryEntry {
		return BatteryStatus{}, false
	}
	if hasInstalled && !installed {
		return BatteryStatus{Present: false}, true
	}

	st := BatteryStatus{
		Present:          true,
		ACOnline:         acOnline,
		Charging:         charging,
		Discharging:      !acOnline && !charging,
		RemainingSeconds: -1,
	}

	switch {
	case hasCurrentCap && hasMaxCap && maxCap > 0:
		st.Percent = float32((float64(currentCap) * 100.0) / float64(maxCap))
	case hasRawCurrCap && hasRawMaxCap && rawMaxCap > 0:
		st.Percent = float32((float64(rawCurrCap) * 100.0) / float64(rawMaxCap))
	case hasCurrentCap && currentCap <= 100:
		st.Percent = float32(currentCap)
	}

	if st.Charging {
		if secs, ok := ioregMinutesToSeconds(timeToFull, hasTimeToFull); ok {
			st.RemainingSeconds = secs
		} else if secs, ok := ioregMinutesToSeconds(timeRem, hasTimeRem); ok {
			st.RemainingSeconds = secs
		}
	} else if st.Discharging {
		if secs, ok := ioregMinutesToSeconds(timeToEmpty, hasTimeToEmpty); ok {
			st.RemainingSeconds = secs
		} else if secs, ok := ioregMinutesToSeconds(timeRem, hasTimeRem); ok {
			st.RemainingSeconds = secs
		}
	}

	var effAmp int64
	var hasEffAmp bool
	if hasInstAmp {
		effAmp = instAmp
		hasEffAmp = true
	} else if hasAmp {
		effAmp = amp
		hasEffAmp = true
	}

	effVoltage := voltageMV
	if effVoltage == 0 {
		effVoltage = rawVoltageMV
	}

	if hasEffAmp && effAmp != 0 && effVoltage > 0 {
		if mw, ok := computePowerMilliwatts(effAmp, effVoltage); ok {
			st.PowerMilliwatts = mw
			st.HasPowerRate = true
		}
	}

	return normalizeBatteryStatus(st), true
}

// parseDarwinPmsetBattery parses `pmset -g batt` output in pure Go without
// regular expressions as a resilient fallback when `ioreg` is unavailable.
func parseDarwinPmsetBattery(out string) (BatteryStatus, bool) {
	var (
		sawHeader bool
		acOnline  bool
		foundBatt bool
		battLine  string
	)

	for rawLine := range strings.SplitSeq(out, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.Contains(line, "'AC Power'") {
			sawHeader = true
			acOnline = true
			continue
		}
		if strings.Contains(line, "'Battery Power'") {
			sawHeader = true
			acOnline = false
			continue
		}
		if strings.Contains(line, "InternalBattery") || (strings.HasPrefix(line, "-") && strings.Contains(line, "%")) {
			foundBatt = true
			battLine = line
			break
		}
	}

	if !foundBatt {
		if sawHeader {
			return BatteryStatus{Present: false}, true
		}
		return BatteryStatus{}, false
	}

	lowerLine := strings.ToLower(battLine)
	if strings.Contains(lowerLine, "present: false") {
		return BatteryStatus{Present: false}, true
	}

	pctIdx := strings.IndexByte(battLine, '%')
	if pctIdx <= 0 {
		return BatteryStatus{}, false
	}
	start := pctIdx
	for start > 0 && battLine[start-1] >= '0' && battLine[start-1] <= '9' {
		start--
	}
	if start == pctIdx {
		return BatteryStatus{}, false
	}
	pctVal, err := strconv.ParseUint(battLine[start:pctIdx], 10, 32)
	if err != nil {
		return BatteryStatus{}, false
	}

	var (
		charging    bool
		discharging bool
		remSecs     int32 = -1
	)

	afterPct := battLine[pctIdx+1:]
	for part := range strings.SplitSeq(afterPct, ";") {
		token := strings.TrimSpace(strings.ToLower(part))
		switch {
		case strings.Contains(token, "discharging"):
			discharging = true
			charging = false
		case strings.Contains(token, "not charging"):
			charging = false
		case strings.Contains(token, "finishing charge"), strings.Contains(token, "charging"):
			charging = true
			discharging = false
		case strings.Contains(token, "ac attached"):
			acOnline = true
		}

		if secs, ok := parsePmsetRemainingSeconds(token); ok {
			remSecs = secs
		}
	}

	if !acOnline && !charging {
		discharging = true
	}
	if !charging && !discharging {
		remSecs = -1
	}

	return normalizeBatteryStatus(BatteryStatus{
		Present:          true,
		ACOnline:         acOnline,
		Charging:         charging,
		Discharging:      discharging,
		Percent:          float32(pctVal),
		RemainingSeconds: remSecs,
	}), true
}

func parsePmsetRemainingSeconds(token string) (int32, bool) {
	before, _, ok := strings.Cut(token, " remaining")
	if !ok {
		return -1, false
	}
	before = strings.TrimSpace(before)
	if idx := strings.LastIndexByte(before, ' '); idx >= 0 {
		before = before[idx+1:]
	}
	hStr, mStr, ok := strings.Cut(before, ":")
	if !ok || hStr == "" || mStr == "" {
		return -1, false
	}
	h, err := strconv.ParseUint(hStr, 10, 32)
	if err != nil {
		return -1, false
	}
	m, err := strconv.ParseUint(mStr, 10, 32)
	if err != nil || m >= 60 {
		return -1, false
	}
	total := h*3600 + m*60
	if total == 0 || total > math.MaxInt32 {
		return -1, false
	}
	return int32(total), true
}

func ioregMinutesToSeconds(mins uint64, ok bool) (int32, bool) {
	if !ok || mins == 0 || mins >= ioregUnknownTimeMinutes {
		return -1, false
	}
	secs := mins * 60
	if secs > math.MaxInt32 {
		return math.MaxInt32, true
	}
	return int32(secs), true
}

func parseIORegBool(val string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "yes", "true", "1":
		return true, true
	case "no", "false", "0":
		return false, true
	default:
		return false, false
	}
}

func parseIORegUint64(val string) (uint64, bool) {
	v, err := strconv.ParseUint(strings.TrimSpace(val), 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func parseIORegSignedInt64(val string) (int64, bool) {
	s := strings.TrimSpace(val)
	if v, err := strconv.ParseInt(s, 10, 64); err == nil {
		return v, true
	}
	// Apple Silicon IORegistry emits negative InstantAmperage as unsigned 64-bit
	// two's complement (e.g. 18446744073709550316 == -1300 mA).
	if u, err := strconv.ParseUint(s, 10, 64); err == nil {
		return int64(u), true
	}
	return 0, false
}
