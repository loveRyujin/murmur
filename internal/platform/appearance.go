package platform

// PreferOpaqueSurfaces reports whether OS accessibility or personalization
// preferences ask applications to replace translucent surfaces with solid
// opaque fills.
//
// On Windows it returns true when High Contrast mode is enabled
// (SystemParametersInfoW SPI_GETHIGHCONTRAST / HCF_HIGHCONTRASTON) or when
// HKCU\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize\EnableTransparency
// is explicitly set to 0 (missing keys or values default to false). On
// non-Windows targets it returns false.
func PreferOpaqueSurfaces() bool {
	return platformPreferOpaqueSurfaces()
}

func preferOpaqueFromSignals(highContrast bool, enableTransparency uint64, hasTransparency bool) bool {
	if highContrast {
		return true
	}
	return hasTransparency && enableTransparency == 0
}
