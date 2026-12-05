//go:build !windows && !darwin

package platform

import "context"

type noopGPUReader struct{}

func platformGPUDemandGated() bool {
	return false
}

func newPlatformGPUReader() GPUReader {
	return noopGPUReader{}
}

func (noopGPUReader) Sample(ctx context.Context) ([]GPUAdapterStatus, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

func (noopGPUReader) Close() error {
	return nil
}
