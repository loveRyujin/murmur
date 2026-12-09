package theme

import "github.com/vivaui/viva/gfx"

const (
	iconViewBox float32 = 24
	iconStroke  float32 = 1.85
)

// Compile-time vector glyphs (24x24 view box, Apple SF Symbols proportions)
// painted via [gfx.Canvas.DrawIcon] and [ui.Icon] with cached tessellation and
// zero runtime SVG parsing. Treat all exported Icon variables as immutable.
var (
	// IconCPU represents a processor microchip with perimeter pins and central die.
	IconCPU = gfx.Icon{
		ViewBox: iconViewBox,
		Stroke:  iconStroke,
		Cap:     gfx.CapRound,
		Join:    gfx.JoinRound,
		Commands: []gfx.PathCommand{
			// Outer chip body (6,6)..(18,18), r=2
			gfx.MoveTo(8, 6),
			gfx.LineTo(16, 6),
			gfx.QuadTo(18, 6, 18, 8),
			gfx.LineTo(18, 16),
			gfx.QuadTo(18, 18, 16, 18),
			gfx.LineTo(8, 18),
			gfx.QuadTo(6, 18, 6, 16),
			gfx.LineTo(6, 8),
			gfx.QuadTo(6, 6, 8, 6),
			gfx.ClosePath(),
			// Inner core die (10,10)..(14,14)
			gfx.MoveTo(10, 10),
			gfx.LineTo(14, 10),
			gfx.LineTo(14, 14),
			gfx.LineTo(10, 14),
			gfx.ClosePath(),
			// Top pins
			gfx.MoveTo(9.5, 2.5), gfx.LineTo(9.5, 6),
			gfx.MoveTo(14.5, 2.5), gfx.LineTo(14.5, 6),
			// Bottom pins
			gfx.MoveTo(9.5, 18), gfx.LineTo(9.5, 21.5),
			gfx.MoveTo(14.5, 18), gfx.LineTo(14.5, 21.5),
			// Left pins
			gfx.MoveTo(2.5, 9.5), gfx.LineTo(6, 9.5),
			gfx.MoveTo(2.5, 14.5), gfx.LineTo(6, 14.5),
			// Right pins
			gfx.MoveTo(18, 9.5), gfx.LineTo(21.5, 9.5),
			gfx.MoveTo(18, 14.5), gfx.LineTo(21.5, 14.5),
		},
	}

	// IconGPU represents a graphics card with cooling fan shroud and vent fins.
	IconGPU = gfx.Icon{
		ViewBox: iconViewBox,
		Stroke:  iconStroke,
		Cap:     gfx.CapRound,
		Join:    gfx.JoinRound,
		Commands: []gfx.PathCommand{
			// Card shroud (2.5,5.5)..(21.5,17.5), r=2.5
			gfx.MoveTo(5, 5.5),
			gfx.LineTo(19, 5.5),
			gfx.QuadTo(21.5, 5.5, 21.5, 8),
			gfx.LineTo(21.5, 15),
			gfx.QuadTo(21.5, 17.5, 19, 17.5),
			gfx.LineTo(5, 17.5),
			gfx.QuadTo(2.5, 17.5, 2.5, 15),
			gfx.LineTo(2.5, 8),
			gfx.QuadTo(2.5, 5.5, 5, 5.5),
			gfx.ClosePath(),
			// Cooling fan circle centered at (9, 11.5), r=3.2 (k=1.77)
			gfx.MoveTo(9, 8.3),
			gfx.CubicTo(10.77, 8.3, 12.2, 9.73, 12.2, 11.5),
			gfx.CubicTo(12.2, 13.27, 10.77, 14.7, 9, 14.7),
			gfx.CubicTo(7.23, 14.7, 5.8, 13.27, 5.8, 11.5),
			gfx.CubicTo(5.8, 9.73, 7.23, 8.3, 9, 8.3),
			gfx.ClosePath(),
			// Exhaust fin louvers
			gfx.MoveTo(15.5, 9), gfx.LineTo(18.5, 9),
			gfx.MoveTo(15.5, 11.5), gfx.LineTo(18.5, 11.5),
			gfx.MoveTo(15.5, 14), gfx.LineTo(18.5, 14),
			// PCIe connector pins
			gfx.MoveTo(6.5, 17.5), gfx.LineTo(6.5, 20.5),
			gfx.MoveTo(11.5, 17.5), gfx.LineTo(11.5, 20.5),
		},
	}

	// IconMemory represents a RAM module with memory banks and contact edge pins.
	IconMemory = gfx.Icon{
		ViewBox: iconViewBox,
		Stroke:  iconStroke,
		Cap:     gfx.CapRound,
		Join:    gfx.JoinRound,
		Commands: []gfx.PathCommand{
			// Module PCB (2.5,6.5)..(21.5,16), r=2
			gfx.MoveTo(4.5, 6.5),
			gfx.LineTo(19.5, 6.5),
			gfx.QuadTo(21.5, 6.5, 21.5, 8.5),
			gfx.LineTo(21.5, 14),
			gfx.QuadTo(21.5, 16, 19.5, 16),
			gfx.LineTo(4.5, 16),
			gfx.QuadTo(2.5, 16, 2.5, 14),
			gfx.LineTo(2.5, 8.5),
			gfx.QuadTo(2.5, 6.5, 4.5, 6.5),
			gfx.ClosePath(),
			// Memory bank chips
			gfx.MoveTo(7, 9.75), gfx.LineTo(7, 12.75),
			gfx.MoveTo(12, 9.75), gfx.LineTo(12, 12.75),
			gfx.MoveTo(17, 9.75), gfx.LineTo(17, 12.75),
			// Bottom contact pins
			gfx.MoveTo(6, 16), gfx.LineTo(6, 19.5),
			gfx.MoveTo(10, 16), gfx.LineTo(10, 19.5),
			gfx.MoveTo(14, 16), gfx.LineTo(14, 19.5),
			gfx.MoveTo(18, 16), gfx.LineTo(18, 19.5),
		},
	}

	// IconNetwork represents bidirectional up/down network throughput arrows.
	IconNetwork = gfx.Icon{
		ViewBox: iconViewBox,
		Stroke:  iconStroke,
		Cap:     gfx.CapRound,
		Join:    gfx.JoinRound,
		Commands: []gfx.PathCommand{
			// Up arrow (upload)
			gfx.MoveTo(8, 19), gfx.LineTo(8, 5),
			gfx.MoveTo(4.5, 8.5), gfx.LineTo(8, 5), gfx.LineTo(11.5, 8.5),
			// Down arrow (download)
			gfx.MoveTo(16, 5), gfx.LineTo(16, 19),
			gfx.MoveTo(12.5, 15.5), gfx.LineTo(16, 19), gfx.LineTo(19.5, 15.5),
		},
	}

	// IconDisk represents an internal storage drive bay with status indicator.
	IconDisk = gfx.Icon{
		ViewBox: iconViewBox,
		Stroke:  iconStroke,
		Cap:     gfx.CapRound,
		Join:    gfx.JoinRound,
		Commands: []gfx.PathCommand{
			// Drive enclosure (3,5)..(21,19), r=2.5
			gfx.MoveTo(5.5, 5),
			gfx.LineTo(18.5, 5),
			gfx.QuadTo(21, 5, 21, 7.5),
			gfx.LineTo(21, 16.5),
			gfx.QuadTo(21, 19, 18.5, 19),
			gfx.LineTo(5.5, 19),
			gfx.QuadTo(3, 19, 3, 16.5),
			gfx.LineTo(3, 7.5),
			gfx.QuadTo(3, 5, 5.5, 5),
			gfx.ClosePath(),
			// Front bezel divider
			gfx.MoveTo(3, 14), gfx.LineTo(21, 14),
			// Status LED mark
			gfx.MoveTo(16, 16.5), gfx.LineTo(17.5, 16.5),
		},
	}

	// IconBattery represents a horizontal battery cell with positive terminal.
	IconBattery = gfx.Icon{
		ViewBox: iconViewBox,
		Stroke:  iconStroke,
		Cap:     gfx.CapRound,
		Join:    gfx.JoinRound,
		Commands: []gfx.PathCommand{
			// Battery shell (2.5,7)..(18.5,17), r=2.5
			gfx.MoveTo(5, 7),
			gfx.LineTo(16, 7),
			gfx.QuadTo(18.5, 7, 18.5, 9.5),
			gfx.LineTo(18.5, 14.5),
			gfx.QuadTo(18.5, 17, 16, 17),
			gfx.LineTo(5, 17),
			gfx.QuadTo(2.5, 17, 2.5, 14.5),
			gfx.LineTo(2.5, 9.5),
			gfx.QuadTo(2.5, 7, 5, 7),
			gfx.ClosePath(),
			// Positive terminal
			gfx.MoveTo(21.5, 10), gfx.LineTo(21.5, 14),
			// Charge indicator bar
			gfx.MoveTo(6.5, 12), gfx.LineTo(13.5, 12),
		},
	}

	// IconSettings represents a clean 8-tooth precision gear.
	IconSettings = gfx.Icon{
		ViewBox: iconViewBox,
		Stroke:  iconStroke,
		Cap:     gfx.CapRound,
		Join:    gfx.JoinRound,
		Commands: []gfx.PathCommand{
			// Inner hub circle (12,12), r=2.8 (k=1.55)
			gfx.MoveTo(12, 9.2),
			gfx.CubicTo(13.55, 9.2, 14.8, 10.45, 14.8, 12),
			gfx.CubicTo(14.8, 13.55, 13.55, 14.8, 12, 14.8),
			gfx.CubicTo(10.45, 14.8, 9.2, 13.55, 9.2, 12),
			gfx.CubicTo(9.2, 10.45, 10.45, 9.2, 12, 9.2),
			gfx.ClosePath(),
			// Gear ring (12,12), r=6.6 (k=3.65)
			gfx.MoveTo(12, 5.4),
			gfx.CubicTo(15.65, 5.4, 18.6, 8.35, 18.6, 12),
			gfx.CubicTo(18.6, 15.65, 15.65, 18.6, 12, 18.6),
			gfx.CubicTo(8.35, 18.6, 5.4, 15.65, 5.4, 12),
			gfx.CubicTo(5.4, 8.35, 8.35, 5.4, 12, 5.4),
			gfx.ClosePath(),
			// 8 radial gear teeth
			gfx.MoveTo(12, 2.8), gfx.LineTo(12, 5.4),
			gfx.MoveTo(12, 18.6), gfx.LineTo(12, 21.2),
			gfx.MoveTo(2.8, 12), gfx.LineTo(5.4, 12),
			gfx.MoveTo(18.6, 12), gfx.LineTo(21.2, 12),
			gfx.MoveTo(5.49, 5.49), gfx.LineTo(7.33, 7.33),
			gfx.MoveTo(16.67, 16.67), gfx.LineTo(18.51, 18.51),
			gfx.MoveTo(18.51, 5.49), gfx.LineTo(16.67, 7.33),
			gfx.MoveTo(7.33, 16.67), gfx.LineTo(5.49, 18.51),
		},
	}

	// IconTray represents a desktop taskbar with notification tray indicators.
	IconTray = gfx.Icon{
		ViewBox: iconViewBox,
		Stroke:  iconStroke,
		Cap:     gfx.CapRound,
		Join:    gfx.JoinRound,
		Commands: []gfx.PathCommand{
			// Outer screen frame (3,4.5)..(21,19.5), r=2.5
			gfx.MoveTo(5.5, 4.5),
			gfx.LineTo(18.5, 4.5),
			gfx.QuadTo(21, 4.5, 21, 7),
			gfx.LineTo(21, 17),
			gfx.QuadTo(21, 19.5, 18.5, 19.5),
			gfx.LineTo(5.5, 19.5),
			gfx.QuadTo(3, 19.5, 3, 17),
			gfx.LineTo(3, 7),
			gfx.QuadTo(3, 4.5, 5.5, 4.5),
			gfx.ClosePath(),
			// Taskbar shelf divider
			gfx.MoveTo(3, 14.5), gfx.LineTo(21, 14.5),
			// System tray status icons
			gfx.MoveTo(13.5, 17), gfx.LineTo(14.5, 17),
			gfx.MoveTo(17, 17), gfx.LineTo(18, 17),
		},
	}

	// IconPulse represents a telemetry sampling heartbeat waveform.
	IconPulse = gfx.Icon{
		ViewBox: iconViewBox,
		Stroke:  iconStroke,
		Cap:     gfx.CapRound,
		Join:    gfx.JoinRound,
		Commands: []gfx.PathCommand{
			gfx.MoveTo(2.5, 12),
			gfx.LineTo(6.5, 12),
			gfx.LineTo(9.5, 4.5),
			gfx.LineTo(14.5, 19.5),
			gfx.LineTo(17.5, 12),
			gfx.LineTo(21.5, 12),
		},
	}

	// IconWidget represents a desktop widget layout grid (cards and slim bar).
	IconWidget = gfx.Icon{
		ViewBox: iconViewBox,
		Stroke:  iconStroke,
		Cap:     gfx.CapRound,
		Join:    gfx.JoinRound,
		Commands: []gfx.PathCommand{
			// Top-left tile (3.5,3.5)..(10.5,10.5), r=1.8
			gfx.MoveTo(5.3, 3.5),
			gfx.LineTo(8.7, 3.5),
			gfx.QuadTo(10.5, 3.5, 10.5, 5.3),
			gfx.LineTo(10.5, 8.7),
			gfx.QuadTo(10.5, 10.5, 8.7, 10.5),
			gfx.LineTo(5.3, 10.5),
			gfx.QuadTo(3.5, 10.5, 3.5, 8.7),
			gfx.LineTo(3.5, 5.3),
			gfx.QuadTo(3.5, 3.5, 5.3, 3.5),
			gfx.ClosePath(),
			// Top-right tile (13.5,3.5)..(20.5,10.5), r=1.8
			gfx.MoveTo(15.3, 3.5),
			gfx.LineTo(18.7, 3.5),
			gfx.QuadTo(20.5, 3.5, 20.5, 5.3),
			gfx.LineTo(20.5, 8.7),
			gfx.QuadTo(20.5, 10.5, 18.7, 10.5),
			gfx.LineTo(15.3, 10.5),
			gfx.QuadTo(13.5, 10.5, 13.5, 8.7),
			gfx.LineTo(13.5, 5.3),
			gfx.QuadTo(13.5, 3.5, 15.3, 3.5),
			gfx.ClosePath(),
			// Bottom slim bar (3.5,13.5)..(20.5,20.5), r=2
			gfx.MoveTo(5.5, 13.5),
			gfx.LineTo(18.5, 13.5),
			gfx.QuadTo(20.5, 13.5, 20.5, 15.5),
			gfx.LineTo(20.5, 18.5),
			gfx.QuadTo(20.5, 20.5, 18.5, 20.5),
			gfx.LineTo(5.5, 20.5),
			gfx.QuadTo(3.5, 20.5, 3.5, 18.5),
			gfx.LineTo(3.5, 15.5),
			gfx.QuadTo(3.5, 13.5, 5.5, 13.5),
			gfx.ClosePath(),
		},
	}

	// IconSliders represents three horizontal preference control sliders.
	IconSliders = gfx.Icon{
		ViewBox: iconViewBox,
		Stroke:  iconStroke,
		Cap:     gfx.CapRound,
		Join:    gfx.JoinRound,
		Commands: []gfx.PathCommand{
			// Top track & thumb at x=9
			gfx.MoveTo(3.5, 6.5), gfx.LineTo(6.5, 6.5),
			gfx.MoveTo(11.5, 6.5), gfx.LineTo(20.5, 6.5),
			gfx.MoveTo(9, 4.5), gfx.LineTo(9, 8.5),
			// Middle track & thumb at x=15
			gfx.MoveTo(3.5, 12), gfx.LineTo(12.5, 12),
			gfx.MoveTo(17.5, 12), gfx.LineTo(20.5, 12),
			gfx.MoveTo(15, 10), gfx.LineTo(15, 14),
			// Bottom track & thumb at x=10
			gfx.MoveTo(3.5, 17.5), gfx.LineTo(7.5, 17.5),
			gfx.MoveTo(12.5, 17.5), gfx.LineTo(20.5, 17.5),
			gfx.MoveTo(10, 15.5), gfx.LineTo(10, 19.5),
		},
	}

	// IconMonitor represents a desktop display for system-matched appearance.
	IconMonitor = gfx.Icon{
		ViewBox: iconViewBox,
		Stroke:  iconStroke,
		Cap:     gfx.CapRound,
		Join:    gfx.JoinRound,
		Commands: []gfx.PathCommand{
			// Screen frame (3,4)..(21,15.5), r=2
			gfx.MoveTo(5, 4),
			gfx.LineTo(19, 4),
			gfx.QuadTo(21, 4, 21, 6),
			gfx.LineTo(21, 13.5),
			gfx.QuadTo(21, 15.5, 19, 15.5),
			gfx.LineTo(5, 15.5),
			gfx.QuadTo(3, 15.5, 3, 13.5),
			gfx.LineTo(3, 6),
			gfx.QuadTo(3, 4, 5, 4),
			gfx.ClosePath(),
			// Stand neck & base
			gfx.MoveTo(12, 15.5), gfx.LineTo(12, 19.5),
			gfx.MoveTo(8, 19.5), gfx.LineTo(16, 19.5),
		},
	}

	// IconMoon represents a crescent moon for dark mode appearance.
	IconMoon = gfx.Icon{
		ViewBox: iconViewBox,
		Stroke:  iconStroke,
		Cap:     gfx.CapRound,
		Join:    gfx.JoinRound,
		Commands: []gfx.PathCommand{
			// 270-degree outer circle centered at (12,12), r=8.5, closed by a
			// 90-degree inner concave arc centered at (20.5,3.5), r=8.5.
			gfx.MoveTo(12, 3.5),
			gfx.CubicTo(7.31, 3.5, 3.5, 7.31, 3.5, 12),
			gfx.CubicTo(3.5, 16.69, 7.31, 20.5, 12, 20.5),
			gfx.CubicTo(16.69, 20.5, 20.5, 16.69, 20.5, 12),
			gfx.CubicTo(15.81, 12, 12, 8.19, 12, 3.5),
			gfx.ClosePath(),
		},
	}

	// IconSun represents a radiant sun for light mode appearance.
	IconSun = gfx.Icon{
		ViewBox: iconViewBox,
		Stroke:  iconStroke,
		Cap:     gfx.CapRound,
		Join:    gfx.JoinRound,
		Commands: []gfx.PathCommand{
			// Core disc (12,12), r=4.2 (k=2.32)
			gfx.MoveTo(12, 7.8),
			gfx.CubicTo(14.32, 7.8, 16.2, 9.68, 16.2, 12),
			gfx.CubicTo(16.2, 14.32, 14.32, 16.2, 12, 16.2),
			gfx.CubicTo(9.68, 16.2, 7.8, 14.32, 7.8, 12),
			gfx.CubicTo(7.8, 9.68, 9.68, 7.8, 12, 7.8),
			gfx.ClosePath(),
			// 8 sun rays
			gfx.MoveTo(12, 2.5), gfx.LineTo(12, 4.8),
			gfx.MoveTo(12, 19.2), gfx.LineTo(12, 21.5),
			gfx.MoveTo(2.5, 12), gfx.LineTo(4.8, 12),
			gfx.MoveTo(19.2, 12), gfx.LineTo(21.5, 12),
			gfx.MoveTo(5.28, 5.28), gfx.LineTo(6.91, 6.91),
			gfx.MoveTo(17.09, 17.09), gfx.LineTo(18.72, 18.72),
			gfx.MoveTo(18.72, 5.28), gfx.LineTo(17.09, 6.91),
			gfx.MoveTo(6.91, 17.09), gfx.LineTo(5.28, 18.72),
		},
	}

	// IconChevronRight represents a crisp right-pointing disclosure chevron.
	IconChevronRight = gfx.Icon{
		ViewBox: iconViewBox,
		Stroke:  iconStroke,
		Cap:     gfx.CapRound,
		Join:    gfx.JoinRound,
		Commands: []gfx.PathCommand{
			gfx.MoveTo(9.5, 6),
			gfx.LineTo(15.5, 12),
			gfx.LineTo(9.5, 18),
		},
	}
)
