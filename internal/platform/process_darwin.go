//go:build darwin

package platform

import (
	"context"
	"fmt"
	"os/exec"
	"time"
)

type darwinProcessSampler struct{}

func newPlatformProcessSampler() ProcessSampler {
	return darwinProcessSampler{}
}

func (darwinProcessSampler) SampleTopProcesses(ctx context.Context) (TopProcessesSnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return TopProcessesSnapshot{}, err
	}

	out, err := exec.CommandContext(ctx, "ps", "-axo", "pid=,pcpu=,rss=,comm=").Output()
	if err != nil {
		return TopProcessesSnapshot{}, fmt.Errorf("platform: sample darwin processes: %w", err)
	}
	return parseDarwinPSOutput(out, time.Now()), nil
}
