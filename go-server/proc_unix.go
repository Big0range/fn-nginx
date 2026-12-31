//go:build !windows

package main

import (
	"errors"
	"syscall"
)

func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	// EPERM 表示进程存在但没有操作权限
	return err == nil || errors.Is(err, syscall.EPERM)
}

func killProcess(pid int, sig syscall.Signal) error {
	if pid <= 0 {
		return errors.New("invalid pid")
	}
	return syscall.Kill(pid, sig)
}

// sendReopen 通知 nginx 重新打开日志文件
func sendReopen(pid int) error {
	return syscall.Kill(pid, syscall.SIGUSR1)
}
