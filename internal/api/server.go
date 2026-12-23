package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"

	"nginx-panel/internal/auth"
	"nginx-panel/internal/config"
	"nginx-panel/internal/history"
	"nginx-panel/internal/nginx"
)

type Server struct {
	cfg      *config.Config
	auth     *auth.Authenticator
	hist     *history.Store
	nginx    *nginx.Controller
	writeMu  sync.Mutex
	publicFS fs.FS
}

func New(cfg *config.Config, publicFS fs.FS) *Server {
	hist := history.New(cfg)
	return &Server{
		cfg:      cfg,
		auth:     auth.New(cfg.AuthFile),
		hist:     hist,
		nginx:    nginx.New(cfg, hist),
		publicFS: publicFS,
	}
}

type statusCoder interface {
	Status() int
}

func statusOf(err error) int {
	if e, ok := err.(statusCoder); ok {
		return e.Status()
	}
	var ae *auth.HTTPError
	if errors.As(err, &ae) {
		return ae.Status
	}
	return 500
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	status := statusOf(err)
	if status >= 500 {
		log.Printf("internal error: %v", err)
	}
	writeJSON(w, status, map[string]any{"message": err.Error()})
}

func fail(status int, msg string) error {
	return &httpError{status, msg}
}

type httpError struct {
	status  int
	message string
}

func (e *httpError) Error() string { return e.message }
func (e *httpError) Status() int   { return e.status }

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(r.Body, 4*1024*1024))
	if err != nil {
		return fail(400, "读取请求体失败")
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return fail(400, "请求体为空")
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fail(400, "请求体 JSON 格式错误")
	}
	return nil
}

// Handler 组装认证中间件与全部路由。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/version", s.handleVersion)
	mux.HandleFunc("GET /api/auth/status", s.handleAuthStatus)
	mux.HandleFunc("POST /api/auth/setup", s.handleAuthSetup)
	mux.HandleFunc("POST /api/auth/login", s.handleAuthLogin)
	mux.HandleFunc("POST /api/auth/logout", s.handleAuthLogout)
	mux.HandleFunc("POST /api/auth/password", s.handleAuthPassword)

	mux.HandleFunc("GET /api/status", s.handleStatus)
	mux.HandleFunc("GET /api/load", s.handleLoad)
	mux.HandleFunc("GET /api/performance", s.handlePerformance)
	mux.HandleFunc("PUT /api/performance", s.handleUpdatePerformance)
	mux.HandleFunc("GET /api/logs", s.handleLogs)
	mux.HandleFunc("GET /api/logs/sources", s.handleLogSources)
	mux.HandleFunc("GET /api/logs/download", s.handleLogDownload)
	mux.HandleFunc("POST /api/logs/clear", s.handleLogsClear)
	mux.HandleFunc("POST /api/logs/delete", s.handleLogsDelete)
	mux.HandleFunc("GET /api/overview", s.handleOverview)
	mux.HandleFunc("GET /api/history", s.handleHistoryList)
	mux.HandleFunc("GET /api/history/item", s.handleHistoryItem)
	mux.HandleFunc("POST /api/history/restore", s.handleHistoryRestore)
	mux.HandleFunc("GET /api/configs", s.handleConfigsList)
	mux.HandleFunc("GET /api/main-config", s.handleReadMain)
	mux.HandleFunc("PUT /api/main-config", s.handleWriteMain)
	mux.HandleFunc("GET /api/configs/{name}", s.handleReadConfig)
	mux.HandleFunc("PUT /api/configs/{name}", s.handleWriteConfig)
	mux.HandleFunc("DELETE /api/configs/{name}", s.handleDeleteConfig)
	mux.HandleFunc("POST /api/start", s.handleStart)
	mux.HandleFunc("POST /api/stop", s.handleStop)
	mux.HandleFunc("POST /api/reload", s.handleReload)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 404, map[string]any{"message": "接口不存在：" + r.Method + " " + r.URL.Path})
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
			if !strings.HasPrefix(r.URL.Path, "/api/auth/") && !s.auth.IsValidToken(s.tokenOf(r)) {
				writeJSON(w, 401, map[string]any{"message": "未登录或会话已过期", "code": "UNAUTHORIZED"})
				return
			}
			mux.ServeHTTP(w, r)
			return
		}
		s.serveStatic(w, r)
	})
}

