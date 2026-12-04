package tray

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"

	"murmur/internal/collector"
	"murmur/internal/model"
)

const (
	// IconSize is the width and height in pixels of Murmur's taskbar status icon.
	IconSize = 32

	// LoadWarnPercent is the integer utilization threshold [70, 84] where normal
	// cyan-blue/teal indicators transition to warning amber.
	LoadWarnPercent = 70
	// LoadCritPercent is the integer utilization threshold [85, 100] where
	// indicators transition to critical coral red, matching internal/ui/theme.
	LoadCritPercent = 85

	initialPNGCap = 2048
	trackAlpha    = 60

	// 5-character 4x7 text grid coordinates on the 32x32 canvas:
	// 5 * 4px glyphs + 4 * 2px gaps = 28px width, centered with 2px left/right margins.
	textStartX  = 2
	textStrideX = GlyphWidth + 2 // 6px per character cell
	textTopY    = 5              // rows 5..11 (upper half < 16)
	textBottomY = 20             // rows 20..26 (lower half >= 16)
)

type rgbColor struct {
	r, g, b uint8
}

var (
	colorTrack      = rgbColor{r: 148, g: 163, b: 184} // Slate track (#94A3B8)
	colorNormalCPU  = rgbColor{r: 56, g: 189, b: 248}  // Cyan-blue (#38BDF8)
	colorNormalMem  = rgbColor{r: 45, g: 212, b: 191}  // Cyan-teal (#2DD4BF)
	colorWarnAmber  = rgbColor{r: 251, g: 191, b: 36}  // Warning amber (#FBBF24)
	colorCritCoral  = rgbColor{r: 248, g: 113, b: 113} // Critical coral (#F87171)
	colorTextBright = rgbColor{r: 226, g: 232, b: 240} // Crisp ice-white (#E2E8F0)
	colorTextMuted  = rgbColor{r: 148, g: 163, b: 184} // Idle muted slate (#94A3B8)
)

// noCopy flags accidental value copies under `go vet` copylocks.
type noCopy struct{}

func (*noCopy) Lock()   {}
func (*noCopy) Unlock() {}

// singleEncoderPool retains a single *png.EncoderBuffer across encodes so the
// ~68 KB zlib dictionary is never dropped across Go GC cycles (unlike sync.Pool).
type singleEncoderPool struct {
	buf *png.EncoderBuffer
}

func (p *singleEncoderPool) Get() *png.EncoderBuffer {
	b := p.buf
	p.buf = nil
	return b
}

func (p *singleEncoderPool) Put(b *png.EncoderBuffer) {
	p.buf = b
}

// ErrUnsupportedTrayStyle indicates an unrecognized or uninitialized
// [model.TrayStyle]. It wraps [model.ErrInvalidTrayStyle] so callers can match
// either sentinel via [errors.Is].
var ErrUnsupportedTrayStyle = fmt.Errorf("tray: unsupported style: %w", model.ErrInvalidTrayStyle)

// Painter renders Murmur's four 32x32 taskbar status icon modes onto a
// preallocated RGBA canvas with a deterministic uint64 dirty-signature
// short-circuit.
//
// UI thread discipline: Painter is NOT safe for concurrent use. It MUST be
// owned and invoked exclusively on the Viva UI main thread (inside
// Config.OnWake after SnapshotMailbox.Consume) before passing
// app.StatusIcon{Size: IconSize, RGBA: rgba} to StatusItem.SetIcon.
//
// Primary steady-state path: [Painter.RenderStraightRGBA] produces 32x32
// straight (non-premultiplied) RGBA bytes directly for Viva's app.StatusIcon
// in 0 allocs/op without ever initializing compress/flate PNG buffers (~833 KB).
// [Painter.Render] lazily initializes PNG encoding only when diagnostic or
// export PNG output is explicitly requested. Do not copy a Painter after first use.
type Painter struct {
	noCopy      noCopy
	canvas      *image.RGBA
	pngBuf      bytes.Buffer
	cachedPNG   []byte
	pool        singleEncoderPool
	enc         png.Encoder
	lastSig     uint64
	hasSig      bool
	hasStraight bool
	hasPNG      bool
	straight    [IconSize * IconSize * 4]byte
}

