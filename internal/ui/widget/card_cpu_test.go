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
		{name: "empty", id: "", want: "", valid: false},
		{name: "unknown", id: model.WidgetID("gpu"), want: "", valid: false},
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
	if unpositioned.WindowMode != app.WindowFrameless {
		t.Errorf("WindowMode = %v, want WindowFrameless", unpositioned.WindowMode)
	}
	if !unpositioned.Transparent {
		t.Error("Transparent = false, want true")
	}
	wantClear := app.Color{
		Red:   float64(theme.PanelBackgroundSolid.Red),
		Green: float64(theme.PanelBackgroundSolid.Green),
		Blue:  float64(theme.PanelBackgroundSolid.Blue),
		Alpha: float64(theme.PanelBackgroundSolid.Alpha),
	}
	if unpositioned.ClearColor != wantClear {
		t.Errorf("ClearColor = %+v, want opaque fallback %+v", unpositioned.ClearColor, wantClear)
	}
	if unpositioned.WindowBackdrop == nil {
		t.Fatal("WindowBackdrop is nil, want non-nil Acrylic/Mica provider")
	}
	style := unpositioned.WindowBackdrop()
	if style.Kind != app.BackdropAcrylic || !style.Dark {
		t.Errorf("WindowBackdrop() = %+v, want dark BackdropAcrylic", style)
	}
	if unpositioned.Origin != nil {
		t.Errorf("Origin = %+v, want nil when HasPosition is false", unpositioned.Origin)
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

	// Opaque fallback when transparency or backdrop becomes inactive.
	if card.OpaqueFallback() {
		t.Error("OpaqueFallback() = true initially, want false")
	}
	if !card.SetTransparent(false) {
		t.Error("SetTransparent(false) = false, want true")
	}
	if !card.OpaqueFallback() {
		t.Error("OpaqueFallback() = false after SetTransparent(false), want true")
	}
	if err := session.Frame(); err != nil {
		t.Fatalf("Frame() in opaque fallback: %v", err)
	}
	assertLayoutCleanAndNamed(t, session)

	if !card.SetTransparent(true) || card.OpaqueFallback() {
		t.Error("restoring SetTransparent(true) should clear OpaqueFallback")
	}
	if !card.SetBackdropActive(false) || !card.OpaqueFallback() {
		t.Error("SetBackdropActive(false) should activate OpaqueFallback")
	}
}
