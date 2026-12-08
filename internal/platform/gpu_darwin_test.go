//go:build darwin

package platform

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestParseDarwinIORegGPU_AppleSilicon(t *testing.T) {
	t.Parallel()

	// Include a huge >80 KiB IOReportLegend line to prove line-length resilience.
	hugeLegend := `"IOReportLegend" = (` + strings.Repeat(`{"k"="v"},`, 9000) + `{})`
	fixture := strings.Join([]string{
		`+-o AGXAcceleratorG17X  <class AGXAcceleratorG17X, id 0x100000691, registered, matched, active, busy 0 (10146 ms), retain 131>`,
		`    {`,
		`      "IOMatchedAtBoot" = Yes`,
		`      "PerformanceStatistics" = {"In use system memory (driver)"=0,"Alloc system memory"=10126508032,"Tiler Utilization %"=3,"Renderer Utilization %"=7,"Device Utilization %"=5,"In use system memory"=765558784}`,
		`      "gpu-core-count" = 20`,
		`      "model" = "Apple M5 Pro"`,
		`      "IOClass" = "AGXAcceleratorG17X"`,
		`      ` + hugeLegend,
		`    }`,
	}, "\n")

	got := parseDarwinIORegGPU([]byte(fixture))
	if len(got) != 1 {
		t.Fatalf("len(got) = %d, want 1", len(got))
	}
	a := got[0]
	if a.ID != "0x100000691" {
		t.Errorf("ID = %q, want 0x100000691", a.ID)
	}
	if a.Name != "Apple M5 Pro" {
		t.Errorf("Name = %q, want Apple M5 Pro", a.Name)
	}
	if a.UtilPercent != 5 {
		t.Errorf("UtilPercent = %v, want 5", a.UtilPercent)
	}
	if a.VRAMUsedBytes != 765558784 {
		t.Errorf("VRAMUsedBytes = %d, want 765558784", a.VRAMUsedBytes)
	}
	if a.VRAMTotalBytes != 0 {
		t.Errorf("VRAMTotalBytes = %d, want 0 (unified memory)", a.VRAMTotalBytes)
	}
	if a.SharedUsedBytes != 10126508032 {
		t.Errorf("SharedUsedBytes = %d, want 10126508032", a.SharedUsedBytes)
	}
	if a.CoreCount != 20 {
		t.Errorf("CoreCount = %d, want 20", a.CoreCount)
	}
	if a.EngineCount != 2 ||
		a.Engines[0] != (GPUEngineUsage{Kind: GPUEngineRenderer, UtilPercent: 7}) ||
		a.Engines[1] != (GPUEngineUsage{Kind: GPUEngineTiler, UtilPercent: 3}) {
		t.Errorf("Engines = (count=%d, %+v), want [(Renderer,7), (Tiler,3)]", a.EngineCount, a.Engines[:a.EngineCount])
	}
	if a.IsDiscrete {
		t.Error("IsDiscrete = true, want false for Apple Silicon unified memory")
	}
	if !a.Valid {
		t.Error("Valid = false, want true")
	}
}