// NewPainter returns a [Painter] with preallocated 32x32 RGBA pixel storage.
// PNG encoder buffers remain unallocated until [Painter.Render] is called.
func NewPainter() *Painter {
	return &Painter{
		canvas: image.NewRGBA(image.Rect(0, 0, IconSize, IconSize)),
	}
}

func (p *Painter) ensureCanvas() {
	if p.canvas == nil {
		p.canvas = image.NewRGBA(image.Rect(0, 0, IconSize, IconSize))
	}
}

func (p *Painter) ensurePNG() {
	p.ensureCanvas()
	if p.enc.BufferPool == nil {
		p.enc.CompressionLevel = png.BestSpeed
		p.enc.BufferPool = &p.pool
	}
	if p.cachedPNG == nil {
		p.cachedPNG = make([]byte, 0, initialPNGCap)
		p.pngBuf.Grow(initialPNGCap)
	}
}

// Reset invalidates cached dirty-detection signatures and clears buffered state
// while retaining preallocated pixel buffers for subsequent renders.
func (p *Painter) Reset() {
	p.ensureCanvas()
	clear(p.canvas.Pix)
	clear(p.straight[:])
	p.pngBuf.Reset()
	p.cachedPNG = p.cachedPNG[:0]
	p.lastSig = 0
	p.hasSig = false
	p.hasStraight = false
	p.hasPNG = false
}

// quantizedFrame holds the pre-quantized display primitives for a single frame
// along with its collision-free uint64 visual dirty signature.
type quantizedFrame struct {
	sig       uint64
	cpuPct    int
	memPct    int
	upRunes   [RateCharCount]rune
	downRunes [RateCharCount]rune
}

func quantizeFrame(style model.TrayStyle, snap collector.Snapshot) quantizedFrame {
	var f quantizedFrame
	styleHeader := uint64(style) << 60

	switch style {
	case model.StyleBars:
		f.cpuPct = quantizePercent(snap.CPU.TotalPercent)
		f.memPct = quantizePercent(snap.Memory.UsedPercent)
		cpuFill := uint64(barFillPixels(f.cpuPct)) // 0..26 (5 bits)
		cpuTier := uint64(loadTier(f.cpuPct))      // 0..2  (2 bits)
		memFill := uint64(barFillPixels(f.memPct)) // 0..26 (5 bits)
		memTier := uint64(loadTier(f.memPct))      // 0..2  (2 bits)
		f.sig = styleHeader | (cpuFill << 9) | (cpuTier << 7) | (memFill << 2) | memTier
	case model.StyleRing, model.StyleTextLoad:
		f.cpuPct = quantizePercent(snap.CPU.TotalPercent)
		f.memPct = quantizePercent(snap.Memory.UsedPercent)
		f.sig = styleHeader | (uint64(f.cpuPct) << 8) | uint64(f.memPct)
	case model.StyleTextNet:
		f.upRunes = FormatCompactRateRunes('↑', snap.Network.UploadBytesPerSec)
		f.downRunes = FormatCompactRateRunes('↓', snap.Network.DownloadBytesPerSec)
		var packed uint64
		for _, r := range f.upRunes {
			idx, _ := glyphIndex(r)
			packed = (packed << 5) | uint64(idx&0x1f)
		}
		for _, r := range f.downRunes {
			idx, _ := glyphIndex(r)
			packed = (packed << 5) | uint64(idx&0x1f)
		}
		f.sig = styleHeader | packed
	}
	return f
}

