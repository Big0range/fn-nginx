package nginx

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"nginx-panel/internal/config"
	"nginx-panel/internal/history"
	"nginx-panel/internal/sites"
)

const (
	execTimeout = 15 * time.Second
	maxOutput   = 2 * 1024 * 1024
	sigKill     = 9
	sigUsr1     = 10 // Linux SIGUSR1：通知 nginx 重新打开日志文件
)

type apiError struct {
	status  int
	message string
}

func (e *apiError) Error() string { return e.message }
func (e *apiError) Status() int   { return e.status }
func fail(status int, msg string) error {
	return &apiError{status, msg}
}

// StatusError 供路由层读取状态码。
func StatusError(err error) (int, bool) {
	if e, ok := err.(interface{ Status() int }); ok {
		return e.Status(), true
	}
	return 0, false
}

type StatusInfo struct {
	Running bool   `json:"running"`
	PID     *int   `json:"pid"`
	Version string `json:"version"`
}

type StubStatus struct {
	Active   int `json:"active"`
	Accepts  int `json:"accepts"`
	Handled  int `json:"handled"`
	Requests int `json:"requests"`
	Reading  int `json:"reading"`
	Writing  int `json:"writing"`
	Waiting  int `json:"waiting"`
}

type ProcessInfo struct {
	Workers int     `json:"workers"`
	CPU     float64 `json:"cpu"`
	Memory  int     `json:"memory"`
}

type LoadData struct {
	Stub       *StubStatus  `json:"stub"`
	Process    *ProcessInfo `json:"process"`
	StubReason string       `json:"stubReason"`
	StubDetail string       `json:"stubDetail"`
}

type Controller struct {
	cfg         *config.Config
	hist        *history.Store
	versionOnce sync.Once
	versionVal  string
	stubModOnce sync.Once
	stubModVal  *bool
}

func New(cfg *config.Config, hist *history.Store) *Controller {
	return &Controller{cfg: cfg, hist: hist}
}

func isWin() bool { return runtime.GOOS == "windows" }

func winHint(msg string) string {
	if isWin() {
		return msg + "（当前为 Windows 环境，nginx 为 Linux 二进制，无法直接执行）"
	}
	return msg
}

func prefixArg(dir string) string {
	if strings.HasSuffix(dir, "/") || strings.HasSuffix(dir, "\\") {
		return dir
	}
	return dir + string(filepath.Separator)
}

func (c *Controller) pidFiles() []string {
	return []string{
		filepath.Join(c.cfg.NginxHome, "logs", "nginx.pid"),
		filepath.Join(c.cfg.NginxHome, "run", "nginx.pid"),
		filepath.Join(c.cfg.NginxHome, "nginx.pid"),
	}
}

func (c *Controller) readPid() (int, error) {
	for _, f := range c.pidFiles() {
		raw, err := os.ReadFile(f)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return 0, err
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
		if err == nil && pid > 0 {
			return pid, nil
		}
	}
	return 0, nil
}

func (c *Controller) run(args ...string) (string, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), execTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.cfg.NginxBin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		out := strings.TrimSpace(stderr.String())
		var msg string
		switch {
		case errors.Is(err, os.ErrNotExist):
			if _, statErr := os.Stat(c.cfg.NginxBin); statErr == nil {
				msg = winHint("无法执行 nginx 二进制：" + c.cfg.NginxBin)
			} else {
				msg = "找不到 nginx 可执行文件：" + c.cfg.NginxBin
			}
		case errors.Is(err, os.ErrPermission):
			msg = winHint("没有执行权限或无法执行：" + c.cfg.NginxBin)
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			msg = fmt.Sprintf("执行 nginx 命令超时（%dms）", execTimeout.Milliseconds())
		default:
			if out != "" {
				msg = winHint(out)
			} else {
				msg = winHint(err.Error())
			}
		}
		return stdout.String(), stderr.String(), fail(500, msg)
	}
	return stdout.String(), stderr.String(), nil
}