func TestParseDarwinIORegGPU_MultiGPUDiscreteAndIntegrated(t *testing.T) {
	t.Parallel()

	fixture := `
+-o IntelAccelerator  <class IntelAccelerator, id 0x100000401, registered, matched, active>
    {
      "model" = "Intel UHD Graphics 630"
      "VRAM,totalMB" = 128
      "PerformanceStatistics" = {"Renderer Utilization %"=14,"In use system memory"=268435456}
    }
+-o AMDRadeonX6000_AMDNavi14GraphicsAccelerator  <class AMDRadeonX6000_AMDNavi14GraphicsAccelerator, id 0x100000502, registered, matched, active>
    {
      "model" = "AMD Radeon Pro 5500M"
      "VRAM,totalMB" = 8192
      "PerformanceStatistics" = {"Device Utilization %"=68,"Renderer Utilization %"=42,"vramUsedBytes"=3221225472,"Alloc system memory"=536870912}
    }
`

	got := parseDarwinIORegGPU([]byte(fixture))
	if len(got) != 2 {
		t.Fatalf("len(got) = %d, want 2", len(got))
	}

	// Discrete GPU must rank first ahead of integrated GPU.
	if got[0].ID != "0x100000502" || got[0].Name != "AMD Radeon Pro 5500M" || !got[0].IsDiscrete {
		t.Fatalf("got[0] = %+v, want discrete AMD Radeon Pro 5500M", got[0])
	}
	if got[0].UtilPercent != 68 {
		t.Errorf("got[0].UtilPercent = %v, want 68", got[0].UtilPercent)
	}
	if got[0].VRAMUsedBytes != 3221225472 || got[0].VRAMTotalBytes != 8192<<20 {
		t.Errorf("got[0] VRAM = (%d / %d), want (3221225472 / %d)", got[0].VRAMUsedBytes, got[0].VRAMTotalBytes, uint64(8192)<<20)
	}
	if got[0].SharedUsedBytes != 536870912 {
		t.Errorf("got[0].SharedUsedBytes = %d, want 536870912", got[0].SharedUsedBytes)
	}

	// Integrated GPU falls back to Renderer Utilization % when Device Utilization % is absent.
	if got[1].ID != "0x100000401" || got[1].Name != "Intel UHD Graphics 630" || got[1].IsDiscrete {
		t.Fatalf("got[1] = %+v, want integrated Intel UHD Graphics 630", got[1])
	}
	if got[1].UtilPercent != 14 {
		t.Errorf("got[1].UtilPercent = %v, want 14 (Renderer fallback)", got[1].UtilPercent)
	}
}

func TestDarwinGPUReader_ErrorAndEmpty(t *testing.T) {
	t.Parallel()

	wantErr := errors.New("ioreg failed")
	r := &darwinGPUReader{
		runIOReg: func(context.Context) ([]byte, error) {
			return nil, wantErr
		},
	}
	if _, err := r.Sample(t.Context()); !errors.Is(err, wantErr) {
		t.Fatalf("Sample() err = %v, want %v", err, wantErr)
	}

	empty := &darwinGPUReader{
		runIOReg: func(context.Context) ([]byte, error) {
			return nil, nil
		},
	}
	got, err := empty.Sample(t.Context())
	if err != nil {
		t.Fatalf("Sample(empty) err = %v, want nil", err)
	}
	if len(got) != 0 {
		t.Fatalf("Sample(empty) len = %d, want 0", len(got))
	}
}

func TestParseDarwinIORegGPU_IndentedTreePrefixedHeaders(t *testing.T) {
	t.Parallel()

	fixture := `
| |   +-o IOUserClient  <class IOUserClient, id 0x100000100, registered>
| |   | {
| |   |   "IOClass" = "IOUserClient"
| |   | }
| |   +-o AGXAcceleratorG17X  <class AGXAcceleratorG17X, id 0x100000691, registered, matched, active>
| |       {
| |         "model" = "Apple M5 Pro"
| |         "PerformanceStatistics" = {"Device Utilization %"=27,"In use system memory"=536870912,"Alloc system memory"=2147483648}
| |       }
`
	got := parseDarwinIORegGPU([]byte(fixture))
	if len(got) != 1 {
		t.Fatalf("len(got) = %d, want 1", len(got))
	}
	if got[0].ID != "0x100000691" || got[0].Name != "Apple M5 Pro" || got[0].UtilPercent != 27 {
		t.Fatalf("got[0] = %+v, want Apple M5 Pro @ 27%%", got[0])
	}
	if got[0].VRAMUsedBytes != 536870912 || got[0].SharedUsedBytes != 2147483648 {
		t.Fatalf("got[0] memory = (%d, %d), want (536870912, 2147483648)", got[0].VRAMUsedBytes, got[0].SharedUsedBytes)
	}
}

func TestExecBoundedCommand_TruncatesWithoutPipeDeadlock(t *testing.T) {
	t.Parallel()

	// Stream an unbounded command through a small 1 KiB cap; closing stdout +
	// canceling cmdCtx must reap the child promptly without stalling on a full pipe.
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	const capBytes = 1024
	start := time.Now()
	data, err := execBoundedCommand(ctx, capBytes, "/usr/bin/yes", "gpu-probe-line")
	if err != nil {
		t.Fatalf("execBoundedCommand(yes) unexpected error: %v", err)
	}
	if len(data) != capBytes {
		t.Fatalf("len(data) = %d, want %d", len(data), capBytes)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("execBoundedCommand took %v, expected prompt exit without pipe stall", elapsed)
	}
}
