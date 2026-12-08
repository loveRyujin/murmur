//go:build darwin

package platform

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	darwinGPUTimeout     = 500 * time.Millisecond
	darwinIORegMaxOutput = 2 << 20 // 2 MiB output cap
)

type darwinGPUReader struct {
	runIOReg func(context.Context) ([]byte, error)
}

func platformGPUDemandGated() bool {
	return true
}

func newPlatformGPUReader() GPUReader {
	return &darwinGPUReader{
		runIOReg: execDarwinIORegGPU,
	}
}

func (r *darwinGPUReader) Sample(ctx context.Context) ([]GPUAdapterStatus, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	run := r.runIOReg
	if run == nil {
		run = execDarwinIORegGPU
	}

	cmdCtx, cancel := context.WithTimeout(ctx, darwinGPUTimeout)
	out, err := run(cmdCtx)
	cancel()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("platform: darwin ioreg gpu probe failed: %w", err)
	}
	return parseDarwinIORegGPU(out), nil
}

func (r *darwinGPUReader) Close() error {
	return nil
}

func execDarwinIORegGPU(ctx context.Context) ([]byte, error) {
	return execBoundedCommand(ctx, darwinIORegMaxOutput, "/usr/sbin/ioreg", "-r", "-c", "IOAccelerator", "-d", "1", "-w0")
}

func execBoundedCommand(ctx context.Context, maxBytes int, name string, args ...string) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	cmdCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, name, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	data, readErr := io.ReadAll(io.LimitReader(stdout, int64(maxBytes)+1))
	truncated := false
	if len(data) > maxBytes {
		truncated = true
		data = data[:maxBytes]
		// Close read end and cancel child context so the child cannot stall
		// writing to a full pipe before cmd.Wait reaps it.
		_ = stdout.Close()
		cancel()
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if readErr != nil {
		return nil, readErr
	}
	if waitErr != nil && !truncated {
		return nil, waitErr
	}
	return data, nil
}

// parseDarwinIORegGPU parses the output of `/usr/sbin/ioreg -r -c IOAccelerator -d 1 -w0`
// into ranked hardware [GPUAdapterStatus] entries using pure-Go byte scanning
// (zero regexp and immune to arbitrarily long IOReportLegend lines).
func parseDarwinIORegGPU(data []byte) []GPUAdapterStatus {
	if len(data) == 0 {
		return nil
	}

	var (
		results []GPUAdapterStatus
		cur     darwinGPUBlock
		inBlock bool
	)

	flush := func() {
		if !inBlock {
			return
		}
		if st, ok := cur.build(); ok {
			results = append(results, st)
		}
		cur = darwinGPUBlock{}
		inBlock = false
	}

	rest := data
	for len(rest) > 0 {
		var line []byte
		if idx := bytes.IndexByte(rest, '\n'); idx >= 0 {
			line = rest[:idx]
			rest = rest[idx+1:]
		} else {
			line = rest
			rest = nil
		}
		line = bytes.TrimRight(line, "\r")
		stripped := bytes.TrimSpace(stripIORegTreePrefix(line))
		if len(stripped) == 0 {
			continue
		}

		// IOAccelerator header starts with "+-o " (optionally preceded by spaces or '|' tree prefixes).
		if bytes.HasPrefix(stripped, []byte("+-o ")) {
			flush()
			cur = parseDarwinAcceleratorHeader(stripped)
			inBlock = true
			continue
		}
		if !inBlock {
			continue
		}

		// Parse relevant quoted key = value lines inside the IOAccelerator block.
		key, val, ok := splitDarwinIORegKV(stripped)
		if !ok {
			continue
		}
		switch string(key) {
		case "model":
			if s, ok := parseDarwinIORegQuotedString(val); ok && s != "" {
				cur.model = s
			}
		case "IOClass":
			if s, ok := parseDarwinIORegQuotedString(val); ok && s != "" {
				cur.ioClass = s
			}
		case "VRAM,totalMB":
			if mb, ok := parseDarwinIORegUint64(val); ok && mb > 0 {
				cur.vramTotalBytes = mb << 20
			}
		case "VRAM,totalsize":
			if total, ok := parseDarwinIORegUint64(val); ok && total > 0 && cur.vramTotalBytes == 0 {
				cur.vramTotalBytes = total
			}
		case "gpu-core-count":
			if cores, ok := parseDarwinIORegUint64(val); ok && cores > 0 {
				cur.coreCount = uint32(min(cores, math.MaxUint32))
			}
		case "PerformanceStatistics":
			parseDarwinPerfStats(val, &cur)
		}
	}
	flush()

	return rankGPUAdapters(results)
}

