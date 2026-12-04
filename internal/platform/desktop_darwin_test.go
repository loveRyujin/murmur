//go:build darwin

package platform

import (
	"fmt"
	"sync"
	"testing"
)

func TestDarwinDesktopManager_PreviewTransitions(t *testing.T) {
	t.Parallel()

	t.Run("full widget lifecycle state transitions and idempotency", func(t *testing.T) {
		t.Parallel()
		mgr := NewDesktopManager()

		cpuHandle, err := mgr.FindWindowByClass("MurmurWidget_CPU")
		if err != nil {
			t.Fatalf("FindWindowByClass(CPU) unexpected err: %v", err)
		}
		if !cpuHandle.Valid() {
			t.Fatal("FindWindowByClass(CPU) returned invalid handle")
		}

		// Repeated lookup for the same class must return the identical handle.
		cpuAgain, err := mgr.FindWindowByClass("MurmurWidget_CPU")
		if err != nil {
			t.Fatalf("second FindWindowByClass(CPU) unexpected err: %v", err)
		}
		if cpuAgain != cpuHandle {
			t.Fatalf("FindWindowByClass(CPU) handle changed: got %#x, want %#x", cpuAgain, cpuHandle)
		}

		// Distinct widget classes must receive distinct non-zero handles.
		memHandle, err := mgr.FindWindowByClass("MurmurWidget_Memory")
		if err != nil {
			t.Fatalf("FindWindowByClass(Memory) unexpected err: %v", err)
		}
		if !memHandle.Valid() || memHandle == cpuHandle {
			t.Fatalf("FindWindowByClass(Memory) = %#x, want valid handle distinct from %#x", memHandle, cpuHandle)
		}

		st, ok := mgr.previewState(cpuHandle)
		if !ok {
			t.Fatal("previewState(CPU) missing after FindWindowByClass")
		}
		if st.className != "MurmurWidget_CPU" || st.hasFrameHints || st.isClickThrough || st.isBottomZOrder {
			t.Fatalf("unexpected initial previewState: %+v", st)
		}
		if st.exStyle != WSExNoRedirectionBitmap {
			t.Fatalf("initial exStyle = %#x, want %#x", st.exStyle, WSExNoRedirectionBitmap)
		}

		// Step 1: Apply frame hints (toolwindow + noactivate).
		if err := mgr.ApplyWidgetFrameHints(cpuHandle); err != nil {
			t.Fatalf("ApplyWidgetFrameHints unexpected err: %v", err)
		}
		st, _ = mgr.previewState(cpuHandle)
		const wantFramed = WSExNoRedirectionBitmap | WSExToolWindow | WSExNoActivate
		if !st.hasFrameHints || st.exStyle != wantFramed {
			t.Fatalf("after ApplyWidgetFrameHints: %+v, want hasFrameHints=true exStyle=%#x", st, wantFramed)
		}

		// Step 2: Lock click-through, verify repeated lock idempotency, then unlock.
		if err := mgr.SetClickThrough(cpuHandle, true); err != nil {
			t.Fatalf("SetClickThrough(true) unexpected err: %v", err)
		}
		if err := mgr.SetClickThrough(cpuHandle, true); err != nil {
			t.Fatalf("second SetClickThrough(true) unexpected err: %v", err)
		}
		st, _ = mgr.previewState(cpuHandle)
		const wantLocked = wantFramed | WSExLayered | WSExTransparent
		if !st.isClickThrough || st.exStyle != wantLocked {
			t.Fatalf("after SetClickThrough(true): %+v, want isClickThrough=true exStyle=%#x", st, wantLocked)
		}

		if err := mgr.SetClickThrough(cpuHandle, false); err != nil {
			t.Fatalf("SetClickThrough(false) unexpected err: %v", err)
		}
		st, _ = mgr.previewState(cpuHandle)
		if st.isClickThrough || st.exStyle != wantFramed {
			t.Fatalf("after SetClickThrough(false): %+v, want isClickThrough=false exStyle=%#x", st, wantFramed)
		}

		// Step 3: Send to bottom Z-order without disturbing other widget handles.
		if err := mgr.SendToBottom(cpuHandle); err != nil {
			t.Fatalf("SendToBottom unexpected err: %v", err)
		}
		st, _ = mgr.previewState(cpuHandle)
		if !st.isBottomZOrder || !st.hasFrameHints || st.isClickThrough {
			t.Fatalf("after SendToBottom: %+v", st)
		}

		memState, ok := mgr.previewState(memHandle)
		if !ok || memState.hasFrameHints || memState.isClickThrough || memState.isBottomZOrder {
			t.Fatalf("Memory widget state mutated by CPU calls: %+v", memState)
		}
	})

	t.Run("zero-value manager supports direct valid handle without prior lookup", func(t *testing.T) {
		t.Parallel()
		var zero DesktopManager
		const direct WindowHandle = 42

		if err := zero.ApplyWidgetFrameHints(direct); err != nil {
			t.Fatalf("ApplyWidgetFrameHints(direct) err = %v", err)
		}
		if err := zero.SetClickThrough(direct, true); err != nil {
			t.Fatalf("SetClickThrough(direct, true) err = %v", err)
		}
		if err := zero.SendToBottom(direct); err != nil {
			t.Fatalf("SendToBottom(direct) err = %v", err)
		}

		st, ok := zero.previewState(direct)
		if !ok || !st.hasFrameHints || !st.isClickThrough || !st.isBottomZOrder {
			t.Fatalf("unexpected direct handle previewState: ok=%v state=%+v", ok, st)
		}
	})
}

func TestDarwinDesktopManager_ConcurrentAccess(t *testing.T) {
	t.Parallel()

	mgr := NewDesktopManager()
	var wg sync.WaitGroup

	for worker := range 4 {
		className := fmt.Sprintf("MurmurWidget_%d", worker)
		wg.Go(func() {
			for i := range 200 {
				h, err := mgr.FindWindowByClass(className)
				if err != nil {
					t.Errorf("FindWindowByClass(%q): %v", className, err)
					return
				}
				if err := mgr.ApplyWidgetFrameHints(h); err != nil {
					t.Errorf("ApplyWidgetFrameHints(%#x): %v", h, err)
					return
				}
				if err := mgr.SetClickThrough(h, i%2 == 0); err != nil {
					t.Errorf("SetClickThrough(%#x): %v", h, err)
					return
				}
				if err := mgr.SendToBottom(h); err != nil {
					t.Errorf("SendToBottom(%#x): %v", h, err)
					return
				}
			}
		})
	}

	wg.Wait()
}

func TestDarwinDesktopManager_SteadyStateZeroAllocs(t *testing.T) {
	mgr := NewDesktopManager()
	h, err := mgr.FindWindowByClass("MurmurWidget_CPU")
	if err != nil {
		t.Fatalf("FindWindowByClass: %v", err)
	}

	allocs := testing.AllocsPerRun(1000, func() {
		_ = mgr.ApplyWidgetFrameHints(h)
		_ = mgr.SetClickThrough(h, true)
		_ = mgr.SetClickThrough(h, false)
		_ = mgr.SendToBottom(h)
	})
	if allocs != 0 {
		t.Fatalf("steady-state preview patch allocs = %v, want 0", allocs)
	}
}