// RenderStraightRGBA renders snap using style into straight (non-premultiplied)
// 32x32 8-bit RGBA pixels suitable for passing directly to Viva's
// app.StatusIcon{Size: IconSize, RGBA: rgba}.
//
// When the quantized visual signature matches the previous RenderStraightRGBA
// state, it immediately returns (cachedStraightRGBA, false, nil) in 0 allocs/op
// without redrawing or touching png.Encoder. Invalid styles return
// [ErrUnsupportedTrayStyle]. The returned slice aliases p's internal buffer.
func (p *Painter) RenderStraightRGBA(style model.TrayStyle, snap collector.Snapshot) ([]byte, bool, error) {
	if !style.Valid() {
		return nil, false, fmt.Errorf("%w: %d", ErrUnsupportedTrayStyle, uint8(style))
	}
	p.ensureCanvas()

	frame := quantizeFrame(style, snap)
	if p.hasSig && p.lastSig == frame.sig && p.hasStraight {
		return p.straight[:], false, nil
	}

	if !p.hasSig || p.lastSig != frame.sig {
		p.drawFrame(style, &frame)
		p.lastSig = frame.sig
		p.hasSig = true
		p.hasPNG = false
	}

	p.unpremultiplyIntoStraight()
	p.hasStraight = true
	return p.straight[:], true, nil
}

// RenderRGBA renders snap using style onto the reusable 32x32 premultiplied
// *image.RGBA canvas and returns (canvas, changed, nil). When the quantized
// visual signature matches p's active canvas state, redrawing is skipped and
// changed is false (0 allocs/op). Invalid styles return [ErrUnsupportedTrayStyle].
//
// The returned *image.RGBA is owned by p and overwritten on subsequent renders;
// callers must not mutate or retain it across ticks.
func (p *Painter) RenderRGBA(style model.TrayStyle, snap collector.Snapshot) (*image.RGBA, bool, error) {
	if !style.Valid() {
		return nil, false, fmt.Errorf("%w: %d", ErrUnsupportedTrayStyle, uint8(style))
	}
	p.ensureCanvas()

	frame := quantizeFrame(style, snap)
	if p.hasSig && p.lastSig == frame.sig {
		return p.canvas, false, nil
	}

	p.drawFrame(style, &frame)
	p.lastSig = frame.sig
	p.hasSig = true
	p.hasStraight = false
	p.hasPNG = false
	return p.canvas, true, nil
}

// Render is an optional diagnostic/export helper that renders snap using style
// and encodes 32x32 PNG bytes. PNG compression buffers are allocated lazily on
// first call so steady-state Viva tray updates via [Painter.RenderStraightRGBA]
// incur zero flate memory overhead.
//
// When the quantized visual signature matches p's active PNG cache, Render
// immediately returns (cachedPNG, false, nil) with 0 heap allocations. Invalid
// styles return [ErrUnsupportedTrayStyle].
func (p *Painter) Render(style model.TrayStyle, snap collector.Snapshot) ([]byte, bool, error) {
	if !style.Valid() {
		return nil, false, fmt.Errorf("%w: %d", ErrUnsupportedTrayStyle, uint8(style))
	}
	p.ensurePNG()

	frame := quantizeFrame(style, snap)
	if p.hasSig && p.lastSig == frame.sig && p.hasPNG {
		return p.cachedPNG, false, nil
	}

	if !p.hasSig || p.lastSig != frame.sig {
		p.drawFrame(style, &frame)
		p.lastSig = frame.sig
		p.hasSig = true
		p.hasStraight = false
	}

	p.pngBuf.Reset()
	if err := p.enc.Encode(&p.pngBuf, p.canvas); err != nil {
		return nil, false, fmt.Errorf("tray: encode png: %w", err)
	}
	p.cachedPNG = append(p.cachedPNG[:0], p.pngBuf.Bytes()...)
	p.hasPNG = true
	return p.cachedPNG, true, nil
}

// StraightRGBA returns a 32x32 straight (non-premultiplied) 8-bit RGBA view of
// the current canvas without heap allocations. The returned slice aliases p's
// internal buffer.
func (p *Painter) StraightRGBA() []byte {
	p.ensureCanvas()
	if !p.hasStraight {
		p.unpremultiplyIntoStraight()
		p.hasStraight = p.hasSig
	}
	return p.straight[:]
}

