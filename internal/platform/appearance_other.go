//go:build !windows

package platform

func platformPreferOpaqueSurfaces() bool {
	return false
}
