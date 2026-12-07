// Package assets embeds static application resources shared across Murmur's
// UI surfaces (such as the application window icon).
//
// Package assets uses only the Go standard library so it remains buildable and
// testable with CGO_ENABLED=0 on every host platform.
package assets

import _ "embed"

// IconPNG holds the raw PNG bytes of Murmur's 512x512 square application icon.
//
//go:embed icon.png
var IconPNG []byte
