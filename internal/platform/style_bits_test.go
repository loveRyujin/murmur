package platform_test

import (
	"testing"

	"murmur/internal/platform"
)

func TestStyleBitConstants(t *testing.T) {
	t.Parallel()

	// Verify exact WinUser.h hexadecimal values so accidental bit shifts are
	// caught immediately on every host OS.
	tests := []struct {
		name     string
		got      uintptr
		expected uintptr
	}{
		{name: "ws_ex_transparent", got: platform.WSExTransparent, expected: 0x00000020},
		{name: "ws_ex_toolwindow", got: platform.WSExToolWindow, expected: 0x00000080},
		{name: "ws_ex_appwindow", got: platform.WSExAppWindow, expected: 0x00040000},
		{name: "ws_ex_layered", got: platform.WSExLayered, expected: 0x00080000},
		{name: "ws_ex_noredirectionbitmap", got: platform.WSExNoRedirectionBitmap, expected: 0x00200000},
		{name: "ws_ex_noactivate", got: platform.WSExNoActivate, expected: 0x08000000},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if tt.got != tt.expected {
				t.Fatalf("got %#x, want %#x", tt.got, tt.expected)
			}
		})
	}
}

func TestApplyToolWindowExStyle(t *testing.T) {
	t.Parallel()

	const customUnrelatedBits uintptr = 0x00000010 | 0x00000100 // WS_EX_ACCEPTFILES | WS_EX_WINDOWEDGE

	tests := []struct {
		name     string
		input    uintptr
		expected uintptr
	}{
		{
			name:     "from zero style adds toolwindow and noactivate",
			input:    0,
			expected: platform.WSExToolWindow | platform.WSExNoActivate,
		},
		{
			name:     "strips ws_ex_appwindow while adding toolwindow and noactivate",
			input:    platform.WSExAppWindow,
			expected: platform.WSExToolWindow | platform.WSExNoActivate,
		},
		{
			name:     "preserves directcomposition noredirectionbitmap and strips appwindow",
			input:    platform.WSExNoRedirectionBitmap | platform.WSExAppWindow | customUnrelatedBits,
			expected: platform.WSExNoRedirectionBitmap | platform.WSExToolWindow | platform.WSExNoActivate | customUnrelatedBits,
		},
		{
			name:     "preserves existing click-through bits",
			input:    platform.WSExNoRedirectionBitmap | platform.WSExLayered | platform.WSExTransparent,
			expected: platform.WSExNoRedirectionBitmap | platform.WSExLayered | platform.WSExTransparent | platform.WSExToolWindow | platform.WSExNoActivate,
		},
		{
			name:     "idempotent when already patched",
			input:    platform.WSExToolWindow | platform.WSExNoActivate | platform.WSExNoRedirectionBitmap,
			expected: platform.WSExToolWindow | platform.WSExNoActivate | platform.WSExNoRedirectionBitmap,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := platform.ApplyToolWindowExStyle(tt.input)
			if got != tt.expected {
				t.Fatalf("ApplyToolWindowExStyle(%#x) = %#x, want %#x", tt.input, got, tt.expected)
			}
			if got&platform.WSExAppWindow != 0 {
				t.Fatalf("ApplyToolWindowExStyle(%#x) left WSExAppWindow set: %#x", tt.input, got)
			}
			if second := platform.ApplyToolWindowExStyle(got); second != got {
				t.Fatalf("ApplyToolWindowExStyle not idempotent: second=%#x, first=%#x", second, got)
			}
		})
	}
}