func execCommand(name string, args []string, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func pollUntil(check func() bool, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if check() {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return check()
}

func getVersionFromBinary(file string) string {
	data, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	re := regexp.MustCompile(`(?i)nginx/(\d+\.\d+\.\d+[a-zA-Z0-9._-]*)`)
	if m := re.FindSubmatch(data); len(m) > 1 {
		return string(m[1])
	}
	return ""
}

func (c *Controller) getVersion() string {
	c.versionOnce.Do(func() {
		stdout, stderr, err := c.run("-v")
		if err == nil {
			re := regexp.MustCompile(`(?i)nginx/([a-zA-Z0-9._-]+)`)
			if m := re.FindStringSubmatch(stderr + "\n" + stdout); len(m) > 1 {
				c.versionVal = m[1]
				return
			}
		}
		c.versionVal = getVersionFromBinary(c.cfg.NginxBin)
	})
	return c.versionVal
}

func (c *Controller) Status() (StatusInfo, error) {
	version := c.getVersion()
	pid, err := c.readPid()
	if err != nil || pid == 0 || !isAlive(pid) {
		return StatusInfo{Running: false, PID: nil, Version: version}, nil
	}
	return StatusInfo{Running: true, PID: &pid, Version: version}, nil
}

func (c *Controller) Start() (map[string]any, error) {
	current, err := c.Status()
	if err != nil {
		return nil, err
	}
	if current.Running {
		return nil, fail(409, fmt.Sprintf("Nginx 已在运行（PID %d）", *current.PID))
	}
	if _, err := os.Stat(c.cfg.NginxBin); err != nil {
		return nil, fail(500, "找不到 nginx 可执行文件："+c.cfg.NginxBin)
	}
	if _, err := os.Stat(c.cfg.NginxC); err != nil {
		return nil, fail(500, "找不到主配置文件："+c.cfg.NginxC)
	}
	if err := os.MkdirAll(c.cfg.NginxHome, 0755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(c.cfg.NginxHome, "logs"), 0755); err != nil {
		return nil, err
	}
	if _, _, err := c.run("-p", prefixArg(c.cfg.NginxHome), "-c", c.cfg.NginxC); err != nil {
		return nil, err
	}
	started := pollUntil(func() bool {
		st, err := c.Status()
		return err == nil && st.Running
	}, 3*time.Second)
	if !started {
		return nil, fail(500, "启动命令已执行，但未检测到 Nginx 进程，请检查 logs/error.log")
	}
	after, _ := c.Status()
	return map[string]any{"ok": true, "pid": after.PID}, nil
}

func (c *Controller) Stop() (map[string]any, error) {
	current, err := c.Status()
	if err != nil {
		return nil, err
	}
	if !current.Running {
		return nil, fail(409, "Nginx 未运行")
	}
	if _, _, err := c.run("-p", prefixArg(c.cfg.NginxHome), "-c", c.cfg.NginxC, "-s", "stop"); err != nil {
		return nil, err
	}
	stopped := pollUntil(func() bool {
		st, err := c.Status()
		return err == nil && !st.Running
	}, 3*time.Second)
	if !stopped && current.PID != nil {
		_ = killPID(*current.PID, sigKill)
		stopped = pollUntil(func() bool {
			st, err := c.Status()
			return err == nil && !st.Running
		}, 2*time.Second)
	}
	if !stopped {
		return nil, fail(500, fmt.Sprintf("Nginx 进程无法终止（PID %d），请检查 logs/error.log", *current.PID))
	}
	for _, f := range c.pidFiles() {
		_ = os.Remove(f)
	}
	return map[string]any{"ok": true}, nil
}

func (c *Controller) Reload() (map[string]any, error) {
	current, err := c.Status()
	if err != nil {
		return nil, err
	}
	if !current.Running {
		return nil, fail(409, "Nginx 未运行")
	}
	if _, _, err := c.run("-p", prefixArg(c.cfg.NginxHome), "-c", c.cfg.NginxC, "-s", "reload"); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (c *Controller) ReopenLogs() map[string]any {
	current, err := c.Status()
	if err != nil || !current.Running || current.PID == nil {
		return map[string]any{"ok": false, "skipped": true}
	}
	if err := killPID(*current.PID, sigUsr1); err != nil {
		return map[string]any{"ok": false, "message": err.Error()}
	}
	return map[string]any{"ok": true}
}

// BasicCheck 跨平台基础语法检查：引号闭合、花括号配对、忽略注释。
func BasicCheck(text string) (bool, string) {
	depth := 0
	quote := byte(0)
	quoteLine := 0
	line := 1
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		ch := runes[i]
		if quote != 0 {
			if ch == '\\' {
				if i+1 < len(runes) && runes[i+1] == '\n' {
					line++
				}
				i++
				continue
			}
			if byte(ch) == quote {
				quote = 0
			}
			if ch == '\n' {
				line++
			}
			continue
		}
		if ch == '#' {
			for i < len(runes) && runes[i] != '\n' {
				i++
			}
			if i < len(runes) {
				line++
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = byte(ch)
			quoteLine = line
			continue
		}
		if ch == '{' {
			depth++
		} else if ch == '}' {
			depth--
			if depth < 0 {
				return false, fmt.Sprintf("第 %d 行有多余的 “}”", line)
			}
		}
		if ch == '\n' {
			line++
		}
	}
	if quote != 0 {
		return false, fmt.Sprintf("第 %d 行开始的引号未闭合", quoteLine)
	}
	if depth != 0 {
		return false, fmt.Sprintf("花括号未配对：缺少 %d 个 “}”", depth)
	}
	return true, ""
}

func (c *Controller) CanTest() bool {
	return !isWin() && fileExists(c.cfg.NginxBin)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (c *Controller) testOutput() (bool, string, error) {
	if !c.CanTest() {
		if isWin() {
			return false, "当前为 Windows 环境，无法执行 nginx -t，仅完成基础语法检查", nil
		}
		return false, "找不到 nginx 可执行文件，已跳过 nginx -t", nil
	}
	stdout, stderr, err := c.run("-t", "-p", prefixArg(c.cfg.NginxHome), "-c", c.cfg.NginxC)
	if err != nil {
		return false, "", fail(422, err.Error())
	}
	out := strings.TrimSpace(stderr + "\n" + stdout)
	return true, out, nil
}

// WriteConfigWithCheck 写入配置后执行 nginx -t，失败则回滚原文件并抛出 422。
func (c *Controller) WriteConfigWithCheck(file, content string) (bool, string, error) {
	ok, msg := BasicCheck(content)
	if !ok {
		return false, "", fail(422, "配置语法错误："+msg)
	}
	original, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		return false, "", err
	}
	hasOriginal := err == nil
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		return false, "", err
	}
	if err := os.WriteFile(file, []byte(content), 0644); err != nil {
		return false, "", err
	}
	checked, output, err := c.testOutput()
	if err != nil {
		if hasOriginal {
			_ = os.WriteFile(file, original, 0644)
		} else {
			_ = os.Remove(file)
		}
		return false, "", fail(422, "配置语法校验失败，未保存："+err.Error())
	}
	return checked, output, nil
}

/* ------------------------------ 负载统计 ------------------------------ */

type stubTarget struct {
	Host       string
	Port       int
	Path       string
	SSL        bool
	HostHeader string
}

func (t stubTarget) Key() string {
	return fmt.Sprintf("%s|%d|%s|%s|%v", t.Host, t.Port, t.Path, t.HostHeader, t.SSL)
}

func (t stubTarget) URL() string {
	scheme := "http"
	if t.SSL {
		scheme = "https"
	}
	host := t.Host
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return fmt.Sprintf("%s://%s:%d%s", scheme, host, t.Port, t.Path)
}

func (c *Controller) stubTargetsFromConfig() []stubTarget {
	var targets []stubTarget
	seen := make(map[string]bool)
	add := func(address string, port int, stubPath string, ssl bool, hostHeader string) {
		host := "127.0.0.1"
		if address != "" && address != "*" && address != "0.0.0.0" && address != "::" && address != "[::]" {
			host = address
			if host == "localhost" {
				host = "127.0.0.1"
			}
			host = strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
		}
		t := stubTarget{Host: host, Port: port, Path: stubPath, SSL: ssl, HostHeader: hostHeader}
		if seen[t.Key()] {
			return
		}
		seen[t.Key()] = true
		targets = append(targets, t)
	}

	locPathRe := regexp.MustCompile(`^(?:=|~\*?|\^~)$`)
	badPathRe := regexp.MustCompile(`[\^$*]`)
	for _, fi := range sites.ReadConfigFiles(c.cfg, true) {
		tree := sites.ParseConfig(fi.Content)
		var visit func(*sites.Node)
		visit = func(node *sites.Node) {
			for _, child := range node.Children {
				if child.Name == "server" && child.Children != nil {
					stubPath := ""
					hasStub := false
					var scan func(*sites.Node, string)
					scan = func(n *sites.Node, locPath string) {
						for _, cc := range n.Children {
							if cc.Children != nil {
								nextPath := locPath
								if cc.Name == "location" && len(cc.Args) > 0 {
									p := cc.Args[0]
									if locPathRe.MatchString(p) && len(cc.Args) > 1 {
										p = cc.Args[1]
									}
									if strings.HasPrefix(p, "/") && !badPathRe.MatchString(p) {
										nextPath = p
									}
								}
								scan(cc, nextPath)
							} else if cc.Name == "stub_status" {
								hasStub = true
								if stubPath == "" {
									stubPath = locPath
								}
							}
						}
					}
					scan(child, "/")
					if hasStub {
						var listens []sites.Listen
						hostHeader := ""
						for _, cc := range child.Children {
							if cc.Children != nil || len(cc.Args) == 0 {
								continue
							}
							if cc.Name == "listen" {
								listens = append(listens, sites.ParseListen(cc.Args[0], cc.Args[1:]))
							} else if cc.Name == "server_name" && hostHeader == "" {
								for _, name := range cc.Args {
									if name != "" && name != "_" && !strings.HasPrefix(name, "~") && !strings.HasPrefix(name, "*") {
										hostHeader = name
										break
									}
								}
							}
						}
						if len(listens) == 0 {
							listens = append(listens, sites.Listen{Address: "*", Port: sites.ParseListen("80", nil).Port})
						}
						for _, l := range listens {
							if l.Address == "unix" {
								continue
							}
							port := 80
							if l.Port != nil {
								port = *l.Port
							}
							p := stubPath
							if p == "" {
								p = "/"
							}
							add(l.Address, port, p, l.SSL, hostHeader)
						}
					}
					return
				}
				if child.Children != nil {
					visit(child)
				}
			}
		}
		visit(tree)
	}
	return targets
}

func parseStubURL(raw string) *stubTarget {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil
	}
	port := 80
	if u.Scheme == "https" {
		port = 443
	}
	if p := u.Port(); p != "" {
		v, err := strconv.Atoi(p)
		if err != nil {
			return nil
		}
		port = v
	}
	host := u.Hostname()
	path := u.Path
	if path == "" {
		path = "/"
	}
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	return &stubTarget{Host: host, Port: port, Path: path, SSL: u.Scheme == "https"}
}

func detectStubModuleFromText(text string) *bool {
	re := regexp.MustCompile(`configure arguments:([^\r\n\x00]*)`)
	m := re.FindStringSubmatch(text)
	if len(m) < 2 {
		return nil
	}
	v := regexp.MustCompile(`(?:^|\s)--with-http_stub_status_module(?:\s|$)`).MatchString(m[1])
	return &v
}

func (c *Controller) hasStubModule() *bool {
	c.stubModOnce.Do(func() {
		stdout, stderr, err := c.run("-V")
		if err == nil {
			c.stubModVal = detectStubModuleFromText(stderr + "\n" + stdout)
		}
		if c.stubModVal == nil {
			data, err := os.ReadFile(c.cfg.NginxBin)
			if err == nil {
				c.stubModVal = detectStubModuleFromText(string(data))
			}
		}
	})
	return c.stubModVal
}

func httpGet(target stubTarget, timeout time.Duration) (bool, int, string, string) {
	client := &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // 自签证书也能读取 stub_status
		},
	}
	req, err := http.NewRequest("GET", target.URL(), nil)
	if err != nil {
		return false, 0, "", err.Error()
	}
	if target.HostHeader != "" {
		port := target.Port
		if port == 80 || port == 443 {
			req.Host = target.HostHeader
		} else {
			req.Host = fmt.Sprintf("%s:%d", target.HostHeader, port)
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return false, 0, "", err.Error()
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return false, resp.StatusCode, "", err.Error()
	}
	return resp.StatusCode == 200, resp.StatusCode, string(body), ""
}

