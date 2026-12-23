package config

import (
	"os"
	"path/filepath"
)

// Config 保存面板运行配置，全部通过环境变量覆盖，与 Node 版保持同名兼容。
type Config struct {
	Root       string // 部署根目录
	ServerDir  string // 数据目录父目录：仓库布局 <Root>/server，平铺布局 <Root>
	Host       string
	Port       string
	NginxHome  string // nginx 运行目录（-p）
	NginxBin   string // nginx 可执行文件
	NginxC     string // 主配置 conf/nginx.conf
	NginxD     string // 配置目录 conf.d
	LogError   string
	LogAccess  string
	AuthFile   string
	StubURL    string
	AppVersion string
	PublicDir  string // 非空时优先从磁盘读取前端产物，否则用内嵌资源
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func absIfSet(key string) string {
	v := os.Getenv(key)
	if v == "" {
		return ""
	}
	if filepath.IsAbs(v) {
		return filepath.Clean(v)
	}
	wd, err := os.Getwd()
	if err != nil {
		return filepath.Clean(v)
	}
	return filepath.Clean(filepath.Join(wd, v))
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

type layout struct {
	root      string
	serverDir string
	nginxHome string
	publicDir string // 平铺部署目录下自动发现的 html/ 前端资源
}

// detectLayout 兼容两种部署目录：
//  1. 仓库布局：<root>/server/nginx/...、<root>/server/data/auth.json
//  2. 打包平铺布局：<root>/nginx/...、<root>/html/...、<root>/data/auth.json
//
// 候选根目录依次取当前工作目录、可执行文件所在目录及其父目录。
func detectLayout() layout {
	cwd, _ := os.Getwd()
	exe, err := os.Executable()
	exeDir := ""
	if err == nil {
		exeDir = filepath.Dir(exe)
	}
	candidates := []string{cwd, exeDir, filepath.Dir(exeDir)}

	for _, c := range candidates {
		if c == "" {
			continue
		}
		if isFile(filepath.Join(c, "server", "nginx", "conf", "nginx.conf")) {
			return layout{
				root:      c,
				serverDir: filepath.Join(c, "server"),
				nginxHome: filepath.Join(c, "server", "nginx"),
			}
		}
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if isFile(filepath.Join(c, "nginx", "conf", "nginx.conf")) {
			l := layout{
				root:      c,
				serverDir: c,
				nginxHome: filepath.Join(c, "nginx"),
			}
			for _, d := range []string{filepath.Join(c, "html"), filepath.Join(c, "public")} {
				if isFile(filepath.Join(d, "index.html")) {
					l.publicDir = d
					break
				}
			}
			return l
		}
	}
	return layout{
		root:      cwd,
		serverDir: filepath.Join(cwd, "server"),
		nginxHome: filepath.Join(cwd, "server", "nginx"),
	}
}

// Load 读取配置。
func Load() *Config {
	l := detectLayout()

	nginxHome := absIfSet("NGINX_HOME")
	if nginxHome == "" {
		nginxHome = l.nginxHome
	}
	nginxBin := absIfSet("NGINX_BIN")
	if nginxBin == "" {
		nginxBin = filepath.Join(nginxHome, "sbin", "nginx")
	}
	authFile := absIfSet("AUTH_FILE")
	if authFile == "" {
		authFile = filepath.Join(l.serverDir, "data", "auth.json")
	}
	publicDir := absIfSet("PUBLIC_DIR")
	if publicDir == "" {
		publicDir = l.publicDir
	}

	return &Config{
		Root:       l.root,
		ServerDir:  l.serverDir,
		Host:       env("HOST", "0.0.0.0"),
		Port:       env("PORT", "12400"),
		NginxHome:  nginxHome,
		NginxBin:   nginxBin,
		NginxC:     filepath.Join(nginxHome, "conf", "nginx.conf"),
		NginxD:     filepath.Join(nginxHome, "conf.d"),
		LogError:   filepath.Join(nginxHome, "logs", "error.log"),
		LogAccess:  filepath.Join(nginxHome, "logs", "access.log"),
		AuthFile:   authFile,
		StubURL:    os.Getenv("NGINX_STUB_URL"),
		AppVersion: env("APP_VERSION", "1.2.0"),
		PublicDir:  publicDir,
	}
}