func TestApplyClickThroughExStyle(t *testing.T) {
	t.Parallel()

	const vivaWidgetBase = platform.WSExNoRedirectionBitmap | platform.WSExToolWindow | platform.WSExNoActivate

	tests := []struct {
		name         string
		input        uintptr
		clickThrough bool
		expected     uintptr
	}{
		{
			name:         "enable on zero adds layered and transparent",
			input:        0,
			clickThrough: true,
			expected:     platform.WSExLayered | platform.WSExTransparent,
		},
		{
			name:         "enable on viva directcomposition widget preserves noredirectionbitmap and toolwindow",
			input:        vivaWidgetBase,
			clickThrough: true,
			expected:     vivaWidgetBase | platform.WSExLayered | platform.WSExTransparent,
		},
		{
			name:         "enable is idempotent when already click-through",
			input:        vivaWidgetBase | platform.WSExLayered | platform.WSExTransparent,
			clickThrough: true,
			expected:     vivaWidgetBase | platform.WSExLayered | platform.WSExTransparent,
		},
		{
			name:         "disable clears both layered and transparent while preserving viva base bits",
			input:        vivaWidgetBase | platform.WSExLayered | platform.WSExTransparent,
			clickThrough: false,
			expected:     vivaWidgetBase,
		},
		{
			name:         "disable clears partial transparent-only bit",
			input:        vivaWidgetBase | platform.WSExTransparent,
			clickThrough: false,
			expected:     vivaWidgetBase,
		},
		{
			name:         "disable clears partial layered-only bit",
			input:        vivaWidgetBase | platform.WSExLayered,
			clickThrough: false,
			expected:     vivaWidgetBase,
		},
		{
			name:         "disable on interactive widget is idempotent",
			input:        vivaWidgetBase,
			clickThrough: false,
			expected:     vivaWidgetBase,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := platform.ApplyClickThroughExStyle(tt.input, tt.clickThrough)
			if got != tt.expected {
				t.Fatalf("ApplyClickThroughExStyle(%#x, %v) = %#x, want %#x", tt.input, tt.clickThrough, got, tt.expected)
			}
			if again := platform.ApplyClickThroughExStyle(got, tt.clickThrough); again != got {
				t.Fatalf("ApplyClickThroughExStyle(%#x, %v) not idempotent: got %#x", got, tt.clickThrough, again)
			}
		})
	}
}

func FuzzStyleBitTransitions(f *testing.F) {
	f.Add(uint64(0), true)
	f.Add(uint64(0x00040000), false)
	f.Add(uint64(0x00200000|0x00080000|0x00000020), true)
	f.Add(^uint64(0), false)

	f.Fuzz(func(t *testing.T, raw uint64, clickThrough bool) {
		ex := uintptr(raw)

		patched := platform.ApplyToolWindowExStyle(ex)
		if patched&platform.WSExToolWindow == 0 || patched&platform.WSExNoActivate == 0 {
			t.Fatalf("missing toolwindow/noactivate bits in %#x", patched)
		}
		if patched&platform.WSExAppWindow != 0 {
			t.Fatalf("WSExAppWindow not cleared in %#x", patched)
		}
		if platform.ApplyToolWindowExStyle(patched) != patched {
			t.Fatalf("ApplyToolWindowExStyle not idempotent for %#x", ex)
		}

		toggled := platform.ApplyClickThroughExStyle(patched, clickThrough)
		if clickThrough {
			if toggled&(platform.WSExLayered|platform.WSExTransparent) != (platform.WSExLayered | platform.WSExTransparent) {
				t.Fatalf("clickThrough=true missing layered|transparent in %#x", toggled)
			}
		} else {
			if toggled&(platform.WSExLayered|platform.WSExTransparent) != 0 {
				t.Fatalf("clickThrough=false left layered|transparent in %#x", toggled)
			}
		}

		// Non-targeted bits must always remain intact.
		const managedMask = platform.WSExToolWindow | platform.WSExNoActivate | platform.WSExAppWindow | platform.WSExLayered | platform.WSExTransparent
		if (toggled &^ managedMask) != (ex &^ managedMask) {
			t.Fatalf("unrelated bits mutated: got %#x, want %#x", toggled&^managedMask, ex&^managedMask)
		}
	})
}

func BenchmarkStyleBitHelpers(b *testing.B) {
	const base = platform.WSExNoRedirectionBitmap | platform.WSExAppWindow
	var sink uintptr

	b.Run("tool_window", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			sink = platform.ApplyToolWindowExStyle(base)
		}
	})

	b.Run("click_through_toggle", func(b *testing.B) {
		b.ReportAllocs()
		s := platform.ApplyToolWindowExStyle(base)
		for b.Loop() {
			s = platform.ApplyClickThroughExStyle(s, true)
			s = platform.ApplyClickThroughExStyle(s, false)
		}
		sink = s
	})

	_ = sink
}
