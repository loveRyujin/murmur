//go:build !windows && !darwin

package platform

import (
	"context"
	"time"
)

type stubProcessSampler struct{}

func platformSupportsGPUProcessMemory() bool {
	return false
}

func newPlatformProcessSampler() ProcessSampler {
	return stubProcessSampler{}
}

func (stubProcessSampler) SampleTopProcesses(ctx context.Context) (TopProcessesSnapshot, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return TopProcessesSnapshot{}, err
		}
	}
	return TopProcessesSnapshot{Timestamp: time.Now(), CPUReady: true}, nil
}
