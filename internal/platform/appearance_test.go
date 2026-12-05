package platform

import (
	"runtime"
	"testing"
)

func TestPreferOpaqueFromSignals(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name               string
		highContrast       bool
		enableTransparency uint64
		hasTransparency    bool
		want               bool
	}{
		{
			name:               "default translucent with transparency enabled",
			highContrast:       false,
			enableTransparency: 1,
			hasTransparency:    true,
			want:               false,
		},
		{
			name:               "missing registry key defaults to translucent",
			highContrast:       false,
			enableTransparency: 0,
			hasTransparency:    false,
			want:               false,
		},
		{
			name:               "transparency explicitly disabled prefers opaque",
			highContrast:       false,
			enableTransparency: 0,
			hasTransparency:    true,
			want:               true,
		},
		{
			name:               "non-zero transparency value stays translucent",
			highContrast:       false,
			enableTransparency: 2,
			hasTransparency:    true,
			want:               false,
		},
		{
			name:               "high contrast prefers opaque even when transparency enabled",
			highContrast:       true,
			enableTransparency: 1,
			hasTransparency:    true,
			want:               true,
		},
		{
			name:               "high contrast prefers opaque when transparency missing",
			highContrast:       true,
			enableTransparency: 0,
			hasTransparency:    false,
			want:               true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := preferOpaqueFromSignals(tt.highContrast, tt.enableTransparency, tt.hasTransparency); got != tt.want {
				t.Errorf("preferOpaqueFromSignals(%v, %d, %v) = %v, want %v",
					tt.highContrast, tt.enableTransparency, tt.hasTransparency, got, tt.want)
			}
		})
	}
}

func TestPreferOpaqueSurfaces(t *testing.T) {
	t.Parallel()

	got := PreferOpaqueSurfaces()
	if runtime.GOOS != "windows" && got {
		t.Errorf("PreferOpaqueSurfaces() on %s = true, want false", runtime.GOOS)
	}
}
