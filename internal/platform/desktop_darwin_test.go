//go:build darwin

package platform

import (
	"errors"
	"fmt"
	"sync"
	"testing"
)

func TestDarwinDesktopManager_PreviewTransitions(t *testing.T) {
	t.Parallel()

	t.Run("full widget lifecycle state transitions and idempotency", func(t *testing.T) {
		t.Parallel()
		mgr := NewDesktopManager()

		cpuHandle, err := mgr.FindWidgetWindow("MurmurWidget_CPU")
		if err != nil {
			t.Fatalf("FindWidgetWindow(CPU) unexpected err: %v", err)
		}
		if !cpuHandle.Valid() {
			t.Fatal("FindWidgetWindow(CPU) returned invalid handle")
		}

		// Repeated lookup for the same title must return the identical handle.
		cpuAgain, err := mgr.FindWidgetWindow("MurmurWidget_CPU")
		if err != nil {
			t.Fatalf("second FindWidgetWindow(CPU) unexpected err: %v", err)
		}
		if cpuAgain != cpuHandle {
			t.Fatalf("FindWidgetWindow(CPU) handle changed: got %#x, want %#x", cpuAgain, cpuHandle)
		}

		// Distinct widget titles must receive distinct non-zero handles.
		memHandle, err := mgr.FindWidgetWindow("MurmurWidget_Memory")
		if err != nil {
			t.Fatalf("FindWidgetWindow(Memory) unexpected err: %v", err)
		}
		if !memHandle.Valid() || memHandle == cpuHandle {
			t.Fatalf("FindWidgetWindow(Memory) = %#x, want valid handle distinct from %#x", memHandle, cpuHandle)
		}

		st, ok := mgr.previewState(cpuHandle)
		if !ok {
			t.Fatal("previewState(CPU) missing after FindWidgetWindow")
		}
		if st.title != "MurmurWidget_CPU" || st.hasFrameHints || st.hasShellOwner || st.isClickThrough || st.isBottomZOrder {
			t.Fatalf("unexpected initial previewState: %+v", st)
		}
		if st.exStyle != WSExNoRedirectionBitmap {
			t.Fatalf("initial exStyle = %#x, want %#x", st.exStyle, WSExNoRedirectionBitmap)
		}

		if err := mgr.ApplyWidgetFrameHints(cpuHandle); err != nil {
			t.Fatalf("ApplyWidgetFrameHints unexpected err: %v", err)
		}
		st, _ = mgr.previewState(cpuHandle)
		const wantFramed = WSExNoRedirectionBitmap | WSExToolWindow | WSExNoActivate
		if !st.hasFrameHints || st.hasShellOwner || st.exStyle != wantFramed {
			t.Fatalf("after ApplyWidgetFrameHints: %+v, want hasFrameHints=true hasShellOwner=false exStyle=%#x", st, wantFramed)
		}

		if err := mgr.AttachShellOwner(cpuHandle); err != nil {
			t.Fatalf("AttachShellOwner unexpected err: %v", err)
		}
		st, _ = mgr.previewState(cpuHandle)
		if !st.hasShellOwner || st.exStyle != wantFramed {
			t.Fatalf("after AttachShellOwner: %+v, want hasShellOwner=true exStyle=%#x", st, wantFramed)
		}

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

		if err := mgr.SendToBottom(cpuHandle); err != nil {
			t.Fatalf("SendToBottom unexpected err: %v", err)
		}
		st, _ = mgr.previewState(cpuHandle)
		if !st.isBottomZOrder || !st.hasFrameHints || !st.hasShellOwner || st.isClickThrough {
			t.Fatalf("after SendToBottom: %+v", st)
		}

		memState, ok := mgr.previewState(memHandle)
		if !ok || memState.hasFrameHints || memState.hasShellOwner || memState.isClickThrough || memState.isBottomZOrder {
			t.Fatalf("Memory widget state mutated by CPU calls: %+v", memState)
		}
	})

	t.Run("unregistered non-zero handle returns ErrInvalidWindowHandle without map growth", func(t *testing.T) {
		t.Parallel()
		var zero DesktopManager
		const unknown WindowHandle = 42

		if err := zero.ApplyWidgetFrameHints(unknown); !errors.Is(err, ErrInvalidWindowHandle) {
			t.Fatalf("ApplyWidgetFrameHints(unknown) err = %v, want ErrInvalidWindowHandle", err)
		}
		if err := zero.AttachShellOwner(unknown); !errors.Is(err, ErrInvalidWindowHandle) {
			t.Fatalf("AttachShellOwner(unknown) err = %v, want ErrInvalidWindowHandle", err)
		}
		if err := zero.SetClickThrough(unknown, true); !errors.Is(err, ErrInvalidWindowHandle) {
			t.Fatalf("SetClickThrough(unknown, true) err = %v, want ErrInvalidWindowHandle", err)
		}
		if err := zero.SendToBottom(unknown); !errors.Is(err, ErrInvalidWindowHandle) {
			t.Fatalf("SendToBottom(unknown) err = %v, want ErrInvalidWindowHandle", err)
		}
		if _, ok := zero.previewState(unknown); ok {
			t.Fatal("unknown handle inserted into preview map")
		}
	})
}

func TestDarwinDesktopManager_ConcurrentAccess(t *testing.T) {
	t.Parallel()

	mgr := NewDesktopManager()
	var wg sync.WaitGroup

	for worker := range 4 {
		title := fmt.Sprintf("MurmurWidget_%d", worker)
		wg.Go(func() {
			for i := range 200 {
				h, err := mgr.FindWidgetWindow(title)
				if err != nil {
					t.Errorf("FindWidgetWindow(%q): %v", title, err)
					return
				}
				if err := mgr.ApplyWidgetFrameHints(h); err != nil {
					t.Errorf("ApplyWidgetFrameHints(%#x): %v", h, err)
					return
				}
				if err := mgr.AttachShellOwner(h); err != nil {
					t.Errorf("AttachShellOwner(%#x): %v", h, err)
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
	h, err := mgr.FindWidgetWindow("MurmurWidget_CPU")
	if err != nil {
		t.Fatalf("FindWidgetWindow: %v", err)
	}

	allocs := testing.AllocsPerRun(1000, func() {
		_ = mgr.ApplyWidgetFrameHints(h)
		_ = mgr.AttachShellOwner(h)
		_ = mgr.SetClickThrough(h, true)
		_ = mgr.SetClickThrough(h, false)
		_ = mgr.SendToBottom(h)
	})
	if allocs != 0 {
		t.Fatalf("steady-state preview patch allocs = %v, want 0", allocs)
	}
}
