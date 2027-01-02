package main

import (
	"embed"
	"errors"
	"net/http"
	"os"
	"path/filepath"
)

// 重置功能：恢复出厂状态
//   - 清空 $TRIM_PKGVAR 下的本地运行数据（nginx 配置与日志、历史版本、账号数据等全部删除）
//   - 重新执行一次首次启动时的复制操作：把应用包内自带的 nginx 目录完整复制到运行目录
//   - 账号密码初始化为 admin / 123456，所有会话失效
// 独立 Linux 包在应用目录内运行时没有单独的应用包副本，改用编译进二进制的默认配置
// 恢复 nginx.conf 与 conf.d，并清空 data、history、logs。

//go:embed nginx/conf/nginx.conf nginx/conf.d/*
var embeddedNginxDefaults embed.FS

type resetOutcome struct {
	Username     string
	UsingDefault bool
	WasRunning   bool
	Restarted    bool
	Warning      string
}

// resetFromEmbeddedDefaults 用于运行目录与应用自带的 nginx 目录相同（独立包直接运行）的情况：
// 不能删除自身目录，只用内置默认配置还原 nginx.conf 与 conf.d，并清空其余本地数据。
func resetFromEmbeddedDefaults() error {
	mainData, err := embeddedNginxDefaults.ReadFile("nginx/conf/nginx.conf")
	if err != nil {
		return fail("读取内置默认主配置失败", 500)
	}
	entries, err := embeddedNginxDefaults.ReadDir("nginx/conf.d")
	if err != nil {
		return fail("读取内置默认站点配置失败", 500)
	}

	if err := os.MkdirAll(cfg.NginxD, 0o755); err != nil {
		return err
	}
	existing, err := os.ReadDir(cfg.NginxD)
	if err != nil {
		return err
	}
	for _, entry := range existing {
		if err := os.RemoveAll(filepath.Join(cfg.NginxD, entry.Name())); err != nil {
			return err
		}
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		data, err := embeddedNginxDefaults.ReadFile("nginx/conf.d/" + entry.Name())
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(cfg.NginxD, entry.Name()), data, 0o644); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(cfg.NginxC), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(cfg.NginxC, mainData, 0o644); err != nil {
		return err
	}

	for _, dir := range []string{cfg.DataDir, cfg.HistoryDir, filepath.Join(cfg.NginxP, "logs")} {
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
	}
	return nil
}

// resetRunDirFromPackage 对应首次启动的复制操作：清空本地运行目录与数据目录，
// 再把应用包内自带的 nginx 目录完整复制到运行目录。
func resetRunDirFromPackage() error {
	src := filepath.Join(cfg.BaseDir, "nginx")
	srcAbs, err := filepath.Abs(src)
	if err != nil {
		return err
	}
	dstAbs, err := filepath.Abs(cfg.NginxP)
	if err != nil {
		return err
	}
	if srcAbs == dstAbs {
		return resetFromEmbeddedDefaults()
	}
	if !isDir(src) || !isFileExists(filepath.Join(src, "conf", "nginx.conf")) {
		return fail("找不到应用自带的 nginx 资源目录："+src, 500)
	}
	// 防止异常配置下误删根目录
	volRoot := filepath.VolumeName(dstAbs) + string(filepath.Separator)
	if dstAbs == string(filepath.Separator) || dstAbs == volRoot {
		return fail("拒绝清空不安全的目录："+dstAbs, 500)
	}

	if err := os.RemoveAll(cfg.NginxP); err != nil {
		return err
	}
	if err := os.RemoveAll(cfg.DataDir); err != nil {
		return err
	}
	if err := copyDir(src, cfg.NginxP); err != nil {
		return err
	}
	ensureExecutable(cfg.Nginx)
	ensureExecutable(filepath.Join(cfg.NginxP, "nginx-control"))
	return nil
}

// resetCredentials 账号密码恢复为默认 admin / 123456，并清空全部会话与登录限流记录
func resetCredentials() (accountResult, error) {
	authMgr.mu.Lock()
	defer authMgr.mu.Unlock()

	rec := buildRecord(defaultUsername, defaultPassword, true)
	if err := writeAuth(rec); err != nil {
		return accountResult{}, errors.New("重置账号凭证失败")
	}
	authMgr.sessions = make(map[string]*session)
	authMgr.loginFails = make(map[string]*loginFailEntry)
	return accountResult{Username: rec.Username, UsingDefault: true}, nil
}

func resetAllData() (resetOutcome, error) {
	// 串行化配置读写，避免重置期间被其他配置接口写入覆盖
	writeMu.Lock()
	defer writeMu.Unlock()

	outcome := resetOutcome{}
	wasRunning := nginxStatus().Running
	if wasRunning {
		if _, err := nginxStop(); err != nil {
			return outcome, err
		}
	}

	if err := resetRunDirFromPackage(); err != nil {
		if wasRunning {
			_, _ = nginxStart()
		}
		return outcome, err
	}

	creds, err := resetCredentials()
	if err != nil {
		if wasRunning {
			_, _ = nginxStart()
		}
		return outcome, err
	}
	outcome.Username = creds.Username
	outcome.UsingDefault = creds.UsingDefault
	outcome.WasRunning = wasRunning

	if wasRunning {
		if _, err := nginxStart(); err != nil {
			outcome.Warning = "数据已重置，但 Nginx 重新启动失败：" + err.Error()
		} else {
			outcome.Restarted = true
		}
	}
	return outcome, nil
}

func handleAuthReset(w http.ResponseWriter, r *http.Request, token string) error {
	outcome, err := resetAllData()
	if err != nil {
		return err
	}
	// 所有会话已失效，清除当前会话 Cookie，前端回到登录页
	clearSessionCookie(w)
	resp := map[string]interface{}{
		"ok":             true,
		"username":       outcome.Username,
		"usingDefault":   outcome.UsingDefault,
		"nginxRestarted": outcome.Restarted,
	}
	if outcome.Warning != "" {
		resp["warning"] = outcome.Warning
	}
	writeJSON(w, http.StatusOK, resp)
	return nil
}