func (p *Painter) unpremultiplyIntoStraight() {
	src := p.canvas.Pix
	dst := p.straight[:]
	for i := 0; i < len(dst); i += 4 {
		a := src[i+3]
		switch a {
		case 0:
			dst[i] = 0
			dst[i+1] = 0
			dst[i+2] = 0
			dst[i+3] = 0
		case 255:
			dst[i] = src[i]
			dst[i+1] = src[i+1]
			dst[i+2] = src[i+2]
			dst[i+3] = 255
		default:
			ua := uint32(a)
			half := ua / 2
			dst[i] = uint8(min((uint32(src[i])*255+half)/ua, 255))
			dst[i+1] = uint8(min((uint32(src[i+1])*255+half)/ua, 255))
			dst[i+2] = uint8(min((uint32(src[i+2])*255+half)/ua, 255))
			dst[i+3] = a
		}
	}
}

// FormatLoadRunes formats a utilization percentage [0, 100] with a single-rune
// label prefix ('C' or 'M') into a fixed 5-character grid (for example,
// "C  0%", "C 42%", "C100%").
func FormatLoadRunes(prefix rune, percent float32) [RateCharCount]rune {
	return formatRightAligned3(prefix, quantizePercent(percent), '%')
}

func (p *Painter) drawFrame(style model.TrayStyle, frame *quantizedFrame) {
	clear(p.canvas.Pix)

	switch style {
	case model.StyleBars:
		p.drawBars(frame.cpuPct, frame.memPct)
	case model.StyleRing:
		p.drawRings(frame.cpuPct, frame.memPct)
	case model.StyleTextLoad:
		p.drawTextLoad(frame.cpuPct, frame.memPct)
	case model.StyleTextNet:
		p.drawTextNet(frame.upRunes, frame.downRunes)
	}
}

func quantizePercent(v float32) int {
	clamped := collector.ClampPercent(v)
	return int(math.Round(float64(clamped)))
}

const (
	tierNormal uint8 = iota
	tierWarn
	tierCrit
)

func loadTier(pct int) uint8 {
	if pct >= LoadCritPercent {
		return tierCrit
	}
	if pct >= LoadWarnPercent {
		return tierWarn
	}
	return tierNormal
}

func loadColor(pct int, normal rgbColor) rgbColor {
	switch loadTier(pct) {
	case tierCrit:
		return colorCritCoral
	case tierWarn:
		return colorWarnAmber
	default:
		return normal
	}
}

func loadTextColor(pct int) rgbColor {
	switch loadTier(pct) {
	case tierCrit:
		return colorCritCoral
	case tierWarn:
		return colorWarnAmber
	default:
		return colorTextBright
	}
}

func barFillPixels(pct int) int {
	if pct <= 0 {
		return 0
	}
	return max(2, (pct*26+50)/100)
}

// drawBars renders dual vertical rounded bars: left column CPU% [x=5..13],
// right column MEM% [x=18..26], vertical span [y=3..28] (height 26px).
func (p *Painter) drawBars(cpuPct, memPct int) {
	p.drawSingleBar(5, 14, cpuPct, loadColor(cpuPct, colorNormalCPU))
	p.drawSingleBar(18, 27, memPct, loadColor(memPct, colorNormalMem))
}

func (p *Painter) drawSingleBar(xMin, xMax, pct int, fillCol rgbColor) {
	const (
		yMin         = 3.0
		yMax         = 29.0
		cornerRadius = 2.5
	)

	cx := 0.5 * float64(xMin+xMax)
	hx := 0.5 * float64(xMax-xMin)
	trackCy := 0.5 * (yMin + yMax)
	trackHy := 0.5 * (yMax - yMin)

	fillPx := barFillPixels(pct)
	fillTop := yMax - float64(fillPx)
	fillCy := 0.5 * (fillTop + yMax)
	fillHy := 0.5 * float64(fillPx)
	fillCr := min(cornerRadius, fillHy)

	for y := int(yMin); y < int(yMax); y++ {
		py := float64(y) + 0.5
		for x := xMin; x < xMax; x++ {
			px := float64(x) + 0.5
			trackDist := sdfRoundedBox(px, py, cx, trackCy, hx, trackHy, cornerRadius)
			trackCov := clamp01(0.5 - trackDist)
			if trackCov <= 0 {
				continue
			}

			p.blendPixel(x, y, colorTrack, uint8(math.Round(trackCov*trackAlpha)))

			if fillPx > 0 {
				fillDist := sdfRoundedBox(px, py, cx, fillCy, hx, fillHy, fillCr)
				fillCov := min(trackCov, clamp01(0.5-fillDist))
				if fillCov > 0 {
					p.blendPixel(x, y, fillCol, uint8(math.Round(fillCov*255)))
				}
			}
		}
	}
}