type darwinGPUBlock struct {
	headerName     string
	registryID     string
	ioClass        string
	model          string
	vramTotalBytes uint64
	coreCount      uint32

	hasDeviceUtil    bool
	deviceUtil       float32
	hasRendererUtil  bool
	rendererUtil     float32
	hasTilerUtil     bool
	tilerUtil        float32
	hasVRAMUsed      bool
	vramUsedBytes    uint64
	hasInUseSysMem   bool
	inUseSysMemBytes uint64
	hasAllocSysMem   bool
	allocSysMemBytes uint64
}

func (b *darwinGPUBlock) build() (GPUAdapterStatus, bool) {
	if !b.hasDeviceUtil && !b.hasRendererUtil && !b.hasTilerUtil && !b.hasVRAMUsed && !b.hasInUseSysMem && b.model == "" {
		return GPUAdapterStatus{}, false
	}

	name := strings.TrimSpace(b.model)
	if name == "" {
		name = strings.TrimSpace(b.ioClass)
	}
	if name == "" {
		name = strings.TrimSpace(b.headerName)
	}
	if name == "" {
		return GPUAdapterStatus{}, false
	}

	id := strings.TrimSpace(b.registryID)
	if id == "" {
		id = strings.TrimSpace(b.ioClass)
	}
	if id == "" {
		id = name
	}

	var util float32
	switch {
	case b.hasDeviceUtil:
		util = b.deviceUtil
	case b.hasRendererUtil:
		util = b.rendererUtil
	case b.hasTilerUtil:
		util = b.tilerUtil
	}

	var vramUsed, sharedUsed uint64
	if b.hasVRAMUsed {
		vramUsed = b.vramUsedBytes
		if b.hasInUseSysMem {
			sharedUsed = b.inUseSysMemBytes
		} else if b.hasAllocSysMem {
			sharedUsed = b.allocSysMemBytes
		}
	} else {
		// Apple Silicon unified memory: "In use system memory" reflects active
		// GPU working set, and "Alloc system memory" reflects total allocated
		// unified GPU memory.
		if b.hasInUseSysMem {
			vramUsed = b.inUseSysMemBytes
		}
		if b.hasAllocSysMem {
			sharedUsed = b.allocSysMemBytes
		}
	}

	var (
		engines     [MaxGPUEngines]GPUEngineUsage
		engineCount uint8
	)
	if b.hasRendererUtil {
		engines[engineCount] = GPUEngineUsage{
			Kind:        GPUEngineRenderer,
			UtilPercent: clampGPUPercent(b.rendererUtil),
		}
		engineCount++
	}
	if b.hasTilerUtil {
		engines[engineCount] = GPUEngineUsage{
			Kind:        GPUEngineTiler,
			UtilPercent: clampGPUPercent(b.tilerUtil),
		}
		engineCount++
	}

	isDiscrete := b.vramTotalBytes >= discreteVRAMThreshold

	return GPUAdapterStatus{
		ID:              id,
		Name:            name,
		UtilPercent:     clampGPUPercent(util),
		VRAMUsedBytes:   vramUsed,
		VRAMTotalBytes:  b.vramTotalBytes,
		SharedUsedBytes: sharedUsed,
		CoreCount:       b.coreCount,
		Engines:         engines,
		EngineCount:     engineCount,
		IsDiscrete:      isDiscrete,
		Valid:           true,
	}, true
}

func stripIORegTreePrefix(line []byte) []byte {
	i := 0
	for i < len(line) {
		switch line[i] {
		case ' ', '\t', '|':
			i++
		default:
			return line[i:]
		}
	}
	return nil
}

