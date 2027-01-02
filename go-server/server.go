package main

import (
	"encoding/json"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	sessionCookie = "nginx_sid"
	gatewayPrefix = "/app/simple-nginx"
	maxJSONBody   = 32 << 20
)

var bearerRe = regexp.MustCompile(`(?i)^Bearer\s+`)

// tokenOf 从请求里解析会话 token：优先 cookie，其次 Authorization Bearer（便于脚本调用）
func tokenOf(r *http.Request) string {
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		return c.Value
	}
	if header := r.Header.Get("Authorization"); header != "" {
		if bearerRe.MatchString(header) {
			return strings.TrimSpace(bearerRe.ReplaceAllString(header, ""))
		}
	}
	return ""
}

func setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		Expires:  time.Now().Add(7 * 24 * time.Hour),
		MaxAge:   7 * 24 * 60 * 60,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func clientKey(r *http.Request) string {
	addr := r.RemoteAddr
	if addr == "" {
		return "local"
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		return "local"
	}
	return host
}

type apiHandler func(w http.ResponseWriter, r *http.Request, token string) error

func newHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == gatewayPrefix {
			p = "/"
		} else if strings.HasPrefix(p, gatewayPrefix+"/") {
			p = p[len(gatewayPrefix):]
		}
		r.URL.Path = p

		if p == "/api" || strings.HasPrefix(p, "/api/") {
			serveAPI(w, r)
			return
		}
		if p == "/users" && r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("respond with a resource"))
			return
		}
		serveStatic(w, r)
	})
}

func serveAPI(w http.ResponseWriter, r *http.Request) {
	// 接口数据都要求实时，禁用缓存避免 304 空响应
	w.Header().Set("Cache-Control", "no-store")

	sub := strings.TrimPrefix(r.URL.Path, "/api")
	if sub == "" {
		sub = "/"
	}
	method := r.Method

	// 公开的认证接口
	if sub == "/auth/status" && method == http.MethodGet {
		writeJSON(w, http.StatusOK, getAuthStatus(tokenOf(r)))
		return
	}
	if sub == "/auth/login" && method == http.MethodPost {
		if err := handleAuthLogin(w, r); err != nil {
			writeError(w, err)
		}
		return
	}
	if sub == "/auth/logout" && method == http.MethodPost {
		authLogout(tokenOf(r))
		clearSessionCookie(w)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}

	// 除认证接口外的所有 /api 请求都要求有效会话
	token := tokenOf(r)
	sess := getSession(token)
	if sess == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{
			"message": "未登录或会话已过期",
			"code":    "UNAUTHORIZED",
		})
		return
	}

	handler, ok := resolveRoute(method, sub)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{
			"message": "接口不存在：" + method + " " + r.URL.RequestURI(),
		})
		return
	}
	if err := handler(w, r, token); err != nil {
		writeError(w, err)
	}
}

func resolveRoute(method, sub string) (apiHandler, bool) {
	switch sub {
	case "/auth/account":
		if method == http.MethodPost {
			return handleAuthAccount, true
		}
	case "/auth/reset":
		if method == http.MethodPost {
			return handleAuthReset, true
		}
	case "/version":
		if method == http.MethodGet {
			return handleVersion, true
		}
	case "/logs":
		if method == http.MethodGet {
			return handleLogs, true
		}
	case "/logs/stream":
		if method == http.MethodGet {
			return handleLogStream, true
		}
	case "/logs/clear":
		if method == http.MethodPost {
			return handleLogClear, true
		}
	case "/logs/delete":
		if method == http.MethodPost {
			return handleLogDelete, true
		}
	case "/logs/download":
		if method == http.MethodGet {
			return handleLogDownload, true
		}
	case "/logs/sources":
		if method == http.MethodGet {
			return handleLogSources, true
		}
	case "/logs/browse":
		if method == http.MethodGet {
			return handleLogBrowse, true
		}
	case "/overview":
		if method == http.MethodGet {
			return handleOverview, true
		}
	case "/history":
		if method == http.MethodGet {
			return handleHistoryList, true
		}
	case "/history/item":
		if method == http.MethodGet {
			return handleHistoryItem, true
		}
	case "/history/restore":
		if method == http.MethodPost {
			return handleHistoryRestore, true
		}
	case "/history/clear":
		if method == http.MethodPost {
			return handleHistoryClear, true
		}
	case "/configs":
		if method == http.MethodGet {
			return handleConfigList, true
		}
	case "/main-config":
		if method == http.MethodGet {
			return handleMainConfigGet, true
		}
		if method == http.MethodPut {
			return handleMainConfigPut, true
		}
	case "/status":
		if method == http.MethodGet {
			return handleStatus, true
		}
	case "/load":
		if method == http.MethodGet {
			return handleLoad, true
		}
	case "/performance":
		if method == http.MethodGet {
			return handlePerfGet, true
		}
		if method == http.MethodPut {
			return handlePerfPut, true
		}
	case "/start":
		if method == http.MethodPost {
			return handleStart, true
		}
	case "/stop":
		if method == http.MethodPost {
			return handleStop, true
		}
	case "/reload":
		if method == http.MethodPost {
			return handleReload, true
		}
	case "/backup/export":
		if method == http.MethodGet {
			return handleBackupExport, true
		}
	case "/backup/import":
		if method == http.MethodPost {
			return handleBackupImport, true
		}
	}

	if strings.HasPrefix(sub, "/configs/") {
		rest := strings.TrimPrefix(sub, "/configs/")
		parts := strings.Split(rest, "/")
		if len(parts) >= 1 && parts[0] != "" {
			name := parts[0]
			if len(parts) == 1 {
				switch method {
				case http.MethodGet:
					return withName(name, handleConfigGet), true
				case http.MethodPut:
					return withName(name, handleConfigPut), true
				case http.MethodDelete:
					return withName(name, handleConfigDelete), true
				case http.MethodPatch:
					return withName(name, handleConfigRename), true
				}
			} else if len(parts) == 2 {
				switch parts[1] {
				case "toggle":
					if method == http.MethodPost {
						return withName(name, handleConfigToggle), true
					}
				case "rename":
					if method == http.MethodPost {
						return withName(name, handleConfigRename), true
					}
				}
			}
		}
	}
	return nil, false
}

