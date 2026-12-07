package platform

// WorkArea describes the usable desktop work area (excluding docked taskbars
// and menu bars) of the primary display together with its DPI scale factor.
//
// Coordinate spaces by platform:
//   - Windows: X, Y, Width, and Height are in physical screen pixels (matching
//     Win32 MONITORINFO.rcWork / SPI_GETWORKAREA and Viva's WindowNotification
//     Origin coordinates), and Scale is the monitor DPI ratio (dpi / 96.0,
//     clamped to >= 1.0).
//   - Non-Windows: X, Y, Width, and Height are in logical points with
//     Scale == 1.0 when reported by a platform adapter; otherwise
//     [PrimaryWorkArea] returns (WorkArea{}, false).
type WorkArea struct {
	X      int
	Y      int
	Width  int
	Height int
	Scale  float32
}

// PrimaryWorkArea queries the primary display's usable work area and DPI scale
// factor without heap allocations. It returns (WorkArea{}, false) when work
// area information is unavailable on the current platform or query fails.
func PrimaryWorkArea() (WorkArea, bool) {
	return platformPrimaryWorkArea()
}
