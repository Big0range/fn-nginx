//go:build windows

package nginx

func isAlive(pid int) bool { return false }

func killPID(pid int, sig int) error { return nil }

func readWorkers() (*ProcessInfo, error) { return nil, nil }
