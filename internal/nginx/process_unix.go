//go:build !windows

package nginx

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

func isAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

func killPID(pid int, sig int) error {
	return syscall.Kill(pid, syscall.Signal(sig))
}

func readWorkers() (*ProcessInfo, error) {
	out, err := exec.Command("ps", "-eo", "pcpu=,rss=,args=").Output()
	if err != nil {
		return nil, err
	}
	workers := 0
	cpu := 0.0
	rss := 0
	for _, line := range strings.Split(string(out), "\n") {
		if !strings.Contains(line, "nginx: worker process") {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		if c, err := strconv.ParseFloat(parts[0], 64); err == nil {
			cpu += c
		}
		if kb, err := strconv.Atoi(parts[1]); err == nil {
			rss += kb
		}
		workers++
	}
	return &ProcessInfo{
		Workers: workers,
		CPU:     float64(int(cpu*10+0.5)) / 10,
		Memory:  rss / 1024,
	}, nil
}
