//go:build tools

// Package tools pins shared Stage 1 and Stage 2 module dependencies in go.mod
// and go.sum so parallel worktrees never modify go.mod, while keeping pure-Go
// packages testable with CGO_ENABLED=0 without linking Viva Cocoa cgo.
package tools

import (
	_ "github.com/shirou/gopsutil/v4/cpu"
	_ "github.com/shirou/gopsutil/v4/disk"
	_ "github.com/shirou/gopsutil/v4/host"
	_ "github.com/shirou/gopsutil/v4/mem"
	_ "github.com/shirou/gopsutil/v4/net"
	_ "github.com/vivaui/viva/app"
	_ "github.com/vivaui/viva/app/singleinstance"
	_ "github.com/vivaui/viva/headless"
	_ "github.com/vivaui/viva/ui"
	_ "github.com/vivaui/viva/ui/chart"
	_ "golang.org/x/sys/windows"
)
