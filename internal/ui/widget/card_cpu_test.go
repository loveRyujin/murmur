package widget_test

import (
	"math"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"

	"murmur/internal/collector"
	"murmur/internal/config"
	"murmur/internal/model"
	"murmur/internal/ui/theme"
	"murmur/internal/ui/widget"
)

func openCardHeadless(t *testing.T, winCfg app.Config, pageCfg ui.PageConfig) *headless.Session {
	t.Helper()
	page := ui.NewPage(pageCfg)
	t.Cleanup(page.Close)

	session, err := headless.Open(ui.Configure(page, winCfg), nil, headless.Options{
		ReferenceText: true,
	})
	if err != nil {
		t.Fatalf("headless.Open(%q): %v", winCfg.Title, err)
	}
	t.Cleanup(session.Close)
	return session
}

func assertLayoutCleanAndNamed(t *testing.T, session *headless.Session) {
	t.Helper()
	if err := session.Expect("layout", "clean"); err != nil {
		t.Errorf("Expect(layout, clean) failed: %v", err)
	}
	if err := session.Expect("named"); err != nil {
		t.Errorf("Expect(named) failed: %v", err)
	}
}

func TestWindowTitle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		id    model.WidgetID
		want  string
		valid bool
	}{
		{name: "cpu", id: model.WidgetCPU, want: widget.TitleCPU, valid: true},
		{name: "memory", id: model.WidgetMemory, want: widget.TitleMemory, valid: true},
		{name: "network", id: model.WidgetNetwork, want: widget.TitleNetwork, valid: true},
		{name: "disk", id: model.WidgetDisk, want: widget.TitleDisk, valid: true},
		{name: "gpu", id: model.WidgetGPU, want: widget.TitleGPU, valid: true},
		{name: "empty", id: "", want: "", valid: false},
		{name: "unknown", id: model.WidgetID("temp"), want: "", valid: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := widget.WindowTitle(tt.id)
			if got != tt.want || ok != tt.valid {
				t.Errorf("WindowTitle(%q) = (%q, %v), want (%q, %v)", tt.id, got, ok, tt.want, tt.valid)
			}
		})
	}
}

func TestCPUCard_WindowConfigAndIdentity(t *testing.T) {
	t.Parallel()

	card := widget.NewCPUCard()
	if card.ID() != model.WidgetCPU {
		t.Fatalf("ID() = %q, want %q", card.ID(), model.WidgetCPU)
	}
	if card.Title() != "MurmurWidget_CPU" {
		t.Fatalf("Title() = %q, want %q", card.Title(), "MurmurWidget_CPU")
	}

	unpositioned := card.WindowConfig(config.WidgetPlacement{Enabled: true})
	if unpositioned.WindowMode != widget.DefaultWindowMode() {
		t.Errorf("WindowMode = %v, want %v", unpositioned.WindowMode, widget.DefaultWindowMode())
	}
	if unpositioned.Origin != nil {
		t.Errorf("Origin = %+v, want nil when HasPosition is false", unpositioned.Origin)
	}

	// Verify all five desktop widget cards share the exact transparent R20 window contract.
	for _, cfg := range []app.Config{
		unpositioned,
		widget.NewMemoryCard().WindowConfig(config.WidgetPlacement{Enabled: true}),
		widget.NewNetworkCard().WindowConfig(config.WidgetPlacement{Enabled: true}),
		widget.NewDiskCard().WindowConfig(config.WidgetPlacement{Enabled: true}),
		widget.NewGPUCard().WindowConfig(config.WidgetPlacement{Enabled: true}),
	} {
		if cfg.WindowMode != widget.DefaultWindowMode() {
			t.Errorf("%s WindowMode = %v, want %v", cfg.Title, cfg.WindowMode, widget.DefaultWindowMode())
		}
		if !cfg.Transparent {
			t.Errorf("%s Transparent = false, want true", cfg.Title)
		}
		if cfg.ClearColor != (app.Color{}) {
			t.Errorf("%s ClearColor = %+v, want zero-alpha transparent app.Color{}", cfg.Title, cfg.ClearColor)
		}
		if cfg.WindowBackdrop != nil {
			t.Errorf("%s WindowBackdrop is non-nil, want nil on frameless R20 widgets", cfg.Title)
		}
		if cfg.OnTransparentChange == nil {
			t.Errorf("%s OnTransparentChange is nil, want non-nil callback", cfg.Title)
		}
		if cfg.OnBackdropChange != nil {
			t.Errorf("%s OnBackdropChange is non-nil, want nil when WindowBackdrop is nil", cfg.Title)
		}
	}

	positioned := card.WindowConfig(config.WidgetPlacement{
		Enabled:     true,
		HasPosition: true,
		X:           120,
		Y:           240,
	})
	if positioned.Origin == nil || *positioned.Origin != (gfx.Point{X: 120, Y: 240}) {
		t.Errorf("Origin = %+v, want {120, 240}", positioned.Origin)
	}
}

