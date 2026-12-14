//go:build linux

package uat

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/shirou/gopsutil/v4/process"
)

type procSample struct {
	cpuSec float64
	sw     int64
	hasSw  bool
}

// sampleProc aggregates context switches and CPU time across all OS threads under
// /proc/<pid>/task/* so background Go goroutines on non-main threads cannot hide wakeups.
func sampleProc(pid int) (procSample, error) {
	taskDir := fmt.Sprintf("/proc/%d/task", pid)
	entries, err := os.ReadDir(taskDir)
	if err != nil {
		return procSample{}, err
	}
	var totalSw int64
	var totalCPUns int64
	haveSchedstat := false

	for _, e := range entries {
		tidPath := filepath.Join(taskDir, e.Name())

		statusBytes, err := os.ReadFile(filepath.Join(tidPath, "status"))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return procSample{}, err
		}
		for _, line := range strings.Split(string(statusBytes), "\n") {
			if strings.HasPrefix(line, "voluntary_ctxt_switches:") ||
				strings.HasPrefix(line, "nonvoluntary_ctxt_switches:") {
				if _, val, ok := strings.Cut(line, ":"); ok {
					if v, err := strconv.ParseInt(strings.TrimSpace(val), 10, 64); err == nil {
						totalSw += v
					}
				}
			}
		}

		if sb, err := os.ReadFile(filepath.Join(tidPath, "schedstat")); err == nil {
			fields := strings.Fields(string(sb))
			if len(fields) >= 1 {
				if ns, err := strconv.ParseInt(fields[0], 10, 64); err == nil {
					totalCPUns += ns
					haveSchedstat = true
				}
			}
		}
	}

	if haveSchedstat {
		return procSample{
			cpuSec: float64(totalCPUns) / 1e9,
			sw:     totalSw,
			hasSw:  true,
		}, nil
	}

	proc, err := process.NewProcess(int32(pid))
	if err != nil {
		return procSample{}, err
	}
	t, err := proc.Times()
	if err != nil {
		return procSample{}, err
	}
	return procSample{
		cpuSec: t.User + t.System,
		sw:     totalSw,
		hasSw:  true,
	}, nil
}
