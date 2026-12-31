package main

import (
	"os"
	"path/filepath"
)

// Config 保存服务运行所需的全部路径，规则与 Node 版 app/server/config/index.js 保持一致：
//   - 生产环境（设置 TRIM_PKGVAR）：nginx 运行在 $TRIM_PKGVAR/nginx，数据在 $TRIM_PKGVAR/data
//   - 本地开发（未设置）：都以本程序所在应用目录（含 nginx 的目录）为基准
type Config struct {
	Port        string
	BaseDir     string
	Nginx       string
	NginxP      string
	NginxC      string
	NginxD      string
	DataDir     string
	AuthFile    string
	LogError    string
	LogAccess   string
	HistoryDir  string
	PublicDir   string
	GatewayUnix string
}

var cfg = loadConfig()

// detectBaseDir 定位应用根目录：优先可执行文件所在目录（需包含 nginx 目录），
// 其次当前工作目录（go run 时使用），最后退回可执行文件目录。
func detectBaseDir() string {
	exe, err := os.Executable()
	exeDir := ""
	if err == nil {
		exeDir = filepath.Dir(exe)
		if isDir(filepath.Join(exeDir, "nginx")) {
			return exeDir
		}
	}
	if cwd, err := os.Getwd(); err == nil && isDir(filepath.Join(cwd, "nginx")) {
		return cwd
	}
	if exeDir != "" {
		return exeDir
	}
	return "."
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func loadConfig() Config {
	port := os.Getenv("wizard_port")
	if port == "" {
		port = os.Getenv("TRIM_SERVICE_PORT")
	}
	if port == "" {
		port = "12400"
	}

	base := detectBaseDir()
	var nginxBase string
	var dataDir string
	if pkgVar := os.Getenv("TRIM_PKGVAR"); pkgVar != "" {
		nginxBase = filepath.Join(pkgVar, "nginx")
		dataDir = filepath.Join(pkgVar, "data")
	} else {
		nginxBase = filepath.Join(base, "nginx")
		dataDir = filepath.Join(base, "data")
	}
	nginxBase = absPath(nginxBase)

	nginx := filepath.Join(nginxBase, "sbin", "nginx")
	authFile := filepath.Join(dataDir, "auth.json")
	if v := os.Getenv("AUTH_FILE"); v != "" {
		authFile = absPath(v)
	}

	c := Config{
		Port:       port,
		BaseDir:    base,
		Nginx:      nginx,
		NginxP:     nginxBase,
		NginxC:     filepath.Join(nginxBase, "conf", "nginx.conf"),
		NginxD:     filepath.Join(nginxBase, "conf.d"),
		DataDir:    dataDir,
		AuthFile:   authFile,
		LogError:   filepath.Join(nginxBase, "logs", "error.log"),
		LogAccess:  filepath.Join(nginxBase, "logs", "access.log"),
		HistoryDir: filepath.Join(nginxBase, "history"),
		PublicDir:  filepath.Join(base, "public"),
	}
	if dest := os.Getenv("TRIM_APPDEST"); dest != "" {
		c.GatewayUnix = filepath.Join(dest, "app.sock")
	}
	return c
}

func absPath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return filepath.Clean(p)
}

// prefixArg 保证 -p 前缀以路径分隔符结尾，否则 nginx 拼接相对路径会出错
func prefixArg(dir string) string {
	if len(dir) > 0 && (dir[len(dir)-1] == '/' || dir[len(dir)-1] == '\\') {
		return dir
	}
	return dir + string(os.PathSeparator)
}