func sdfRoundedBox(px, py, cx, cy, hx, hy, cr float64) float64 {
	qx := math.Abs(px-cx) - (hx - cr)
	qy := math.Abs(py-cy) - (hy - cr)
	ox := max(qx, 0.0)
	oy := max(qy, 0.0)
	return math.Hypot(ox, oy) + min(max(qx, qy), 0.0) - cr
}

type ringSpec struct {
	radius    float64
	halfWidth float64
	minR2     float64
	maxR2     float64
	sweep     float64
	ux, uy    float64
	sx, sy    float64
	ex, ey    float64
	pct       int
	col       rgbColor
}

func makeRingSpec(radius, halfWidth float64, pct int, col rgbColor) ringSpec {
	minR := max(radius-halfWidth-0.75, 0)
	maxR := radius + halfWidth + 0.75
	spec := ringSpec{
		radius:    radius,
		halfWidth: halfWidth,
		minR2:     minR * minR,
		maxR2:     maxR * maxR,
		pct:       pct,
		col:       col,
	}
	if pct > 0 && pct < 100 {
		sweep := float64(pct) * (2 * math.Pi / 100.0)
		sinV, cosV := math.Sincos(sweep)
		spec.sweep = sweep
		spec.ux = sinV
		spec.uy = -cosV
		spec.sx = 0
		spec.sy = -radius
		spec.ex = radius * sinV
		spec.ey = -radius * cosV
	}
	return spec
}

// drawRings renders concentric antialiased SDF dual rings centered at (16, 16):
// outer ring CPU% (radius 12.5, half-width 2.1) and inner ring MEM% (radius 7.0,
// half-width 1.9), sweeping clockwise from 12 o'clock with rounded caps.
func (p *Painter) drawRings(cpuPct, memPct int) {
	const center = 16.0
	outer := makeRingSpec(12.5, 2.1, cpuPct, loadColor(cpuPct, colorNormalCPU))
	inner := makeRingSpec(7.0, 1.9, memPct, loadColor(memPct, colorNormalMem))

	for y := range IconSize {
		py := float64(y) + 0.5 - center
		py2 := py * py
		for x := range IconSize {
			px := float64(x) + 0.5 - center
			r2 := px*px + py2

			if r2 >= outer.minR2 && r2 <= outer.maxR2 {
				p.shadeRingPixel(x, y, px, py, math.Sqrt(r2), &outer)
			} else if r2 >= inner.minR2 && r2 <= inner.maxR2 {
				p.shadeRingPixel(x, y, px, py, math.Sqrt(r2), &inner)
			}
		}
	}
}

func (p *Painter) shadeRingPixel(x, y int, px, py, dist float64, spec *ringSpec) {
	dRing := math.Abs(dist-spec.radius) - spec.halfWidth
	trackCov := clamp01(0.5 - dRing)
	if trackCov > 0 {
		p.blendPixel(x, y, colorTrack, uint8(math.Round(trackCov*trackAlpha)))
	}

	if spec.pct <= 0 {
		return
	}
	if spec.pct >= 100 {
		if trackCov > 0 {
			p.blendPixel(x, y, spec.col, uint8(math.Round(trackCov*255)))
		}
		return
	}

	// Half-plane sector test clockwise from 12 o'clock (0, -1) to (ux, uy)
	// avoids per-pixel math.Atan2 while yielding exact round-capped Arc SDF.
	cross := px*spec.uy - py*spec.ux
	var inSector bool
	if spec.sweep <= math.Pi {
		inSector = px >= 0 && cross >= 0
	} else {
		inSector = px >= 0 || cross >= 0
	}

	var dArc float64
	if inSector {
		dArc = dRing
	} else {
		dStart := math.Hypot(px-spec.sx, py-spec.sy)
		dEnd := math.Hypot(px-spec.ex, py-spec.ey)
		dArc = min(dStart, dEnd) - spec.halfWidth
	}

	arcCov := min(trackCov, clamp01(0.5-dArc))
	if arcCov > 0 {
		p.blendPixel(x, y, spec.col, uint8(math.Round(arcCov*255)))
	}
}

