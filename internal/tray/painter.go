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

	// LoadWarnPercent is the integer utilization threshold [70, 79] where normal
	// cyan-blue/teal indicators transition to warning amber.
	LoadWarnPercent = 70
	// LoadCritPercent is the integer utilization threshold [80, 100] where
	// indicators transition to critical coral red.
	LoadCritPercent = 80

	initialPNGCap = 2048
	trackAlpha    = 60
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

// Painter renders Murmur's four 32x32 taskbar status icon modes onto a
// preallocated RGBA canvas and encodes PNG output with reusable buffers.
//
// Painter is NOT safe for concurrent use; own and invoke it from a single
// goroutine. Do not copy a Painter after first use.
type Painter struct {
	noCopy    noCopy
	canvas    *image.RGBA
	pngBuf    bytes.Buffer
	cachedPNG []byte
	pool      singleEncoderPool
	enc       png.Encoder
	straight  [IconSize * IconSize * 4]byte
}

// NewPainter returns a [Painter] with preallocated 32x32 RGBA pixel storage
// and PNG encoding buffers.
func NewPainter() *Painter {
	p := &Painter{
		canvas:    image.NewRGBA(image.Rect(0, 0, IconSize, IconSize)),
		cachedPNG: make([]byte, 0, initialPNGCap),
	}
	p.pngBuf.Grow(initialPNGCap)
	p.enc = png.Encoder{
		CompressionLevel: png.BestSpeed,
		BufferPool:       &p.pool,
	}
	return p
}

func (p *Painter) ensureInit() {
	if p.canvas == nil {
		p.canvas = image.NewRGBA(image.Rect(0, 0, IconSize, IconSize))
	}
	if p.enc.BufferPool == nil {
		p.enc.CompressionLevel = png.BestSpeed
		p.enc.BufferPool = &p.pool
	}
	if p.cachedPNG == nil {
		p.cachedPNG = make([]byte, 0, initialPNGCap)
	}
}

// Reset clears cached render state while retaining preallocated pixel and PNG
// buffers for subsequent renders.
func (p *Painter) Reset() {
	p.ensureInit()
	clear(p.canvas.Pix)
	p.pngBuf.Reset()
	p.cachedPNG = p.cachedPNG[:0]
}

// RenderRGBA renders snap using style onto the reusable 32x32 *image.RGBA
// canvas and returns (canvas, changed). If style is invalid, RenderRGBA returns
// (nil, false).
//
// The returned *image.RGBA is owned by p and overwritten on subsequent renders;
// callers must not mutate or retain it across ticks.
func (p *Painter) RenderRGBA(style model.TrayStyle, snap collector.Snapshot) (*image.RGBA, bool) {
	if !style.Valid() {
		return nil, false
	}
	p.ensureInit()
	if !p.drawStyle(style, snap) {
		return nil, false
	}
	return p.canvas, true
}

// Render renders snap using style and returns the encoded 32x32 PNG bytes,
// whether the icon changed since the previous Render, and any error.
//
// The returned byte slice is backed by p's internal cache and remains valid
// until the next call to Render or Reset.
func (p *Painter) Render(style model.TrayStyle, snap collector.Snapshot) ([]byte, bool, error) {
	if !style.Valid() {
		return nil, false, fmt.Errorf("%w: %d", model.ErrInvalidTrayStyle, uint8(style))
	}
	p.ensureInit()
	if !p.drawStyle(style, snap) {
		return nil, false, fmt.Errorf("%w: %v", model.ErrInvalidTrayStyle, style)
	}

	p.pngBuf.Reset()
	if err := p.enc.Encode(&p.pngBuf, p.canvas); err != nil {
		return nil, false, fmt.Errorf("tray: encode png: %w", err)
	}
	p.cachedPNG = append(p.cachedPNG[:0], p.pngBuf.Bytes()...)
	return p.cachedPNG, true, nil
}

// StraightRGBA converts the current 32x32 premultiplied canvas into straight
// (non-premultiplied) 8-bit RGBA pixels suitable for Viva's app.StatusIcon
// without heap allocations. The returned slice aliases p's internal buffer.
func (p *Painter) StraightRGBA() []byte {
	p.ensureInit()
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
	return dst
}

func (p *Painter) drawStyle(style model.TrayStyle, snap collector.Snapshot) bool {
	clear(p.canvas.Pix)

	switch style {
	case model.StyleBars:
		cpuPct := quantizePercent(snap.CPU.TotalPercent)
		memPct := quantizePercent(snap.Memory.UsedPercent)
		p.drawBars(cpuPct, memPct)
		return true
	case model.StyleRing:
		cpuPct := quantizePercent(snap.CPU.TotalPercent)
		memPct := quantizePercent(snap.Memory.UsedPercent)
		p.drawRings(cpuPct, memPct)
		return true
	default:
		return false
	}
}

func quantizePercent(v float32) int {
	clamped := collector.ClampPercent(v)
	return int(math.Round(float64(clamped)))
}

func loadColor(pct int, normal rgbColor) rgbColor {
	if pct >= LoadCritPercent {
		return colorCritCoral
	}
	if pct >= LoadWarnPercent {
		return colorWarnAmber
	}
	return normal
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
