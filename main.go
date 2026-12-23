package main

import (
	"embed"
	"io/fs"
	"log"
	"net"
	"net/http"

	"nginx-panel/internal/api"
	"nginx-panel/internal/config"
)

//go:embed server/public
var publicAssets embed.FS

func main() {
	cfg := config.Load()
	staticFS, err := fs.Sub(publicAssets, "server/public")
	if err != nil {
		log.Fatalf("加载内嵌前端资源失败: %v", err)
	}

	srv := api.New(cfg, staticFS)
	addr := net.JoinHostPort(cfg.Host, cfg.Port)
	log.Printf("Nginx 管理面板已启动：http://%s", addr)
	if err := http.ListenAndServe(addr, srv.Handler()); err != nil {
		log.Fatalf("服务启动失败: %v", err)
	}
}
