package main

import (
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
)

// initNginx 生产环境（设置了 TRIM_PKGVAR 与 TRIM_APPDEST）首次启动时：
// 把本应用自带的 nginx 目录复制到 $TRIM_PKGVAR/nginx，然后启动 nginx
func initNginx() {
	pkgVar := os.Getenv("TRIM_PKGVAR")
	if pkgVar == "" || os.Getenv("TRIM_APPDEST") == "" {
		return
	}
	if !pathExists(cfg.NginxP) {
		src := filepath.Join(cfg.BaseDir, "nginx")
		if isDir(src) {
			log.Println("没有 nginx 文件夹，复制到 pkgvar 位置")
			if err := copyDir(src, cfg.NginxP); err != nil {
				logError("复制 nginx 目录失败", err)
			}
			// 复制后补齐可执行位，避免来源文件权限丢失导致启动失败
			ensureExecutable(cfg.Nginx)
			ensureExecutable(filepath.Join(cfg.NginxP, "nginx-control"))
		}
	}
	if _, err := nginxStart(); err != nil {
		logError("初始化 nginx 失败", err)
	}
}

func main() {
	log.SetFlags(log.LstdFlags)

	initNginx()

	// 首次启动自动初始化默认账号 admin / 123456，凭证文件不存在时写入
	ensureInitialized()

	handler := newHandler()

	var ln net.Listener
	var err error
	if cfg.GatewayUnix != "" {
		// 上次进程退出可能残留 socket 文件，不清理会 EADDRINUSE
		_ = os.Remove(cfg.GatewayUnix)
		ln, err = net.Listen("unix", cfg.GatewayUnix)
		if err != nil {
			logError("Gateway listening on "+cfg.GatewayUnix+" failed:", err)
			os.Exit(1)
		}
		// 网关与应用的运行用户可能不同，连接 Unix Socket 需要写权限
		_ = os.Chmod(cfg.GatewayUnix, 0o666)
		log.Println("Gateway listening on " + cfg.GatewayUnix)
	} else {
		addr := "0.0.0.0:" + cfg.Port
		ln, err = net.Listen("tcp", addr)
		if err != nil {
			bind := "Port " + cfg.Port
			if errors.Is(err, syscall.EADDRINUSE) {
				logError(bind + " is already in use")
			} else if errors.Is(err, syscall.EACCES) {
				logError(bind + " requires elevated privileges")
			} else {
				logError(bind+" listen failed:", err)
			}
			os.Exit(1)
		}
	}

	srv := &http.Server{Handler: handler}
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logError("server error:", err)
		os.Exit(1)
	}
}
