//go:build !linux

package uat

import "github.com/shirou/gopsutil/v4/process"

type procSample struct {
	cpuSec float64
	sw     int64
	hasSw  bool
}

func sampleProc(pid int) (procSample, error) {
	proc, err := process.NewProcess(int32(pid))
	if err != nil {
		return procSample{}, err
	}
	t, err := proc.Times()
	if err != nil {
		return procSample{}, err
	}
	return procSample{cpuSec: t.User + t.System}, nil
}