var stubStatusRe = regexp.MustCompile(`(?is)Active connections:\s*(\d+)[\s\S]*?server accepts handled requests\s*([\d\s]+)[\s\S]*?Reading:\s*(\d+)\s*Writing:\s*(\d+)\s*Waiting:\s*(\d+)`)

func parseStubStatus(text string) *StubStatus {
	m := stubStatusRe.FindStringSubmatch(text)
	if len(m) < 6 {
		return nil
	}
	nums := strings.Fields(strings.TrimSpace(m[2]))
	if len(nums) < 3 {
		return nil
	}
	toInt := func(s string) int {
		v, _ := strconv.Atoi(s)
		return v
	}
	return &StubStatus{
		Active:   toInt(m[1]),
		Accepts:  toInt(nums[0]),
		Handled:  toInt(nums[1]),
		Requests: toInt(nums[2]),
		Reading:  toInt(m[3]),
		Writing:  toInt(m[4]),
		Waiting:  toInt(m[5]),
	}
}

func (c *Controller) readStubStatus() (*StubStatus, string, string) {
	var targets []stubTarget
	if c.cfg.StubURL != "" {
		if custom := parseStubURL(c.cfg.StubURL); custom != nil {
			targets = append(targets, *custom)
		}
	} else {
		targets = c.stubTargetsFromConfig()
	}
	moduleMissing := func() bool {
		m := c.hasStubModule()
		return m != nil && !*m
	}
	if len(targets) == 0 {
		if c.cfg.StubURL == "" && moduleMissing() {
			return nil, "module-missing", "内置 Nginx 未使用 --with-http_stub_status_module 编译"
		}
		detail := ""
		if c.cfg.StubURL != "" {
			detail = "NGINX_STUB_URL 格式无效"
		}
		return nil, "not-configured", detail
	}
	var failures []string
	for _, t := range targets {
		ok, code, body, errMsg := httpGet(t, 1500*time.Millisecond)
		if ok {
			if parsed := parseStubStatus(body); parsed != nil {
				return parsed, "ok", ""
			}
			failures = append(failures, t.URL()+" 返回内容无法解析")
		} else if code > 0 {
			failures = append(failures, fmt.Sprintf("%s 返回 HTTP %d", t.URL(), code))
		} else {
			if errMsg == "" {
				errMsg = "无法连接"
			}
			failures = append(failures, t.URL()+"："+errMsg)
		}
	}
	if c.cfg.StubURL == "" && moduleMissing() {
		return nil, "module-missing", "内置 Nginx 未使用 --with-http_stub_status_module 编译"
	}
	if len(failures) > 3 {
		failures = failures[:3]
	}
	return nil, "unreachable", strings.Join(failures, "；")
}

func (c *Controller) Load() LoadData {
	stub, reason, detail := c.readStubStatus()
	proc, _ := readWorkers()
	return LoadData{Stub: stub, Process: proc, StubReason: reason, StubDetail: detail}
}
