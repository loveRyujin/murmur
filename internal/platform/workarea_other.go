//go:build !windows

package platform

func platformPrimaryWorkArea() (WorkArea, bool) {
	return WorkArea{}, false
}