// drawTextLoad renders dual-line 4x7 integer pixel load text:
// top line CPU ("C 42%", "C100%"), bottom line MEM ("M 68%").
func (p *Painter) drawTextLoad(cpuPct, memPct int) {
	cpuLine := formatRightAligned3('C', cpuPct, '%')
	memLine := formatRightAligned3('M', memPct, '%')

	p.drawGlyphLine(textTopY, cpuLine, loadColor(cpuPct, colorNormalCPU), loadTextColor(cpuPct))
	p.drawGlyphLine(textBottomY, memLine, loadColor(memPct, colorNormalMem), loadTextColor(memPct))
}

// drawTextNet renders dual-line 5-char compact network throughput:
// top line upload ("↑2.4M"), bottom line download ("↓125M").
func (p *Painter) drawTextNet(upLine, downLine [RateCharCount]rune) {
	upValCol := colorTextBright
	if isIdleRateLine(upLine) {
		upValCol = colorTextMuted
	}
	downValCol := colorTextBright
	if isIdleRateLine(downLine) {
		downValCol = colorTextMuted
	}

	p.drawGlyphLine(textTopY, upLine, colorNormalCPU, upValCol)
	p.drawGlyphLine(textBottomY, downLine, colorNormalMem, downValCol)
}

func isIdleRateLine(line [RateCharCount]rune) bool {
	return line[1] == ' ' && line[2] == ' ' && line[3] == '0' && line[4] == 'K'
}

func (p *Painter) drawGlyphLine(y0 int, line [RateCharCount]rune, prefixCol, bodyCol rgbColor) {
	for i, r := range line {
		g, ok := LookupGlyph(r)
		if !ok {
			continue
		}
		col := bodyCol
		if i == 0 {
			col = prefixCol
		}
		x0 := textStartX + i*textStrideX
		p.drawGlyph(x0, y0, g, col)
	}
}

func (p *Painter) drawGlyph(x0, y0 int, g Glyph, col rgbColor) {
	for row := range GlyphHeight {
		bits := g[row]
		if bits == 0 {
			continue
		}
		y := y0 + row
		if uint(y) >= IconSize {
			continue
		}
		for colIdx := range GlyphWidth {
			if (bits & (0b1000 >> uint(colIdx))) == 0 {
				continue
			}
			x := x0 + colIdx
			if uint(x) < IconSize {
				off := (y*IconSize + x) * 4
				pix := p.canvas.Pix[off : off+4 : off+4]
				pix[0] = col.r
				pix[1] = col.g
				pix[2] = col.b
				pix[3] = 255
			}
		}
	}
}

func clamp01(v float64) float64 {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 1
	}
	return v
}

// blendPixel composites straight source color col with opacity sa [0..255] over
// the premultiplied destination pixel at (x, y) using integer Porter-Duff
// source-over without interface boxing.
func (p *Painter) blendPixel(x, y int, col rgbColor, sa uint8) {
	if sa == 0 {
		return
	}
	off := (y*IconSize + x) * 4
	pix := p.canvas.Pix[off : off+4 : off+4]
	if sa == 255 {
		pix[0] = col.r
		pix[1] = col.g
		pix[2] = col.b
		pix[3] = 255
		return
	}

	psa := uint32(sa)
	psr := (uint32(col.r)*psa + 127) / 255
	psg := (uint32(col.g)*psa + 127) / 255
	psb := (uint32(col.b)*psa + 127) / 255

	inv := 255 - psa
	pix[0] = uint8(psr + (uint32(pix[0])*inv+127)/255)
	pix[1] = uint8(psg + (uint32(pix[1])*inv+127)/255)
	pix[2] = uint8(psb + (uint32(pix[2])*inv+127)/255)
	pix[3] = uint8(psa + (uint32(pix[3])*inv+127)/255)
}