func parseDarwinAcceleratorHeader(line []byte) darwinGPUBlock {
	var b darwinGPUBlock
	rest := bytes.TrimPrefix(line, []byte("+-o "))
	if nameBytes, meta, ok := bytes.Cut(rest, []byte("<")); ok {
		b.headerName = strings.TrimSpace(string(nameBytes))
		if _, afterID, hasID := bytes.Cut(meta, []byte("id ")); hasID {
			idField := afterID
			if comma := bytes.IndexAny(idField, ",>"); comma >= 0 {
				idField = idField[:comma]
			}
			b.registryID = strings.TrimSpace(string(idField))
		}
	} else {
		b.headerName = strings.TrimSpace(string(rest))
	}
	return b
}

func splitDarwinIORegKV(trimmed []byte) (key, val []byte, ok bool) {
	if len(trimmed) < 4 || trimmed[0] != '"' {
		return nil, nil, false
	}
	endQuote := bytes.IndexByte(trimmed[1:], '"')
	if endQuote < 0 {
		return nil, nil, false
	}
	key = trimmed[1 : 1+endQuote]
	rest := bytes.TrimSpace(trimmed[2+endQuote:])
	if len(rest) == 0 || rest[0] != '=' {
		return nil, nil, false
	}
	val = bytes.TrimSpace(rest[1:])
	return key, val, true
}

func parseDarwinIORegQuotedString(val []byte) (string, bool) {
	if len(val) < 2 || val[0] != '"' {
		return "", false
	}
	end := bytes.IndexByte(val[1:], '"')
	if end < 0 {
		return "", false
	}
	return string(val[1 : 1+end]), true
}

func parseDarwinIORegUint64(val []byte) (uint64, bool) {
	s := strings.TrimSpace(string(val))
	if s == "" {
		return 0, false
	}
	// Handle occasional hex format or decimal integer.
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		n, err := strconv.ParseUint(s[2:], 16, 64)
		return n, err == nil
	}
	n, err := strconv.ParseUint(s, 10, 64)
	return n, err == nil
}

func parseDarwinPerfStats(val []byte, b *darwinGPUBlock) {
	if len(val) < 2 || val[0] != '{' {
		return
	}
	inner := val[1:]
	if closeIdx := bytes.LastIndexByte(inner, '}'); closeIdx >= 0 {
		inner = inner[:closeIdx]
	}

	// Scan `"key"=value` entries separated by commas.
	for len(inner) > 0 {
		quoteStart := bytes.IndexByte(inner, '"')
		if quoteStart < 0 {
			break
		}
		inner = inner[quoteStart+1:]
		quoteEnd := bytes.IndexByte(inner, '"')
		if quoteEnd < 0 {
			break
		}
		key := inner[:quoteEnd]
		inner = inner[quoteEnd+1:]

		eq := bytes.IndexByte(inner, '=')
		if eq < 0 {
			break
		}
		inner = inner[eq+1:]

		var rawVal []byte
		if comma := bytes.IndexByte(inner, ','); comma >= 0 {
			rawVal = bytes.TrimSpace(inner[:comma])
			inner = inner[comma+1:]
		} else {
			rawVal = bytes.TrimSpace(inner)
			inner = nil
		}

		switch string(key) {
		case "Device Utilization %":
			if f, err := strconv.ParseFloat(string(rawVal), 32); err == nil {
				b.deviceUtil = float32(f)
				b.hasDeviceUtil = true
			}
		case "Renderer Utilization %":
			if f, err := strconv.ParseFloat(string(rawVal), 32); err == nil {
				b.rendererUtil = float32(f)
				b.hasRendererUtil = true
			}
		case "Tiler Utilization %":
			if f, err := strconv.ParseFloat(string(rawVal), 32); err == nil {
				b.tilerUtil = float32(f)
				b.hasTilerUtil = true
			}
		case "vramUsedBytes":
			if n, ok := parseDarwinIORegUint64(rawVal); ok {
				b.vramUsedBytes = n
				b.hasVRAMUsed = true
			}
		case "In use system memory":
			if n, ok := parseDarwinIORegUint64(rawVal); ok {
				b.inUseSysMemBytes = n
				b.hasInUseSysMem = true
			}
		case "Alloc system memory":
			if n, ok := parseDarwinIORegUint64(rawVal); ok {
				b.allocSysMemBytes = n
				b.hasAllocSysMem = true
			}
		}
	}
}