func TestCPUCard_ApplyChartSyncAndBucketing(t *testing.T) {
	t.Parallel()

	card := widget.NewCPUCard()

	// Nil snapshot + nil buffer is a safe no-op.
	if card.Apply(nil, widget.HistoryViews{}) {
		t.Error("Apply(nil, empty) = true, want false")
	}

	rb1 := collector.NewRingBuffer()
	rb1.Push(24.5)
	rb1.Push(42.4)

	snap := &collector.Snapshot{
		CPU: collector.CPUMetrics{
			TotalPercent: 42.4,
		},
	}
	snap.CPU.SetCores([]float32{10, 20, 35, 88, 12, 45, 72, 18, 91, 5, 64, 30})

	if !card.Apply(snap, widget.HistoryViews{CPU: rb1}) {
		t.Fatal("first Apply should report changed = true")
	}
	if card.PercentText() != "42%" {
		t.Errorf("PercentText() = %q, want %q", card.PercentText(), "42%")
	}
	if card.CoresSummary() != "12C · 91%" {
		t.Errorf("CoresSummary() = %q, want %q", card.CoresSummary(), "12C · 91%")
	}
	if got := len(card.CoreBuckets()); got != 8 {
		t.Errorf("len(CoreBuckets()) = %d, want 8", got)
	}
	if card.ChartVersion() != rb1.Version() {
		t.Errorf("ChartVersion() = %d, want %d", card.ChartVersion(), rb1.Version())
	}

	// Steady-state identical Apply must report unchanged.
	if card.Apply(snap, widget.HistoryViews{CPU: rb1}) {
		t.Error("identical steady-state Apply should report changed = false")
	}

	// Pushing to the same RingBuffer must bump Chart.Version.
	rb1.Push(42.4)
	if !card.Apply(snap, widget.HistoryViews{CPU: rb1}) {
		t.Error("Apply after RingBuffer.Push should report changed = true")
	}
	if card.ChartVersion() != rb1.Version() {
		t.Errorf("ChartVersion() = %d, want %d", card.ChartVersion(), rb1.Version())
	}

	// Swapping to a distinct RingBuffer with the exact same Version() must still
	// advance Chart.Version so Viva's ChartState invalidates caches.
	prevVer := card.ChartVersion()
	rb2 := collector.NewRingBuffer()
	for range rb1.Version() {
		rb2.Push(75)
	}
	if rb2.Version() != rb1.Version() {
		t.Fatalf("test setup: rb2.Version() = %d, want %d", rb2.Version(), rb1.Version())
	}
	if !card.Apply(snap, widget.HistoryViews{CPU: rb2}) {
		t.Error("Apply after swapping RingBuffer instance must report changed = true")
	}
	if card.ChartVersion() == prevVer {
		t.Errorf("ChartVersion() remained %d after RingBuffer swap; cache would stay stale", prevVer)
	}

	// NaN / out-of-range sanitization and zero-core fallback.
	edgeSnap := &collector.Snapshot{
		CPU: collector.CPUMetrics{
			TotalPercent:     float32(math.NaN()),
			LogicalCoreCount: 16,
		},
	}
	if !card.Apply(edgeSnap, widget.HistoryViews{CPU: nil}) {
		t.Error("Apply with nil buffer and sanitized NaN should report changed = true")
	}
	if card.PercentText() != "0%" {
		t.Errorf("PercentText() on NaN = %q, want %q", card.PercentText(), "0%")
	}
	if card.CoresSummary() != "16C" {
		t.Errorf("CoresSummary() with 0 active cores and 16 logical = %q, want %q", card.CoresSummary(), "16C")
	}
}