func (s *Server) tokenOf(r *http.Request) string {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(strings.ToLower(h), "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	if q := r.URL.Query().Get("token"); q != "" {
		return q
	}
	if c, err := r.Cookie("token"); err == nil && c.Value != "" {
		return c.Value
	}
	// 兼容请求体里带 token 的调用方式，且不影响后续 JSON 解析
	if r.Body != nil && (r.Method == "POST" || r.Method == "PUT" || r.Method == "DELETE") {
		raw, err := io.ReadAll(io.LimitReader(r.Body, 4*1024*1024))
		if err == nil && len(raw) > 0 {
			r.Body = io.NopCloser(bytes.NewReader(raw))
			var body map[string]any
			if json.Unmarshal(raw, &body) == nil {
				if t, ok := body["token"].(string); ok {
					return t
				}
			}
		}
	}
	return ""
}

func setTokenCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     "token",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func clearTokenCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     "token",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

var usernameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,32}$`)

func validateUsername(raw any) (string, error) {
	v := strings.TrimSpace(fmt.Sprint(raw))
	if !usernameRe.MatchString(v) {
		return "", fail(400, "账号仅支持 1-32 位字母、数字、点、下划线、短横线")
	}
	return v, nil
}

func validatePassword(raw any) (string, error) {
	v := fmt.Sprint(raw)
	if len([]rune(v)) < 6 {
		return "", fail(400, "密码至少 6 位")
	}
	if len([]rune(v)) > 128 {
		return "", fail(400, "密码过长")
	}
	return v, nil
}

func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"version": s.cfg.AppVersion})
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	token := s.tokenOf(r)
	writeJSON(w, 200, map[string]any{
		"setup":         s.auth.IsInitialized(),
		"authenticated": s.auth.IsValidToken(token),
		"username":      s.auth.UsernameOf(token),
	})
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	username, err := validateUsername(body["username"])
	if err != nil {
		writeError(w, err)
		return
	}
	password, err := validatePassword(body["password"])
	if err != nil {
		writeError(w, err)
		return
	}
	if _, err := s.auth.Setup(username, password); err != nil {
		writeError(w, err)
		return
	}
	token, name, err := s.auth.Login(username, password)
	if err != nil {
		writeError(w, err)
		return
	}
	setTokenCookie(w, token)
	writeJSON(w, 200, map[string]any{"ok": true, "username": name, "token": token})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	username, err := validateUsername(body["username"])
	if err != nil {
		writeError(w, err)
		return
	}
	password := fmt.Sprint(body["password"])
	token, name, err := s.auth.Login(username, password)
	if err != nil {
		writeError(w, err)
		return
	}
	setTokenCookie(w, token)
	writeJSON(w, 200, map[string]any{"ok": true, "username": name, "token": token})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	s.auth.Logout(s.tokenOf(r))
	clearTokenCookie(w)
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleAuthPassword(w http.ResponseWriter, r *http.Request) {
	token := s.tokenOf(r)
	if !s.auth.IsValidToken(token) {
		writeError(w, fail(401, "未登录或会话已过期"))
		return
	}
	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	username := s.auth.UsernameOf(token)
	oldPassword := fmt.Sprint(body["oldPassword"])
	newPassword, err := validatePassword(body["newPassword"])
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.auth.ChangePassword(username, oldPassword, newPassword); err != nil {
		writeError(w, err)
		return
	}
	s.auth.LogoutAll(username)
	clearTokenCookie(w)
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" && r.Method != "HEAD" {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	var root fs.FS
	if s.cfg.PublicDir != "" {
		root = os.DirFS(s.cfg.PublicDir)
	} else {
		root = s.publicFS
	}
	if root == nil {
		http.Error(w, "前端资源未找到，请在 html/ 目录执行 npm run build", http.StatusNotFound)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	if path == "" {
		path = "index.html"
	}
	if f, err := fs.Stat(root, path); err == nil && !f.IsDir() {
		http.FileServer(http.FS(root)).ServeHTTP(w, r)
		return
	}
	// SPA 回退到首页
	data, err := fs.ReadFile(root, "index.html")
	if err != nil {
		http.Error(w, "前端资源未找到", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if r.Method == "GET" {
		_, _ = w.Write(data)
	}
}