func withName(name string, fn func(w http.ResponseWriter, r *http.Request, token, name string) error) apiHandler {
	return func(w http.ResponseWriter, r *http.Request, token string) error {
		return fn(w, r, token, name)
	}
}

/* ------------------------------ 静态资源 ------------------------------ */

func serveStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	pub := absPath_(cfg.PublicDir)
	upath := r.URL.Path
	var full string
	if upath == "/" || upath == "" {
		full = filepath.Join(pub, "index.html")
	} else {
		clean := path.Clean("/" + upath)
		full = filepath.Join(pub, filepath.FromSlash(clean))
		if full != pub && !strings.HasPrefix(full, pub+string(os.PathSeparator)) {
			http.NotFound(w, r)
			return
		}
	}
	st, err := os.Stat(full)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if st.IsDir() {
		full = filepath.Join(full, "index.html")
		st, err = os.Stat(full)
		if err != nil {
			http.NotFound(w, r)
			return
		}
	}
	f, err := os.Open(full)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	if ctype := contentTypeForName(full); ctype != "" {
		w.Header().Set("Content-Type", ctype)
	}
	http.ServeContent(w, r, filepath.Base(full), st.ModTime(), f)
}

// contentTypeForName 尽量与 Express 静态服务的类型和字符集保持一致
func contentTypeForName(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".html", ".htm":
		return "text/html; charset=UTF-8"
	case ".js", ".mjs":
		return "application/javascript; charset=UTF-8"
	case ".css":
		return "text/css; charset=UTF-8"
	case ".json":
		return "application/json; charset=UTF-8"
	case ".txt":
		return "text/plain; charset=UTF-8"
	case ".xml":
		return "application/xml; charset=UTF-8"
	case ".svg":
		return "image/svg+xml"
	}
	return mime.TypeByExtension(filepath.Ext(name))
}

/* ------------------------------ 认证处理器 ------------------------------ */

func handleAuthLogin(w http.ResponseWriter, r *http.Request) error {
	body := readJSONMap(r.Body, maxJSONBody)
	usernameRaw, hasUser := body["username"]
	passwordRaw, hasPass := body["password"]
	username := trimJS(rawToOptString(usernameRaw, hasUser))
	password := rawToOptString(passwordRaw, hasPass)
	if username == "" || password == "" {
		return fail("请输入账号和密码", 400)
	}
	result, err := authLogin(username, password, clientKey(r))
	if err != nil {
		return err
	}
	setSessionCookie(w, result.Token)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":           true,
		"username":     result.Username,
		"usingDefault": result.UsingDefault,
	})
	return nil
}

func jsOrEmptyString(raw json.RawMessage, present bool) string {
	if !present || rawIsNull(raw) {
		return ""
	}
	s := strings.TrimSpace(string(raw))
	if len(s) == 0 {
		return ""
	}
	if s[0] == '"' {
		var out string
		if json.Unmarshal(raw, &out) == nil {
			return out
		}
		return ""
	}
	// JS 里 0 / false / NaN 等 falsy 值经 `|| ''` 后为 ''
	if s == "0" || s == "false" || s == "null" {
		return ""
	}
	return rawStringValue(raw)
}

func handleAuthAccount(w http.ResponseWriter, r *http.Request, token string) error {
	body := readJSONMap(r.Body, maxJSONBody)
	var input accountInput

	if raw, ok := body["username"]; ok && !rawIsNull(raw) {
		u := rawStringValue(raw)
		input.Username = &u
	}
	curRaw, hasCur := body["currentPassword"]
	input.CurrentPassword = jsOrEmptyString(curRaw, hasCur)
	newRaw, hasNew := body["newPassword"]
	if hasNew && !rawIsNull(newRaw) {
		input.NewPassword = rawStringValue(newRaw)
	} else {
		input.NewPassword = ""
	}

	result, err := updateAccount(token, input)
	if err != nil {
		return err
	}
	// 凭证已变更，所有会话失效：清除当前会话 Cookie，前端回到登录页
	clearSessionCookie(w)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":           true,
		"username":     result.Username,
		"usingDefault": result.UsingDefault,
	})
	return nil
}