func TestCPUCard_HeadlessLayoutDragAndFallback(t *testing.T) {
	t.Parallel()

	card := widget.NewCPUCard()
	rb := collector.NewRingBuffer()
	for i := range 20 {
		rb.Push(float32(20 + i*3))
	}
	snap := &collector.Snapshot{
		CPU: collector.CPUMetrics{
			TotalPercent: 86.2,
		},
	}
	snap.CPU.SetCores([]float32{45, 72, 88, 95, 61, 50, 77, 83, 40, 38, 66, 92, 54, 49, 71, 84})
	card.Apply(snap, widget.HistoryViews{CPU: rb})

	session := openCardHeadless(t, card.WindowConfig(config.WidgetPlacement{Enabled: true}), card.PageConfig())
	assertLayoutCleanAndNamed(t, session)

	if !session.HasText("CPU") {
		t.Error("CPU card missing header text 'CPU'")
	}
	if !session.HasText("86%") {
		t.Error("CPU card missing formatted percentage '86%'")
	}
	if !session.HasText("16C · 95%") {
		t.Errorf("CPU card missing core summary '16C · 95%%'; texts=%v", session.Texts())
	}

	// Unlocked card exposes a drag move region on the header strip.
	if got := session.PressAt(20, 14); got != app.PressMove {
		t.Errorf("unlocked PressAt(20, 14) = %v, want app.PressMove", got)
	}

	// Locking disables the move region immediately after repaint.
	if !card.SetLocked(true) {
		t.Fatal("SetLocked(true) = false, want true")
	}
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame() after lock: %v", err)
	}
	if got := session.PressAt(20, 14); got == app.PressMove {
		t.Errorf("locked PressAt(20, 14) = %v, want non-PressMove", got)
	}
	assertLayoutCleanAndNamed(t, session)

	// Transparent mode uses WidgetRadius with zero-alpha clear color and no opaque
	// square backdrop behind the rounded root card.
	if card.OpaqueFallback() {
		t.Error("OpaqueFallback() = true initially, want false")
	}
	if got := card.CornerRadius(); got != theme.WidgetRadius {
		t.Errorf("transparent CornerRadius() = %v, want %v", got, theme.WidgetRadius)
	}
	assertCardSurfaceTransitions(t, card, session)
}

type surfaceCard interface {
	Title() string
	OpaqueFallback() bool
	CornerRadius() float32
	SetTransparent(active bool) bool
	SetPreferOpaqueFill(prefer bool) bool
	WindowConfig(placement config.WidgetPlacement) app.Config
	PageConfig() ui.PageConfig
}

func assertCardSurfaceTransitions(t *testing.T, card surfaceCard, session *headless.Session) {
	t.Helper()

	fullBounds := gfx.Rect{Width: float32(theme.WidgetWidth), Height: float32(theme.WidgetHeight)}

	// 1. Default transparent + translucent fill: zero-alpha clear, R20 rounded root,
	// no square full-window background behind the rounded card.
	transSnap := session.Snapshot()
	if transSnap.Clear != (app.Color{}) {
		t.Errorf("%s transparent snapshot Clear = %+v, want app.Color{}", card.Title(), transSnap.Clear)
	}
	foundRoundedTranslucent := false
	for _, p := range transSnap.Primitives {
		if p.Bounds != fullBounds {
			continue
		}
		if p.Radius == 0 && p.Color.Alpha > 0 {
			t.Errorf("%s transparent snapshot painted square full-window primitive %+v behind R20 card", card.Title(), p)
		}
		if p.Radius == theme.WidgetRadius && p.Color == theme.WidgetBackground {
			foundRoundedTranslucent = true
		}
	}
	if !foundRoundedTranslucent {
		t.Errorf("%s transparent snapshot missing R20 root primitive with WidgetBackground fill", card.Title())
	}

	// 2. OS accessibility/personalization solid fill (High Contrast or Transparency Off)
	// while window transparency stays active: keeps crisp R20 rounded corners with
	// opaque PanelBackgroundSolid card fill and NO square opaque page background.
	if !card.SetPreferOpaqueFill(true) {
		t.Errorf("%s SetPreferOpaqueFill(true) = false, want true", card.Title())
	}
	if !card.OpaqueFallback() {
		t.Errorf("%s OpaqueFallback() = false after SetPreferOpaqueFill(true), want true", card.Title())
	}
	if got := card.CornerRadius(); got != theme.WidgetRadius {
		t.Errorf("%s preferOpaqueFill CornerRadius() = %v, want %v", card.Title(), got, theme.WidgetRadius)
	}
	if err := session.Frame(); err != nil {
		t.Fatalf("%s Frame() in preferOpaqueFill mode: %v", card.Title(), err)
	}
	assertLayoutCleanAndNamed(t, session)
	solidR20Snap := session.Snapshot()
	insetBounds := gfx.Rect{
		X:      theme.BorderWidth,
		Y:      theme.BorderWidth,
		Width:  float32(theme.WidgetWidth) - 2*theme.BorderWidth,
		Height: float32(theme.WidgetHeight) - 2*theme.BorderWidth,
	}
	foundOuterR20 := false
	foundRoundedSolid := false
	for _, p := range solidR20Snap.Primitives {
		if p.Bounds == fullBounds {
			if p.Radius == 0 && p.Color.Alpha > 0 {
				t.Errorf("%s preferOpaqueFill painted square full-window primitive %+v behind R20 card", card.Title(), p)
			}
			if p.Radius == theme.WidgetRadius {
				foundOuterR20 = true
			}
			if p.Radius == theme.WidgetRadius && p.Color == theme.PanelBackgroundSolid {
				foundRoundedSolid = true
			}
		}
		// Viva optimizes opaque bordered rounded rects by painting the inner fill
		// inset by BorderWidth with Radius = WidgetRadius - BorderWidth.
		if p.Bounds == insetBounds && p.Radius == theme.WidgetRadius-theme.BorderWidth && p.Color == theme.PanelBackgroundSolid {
			foundRoundedSolid = true
		}
	}
	if !foundOuterR20 {
		t.Errorf("%s preferOpaqueFill snapshot missing outer full-window primitive with Radius=%v", card.Title(), theme.WidgetRadius)
	}
	if !foundRoundedSolid {
		t.Errorf("%s preferOpaqueFill snapshot missing rounded PanelBackgroundSolid fill primitive", card.Title())
	}

	// 3. Non-composited window fallback (OnTransparentChange(false)) flattens radius to 0
	// so no rounded border is ever drawn inside an opaque square window.
	if !card.SetTransparent(false) {
		t.Errorf("%s SetTransparent(false) = false, want true", card.Title())
	}
	if !card.OpaqueFallback() {
		t.Errorf("%s OpaqueFallback() = false after SetTransparent(false), want true", card.Title())
	}
	if got := card.CornerRadius(); got != 0 {
		t.Errorf("%s non-transparent CornerRadius() = %v, want 0", card.Title(), got)
	}
	if err := session.Frame(); err != nil {
		t.Fatalf("%s Frame() in non-transparent fallback: %v", card.Title(), err)
	}
	assertLayoutCleanAndNamed(t, session)
	opaqueSnap := session.Snapshot()
	foundSquareRoot := false
	for _, p := range opaqueSnap.Primitives {
		if p.Bounds != fullBounds {
			continue
		}
		if p.Radius != 0 {
			t.Errorf("%s non-transparent fallback painted rounded full-window primitive Radius=%v, want 0", card.Title(), p.Radius)
		}
		if p.Color.Alpha >= 1 {
			foundSquareRoot = true
		}
	}
	if !foundSquareRoot {
		t.Errorf("%s non-transparent fallback snapshot missing opaque square full-window root primitive", card.Title())
	}

	// 4. Restoring window transparency while preferOpaqueFill is still true restores
	// R20 corners while keeping OpaqueFallback active; clearing preferOpaqueFill then
	// restores translucent glass mode.
	if !card.SetTransparent(true) {
		t.Errorf("%s SetTransparent(true) = false, want true", card.Title())
	}
	if got := card.CornerRadius(); got != theme.WidgetRadius {
		t.Errorf("%s restored transparent CornerRadius() = %v, want %v", card.Title(), got, theme.WidgetRadius)
	}
	if !card.OpaqueFallback() {
		t.Errorf("%s OpaqueFallback() = false while preferOpaqueFill still true", card.Title())
	}
	if !card.SetPreferOpaqueFill(false) || card.OpaqueFallback() {
		t.Errorf("%s clearing SetPreferOpaqueFill(false) should restore translucent mode", card.Title())
	}
	if got := card.CornerRadius(); got != theme.WidgetRadius {
		t.Errorf("%s final CornerRadius() = %v, want %v", card.Title(), got, theme.WidgetRadius)
	}
}

func TestAllWidgetCards_CornerRadiusAndOpaqueFallbackHeadless(t *testing.T) {
	t.Parallel()

	cards := []surfaceCard{
		widget.NewCPUCard(),
		widget.NewMemoryCard(),
		widget.NewNetworkCard(),
		widget.NewDiskCard(),
		widget.NewGPUCard(),
	}
	for _, card := range cards {
		t.Run(card.Title(), func(t *testing.T) {
			t.Parallel()
			session := openCardHeadless(t, card.WindowConfig(config.WidgetPlacement{Enabled: true}), card.PageConfig())
			assertLayoutCleanAndNamed(t, session)
			assertCardSurfaceTransitions(t, card, session)
		})
	}
}
