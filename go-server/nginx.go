package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net"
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
	"syscall"
	"time"
)

const execTimeout = 15 * time.Second

var uiIsWin = runtime.GOOS == "windows"

func isWinHint(message string) string {
	if uiIsWin {
		return message + "（当前为 Windows 环境，nginx 为 Linux 二进制，无法直接执行）"
	}
	return message
}

/* ------------------------------ 执行命令 ------------------------------ */

func execWithTimeout(cmd string, args []string, timeout time.Duration) (string, string, error, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	c := exec.CommandContext(ctx, cmd, args...)
	var out, errb bytes.Buffer
	c.Stdout = &out
	c.Stderr = &errb
	err := c.Run()
	timedOut := ctx.Err() == context.DeadlineExceeded
	return out.String(), errb.String(), err, timedOut
}

func runNginx(args ...string) (string, string, error) {
	// 安装/解压后可能丢失可执行位，执行前兜底补上
	ensureExecutable(cfg.Nginx)
	stdout, stderr, err, timedOut := execWithTimeout(cfg.Nginx, args, execTimeout)
	if err == nil {
		return stdout, stderr, nil
	}
	if timedOut {
		return "", "", fail("执行 nginx 命令超时（"+itoa(execTimeout.Milliseconds())+"ms）", 500)
	}
	var message string
	switch {
	case errors.Is(err, exec.ErrNotFound) || os.IsNotExist(err) || errors.Is(err, os.ErrNotExist):
		if pathExists(cfg.Nginx) {
			message = isWinHint("无法执行 nginx 二进制：" + cfg.Nginx)
		} else {
			message = "找不到 nginx 可执行文件：" + cfg.Nginx
		}
	case os.IsPermission(err):
		message = isWinHint("没有执行权限或无法执行：" + cfg.Nginx)
	default:
		output := strings.TrimSpace(stderr)
		if output == "" {
			output = err.Error()
		}
		if output == "" {
			output = "执行 nginx 命令失败"
		}
		message = isWinHint(output)
	}
	return "", "", fail(message, 500)
}

/* ------------------------------ 进程探测 ------------------------------ */

func pidFiles() []string {
	return []string{
		filepath.Join(cfg.NginxP, "logs", "nginx.pid"),
		filepath.Join(cfg.NginxP, "run", "nginx.pid"),
		filepath.Join(cfg.NginxP, "nginx.pid"),
	}
}

func readPid() (int, bool, error) {
	for _, file := range pidFiles() {
		data, err := os.ReadFile(file)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return 0, false, err
		}
		pid, ok := parseJSIntPrefix(strings.TrimSpace(string(data)))
		if ok && pid > 0 {
			return pid, true, nil
		}
	}
	return 0, false, nil
}

/* ------------------------------ 配置语法校验 ------------------------------ */

func canTest() bool {
	return !uiIsWin && pathExists(cfg.Nginx)
}

// basicCheck 跨平台基础语法检查：引号闭合、花括号配对、注释忽略
func basicCheck(text string) (bool, string) {
	src := text
	depth := 0
	var quote byte
	quoteLine := 0
	line := 1

	for i := 0; i < len(src); i++ {
		ch := src[i]
		if quote != 0 {
			if ch == '\\' {
				if i+1 < len(src) && src[i+1] == '\n' {
					line++
				}
				i++
				continue
			}
			if ch == quote {
				quote = 0
			}
			if ch == '\n' {
				line++
			}
			continue
		}
		if ch == '#' {
			for i < len(src) && src[i] != '\n' {
				i++
			}
			if i < len(src) {
				line++
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			quoteLine = line
			continue
		}
		if ch == '{' {
			depth++
		} else if ch == '}' {
			depth--
			if depth < 0 {
				return false, "第 " + itoa(int64(line)) + " 行有多余的 “}”"
			}
		}
		if ch == '\n' {
			line++
		}
	}

	if quote != 0 {
		return false, "第 " + itoa(int64(quoteLine)) + " 行开始的引号未闭合"
	}
	if depth != 0 {
		return false, "花括号未配对：缺少 " + itoa(int64(depth)) + " 个 “}”"
	}
	return true, ""
}

// testConfig 运行 nginx -t（仅 Linux / 可执行环境）
func testConfig() (bool, string, error) {
	if !canTest() {
		output := "找不到 nginx 可执行文件，已跳过 nginx -t"
		if uiIsWin {
			output = "当前为 Windows 环境，无法执行 nginx -t，仅完成基础语法检查"
		}
		return false, output, nil
	}
	stdout, stderr, err := runNginx("-t", "-p", prefixArg(cfg.NginxP), "-c", cfg.NginxC)
	if err != nil {
		return false, "", fail(err.Error(), 422)
	}
	output := strings.TrimSpace(stderr + "\n" + stdout)
	return true, output, nil
}

/* ------------------------------ 版本号 ------------------------------ */

var versionRegexp = regexp.MustCompile(`(?i)nginx/([\w.\-]+)`)
var versionBinaryRegexp = regexp.MustCompile(`(?i)nginx/(\d+\.\d+\.\d+[\w.\-]*)`)

func versionFromBinary() *string {
	data, err := os.ReadFile(cfg.Nginx)
	if err != nil {
		return nil
	}
	m := versionBinaryRegexp.FindStringSubmatch(string(data))
	if m == nil {
		return nil
	}
	v := m[1]
	return &v
}

var (
	versionOnce sync.Once
	versionVal  *string
)

func getVersion() *string {
	versionOnce.Do(func() {
		stdout, stderr, err := runNginx("-v")
		if err == nil {
			text := stderr + "\n" + stdout
			if m := versionRegexp.FindStringSubmatch(text); m != nil {
				v := m[1]
				versionVal = &v
				return
			}
			versionVal = nil
			return
		}
		versionVal = versionFromBinary()
	})
	return versionVal
}

/* ------------------------------ 负载统计 ------------------------------ */

type stubTarget struct {
	host       string
	port       int
	path       string
	ssl        bool
	hostHeader string
}

var stubLocationModRe = regexp.MustCompile(`^(?:=|~\*?|\^~)$`)

func stubTargetsFromConfig() []stubTarget {
	targets := make([]stubTarget, 0)
	seen := make(map[string]bool)

	addTarget := func(address string, port int, stubPath string, ssl bool, hostHeader string) {
		host := "127.0.0.1"
		if address != "" && address != "*" && address != "0.0.0.0" && address != "::" && address != "[::]" {
			if address == "localhost" {
				host = "127.0.0.1"
			} else {
				host = address
			}
			if len(host) >= 2 && host[0] == '[' && host[len(host)-1] == ']' {
				host = host[1 : len(host)-1]
			}
		}
		sslChar := ""
		if ssl {
			sslChar = "s"
		}
		key := host + "|" + itoa(int64(port)) + "|" + stubPath + "|" + hostHeader + "|" + sslChar
		if seen[key] {
			return
		}
		seen[key] = true
		targets = append(targets, stubTarget{host: host, port: port, path: stubPath, ssl: ssl, hostHeader: hostHeader})
	}

	var visit func(node *cfgNode)
	visit = func(node *cfgNode) {
		for _, child := range node.Children {
			if child.Name == "server" && child.IsBlock {
				stubPath := ""
				pathSet := false
				hasStub := false

				var scan func(n *cfgNode, locPath string)
				scan = func(n *cfgNode, locPath string) {
					for _, c := range n.Children {
						if c.IsBlock {
							nextPath := locPath
							if c.Name == "location" && len(c.Args) > 0 {
								p := c.Args[0]
								if stubLocationModRe.MatchString(p) && len(c.Args) > 1 {
									p = c.Args[1]
								}
								if p != "" && p[0] == '/' && !strings.ContainsAny(p, "^$*") {
									nextPath = p
								}
							}
							scan(c, nextPath)
						} else if c.Name == "stub_status" {
							hasStub = true
							if !pathSet {
								stubPath = locPath
								pathSet = true
							}
						}
					}
				}
				scan(child, "/")

				if hasStub {
					listens := make([]Listen, 0)
					hostHeader := ""
					for _, c := range child.Children {
						if c.IsBlock || len(c.Args) == 0 {
							continue
						}
						if c.Name == "listen" {
							listens = append(listens, parseListen(c.Args[0], c.Args[1:]))
						} else if c.Name == "server_name" && hostHeader == "" {
							for _, name := range c.Args {
								if name != "" && name != "_" && !strings.HasPrefix(name, "~") && !strings.HasPrefix(name, "*") {
									hostHeader = name
									break
								}
							}
						}
					}
					if len(listens) == 0 {
						listens = append(listens, Listen{Address: "*", Port: intPtr(80)})
					}
					for _, l := range listens {
						if l.Address == "unix" {
							continue
						}
						port := 80
						if l.Port != nil {
							port = *l.Port
						}
						sp := stubPath
						if sp == "" {
							sp = "/"
						}
						addTarget(l.Address, port, sp, l.SSL, hostHeader)
					}
				}
				continue
			}
			if child.IsBlock {
				visit(child)
			}
		}
	}

	for _, fileInfo := range readConfigFiles(true) {
		tree := parseConfig(fileInfo.Content)
		visit(tree)
	}
	return targets
}

func parseStubUrl(raw string) *stubTarget {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return nil
	}
	ssl := strings.EqualFold(u.Scheme, "https")
	if !ssl && !strings.EqualFold(u.Scheme, "http") {
		return nil
	}
	port := 80
	if ssl {
		port = 443
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil
		}
		port = n
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	return &stubTarget{
		host:       u.Hostname(),
		port:       port,
		path:       path,
		ssl:        ssl,
		hostHeader: "",
	}
}

func formatTarget(t stubTarget) string {
	scheme := "http"
	if t.ssl {
		scheme = "https"
	}
	host := t.host
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return scheme + "://" + host + ":" + itoa(int64(t.port)) + t.path
}

var stubModuleRe = regexp.MustCompile(`configure arguments:([^\r\n\x00]*)`)
var stubModuleFlagRe = regexp.MustCompile(`(?:^|\s)--with-http_stub_status_module(?:\s|$)`)

func detectStubModuleFromText(text string) *bool {
	m := stubModuleRe.FindStringSubmatch(text)
	if m == nil {
		return nil
	}
	v := stubModuleFlagRe.MatchString(m[1])
	return &v
}

var (
	stubModuleOnce sync.Once
	stubModuleVal  *bool
)

func hasStubModule() *bool {
	stubModuleOnce.Do(func() {
		stdout, stderr, err := runNginx("-V")
		if err == nil {
			stubModuleVal = detectStubModuleFromText(stderr + "\n" + stdout)
			return
		}
		data, rerr := os.ReadFile(cfg.Nginx)
		if rerr != nil {
			stubModuleVal = nil
			return
		}
		stubModuleVal = detectStubModuleFromText(string(data))
	})
	return stubModuleVal
}

type httpGetResult struct {
	ok         bool
	statusCode int
	body       string
	errMsg     string
}

func stubHTTPGet(target stubTarget, timeout time.Duration) httpGetResult {
	scheme := "http"
	if target.ssl {
		scheme = "https"
	}
	fullURL := scheme + "://" + net.JoinHostPort(target.host, itoa(int64(target.port))) + target.path
	client := &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequest("GET", fullURL, nil)
	if err != nil {
		return httpGetResult{ok: false, errMsg: err.Error()}
	}
	if target.hostHeader != "" {
		hostHeader := target.hostHeader
		if target.port != 80 && target.port != 443 {
			hostHeader += ":" + itoa(int64(target.port))
		}
		req.Host = hostHeader
	}
	resp, err := client.Do(req)
	if err != nil {
		if os.IsTimeout(err) || strings.Contains(err.Error(), "timeout") || strings.Contains(err.Error(), "deadline exceeded") {
			return httpGetResult{ok: false, errMsg: "请求超时"}
		}
		lowerErr := strings.ToLower(err.Error())
		if errors.Is(err, syscall.ECONNREFUSED) || strings.Contains(lowerErr, "actively refused") || strings.Contains(lowerErr, "connection refused") {
			return httpGetResult{ok: false, errMsg: "connect ECONNREFUSED " + net.JoinHostPort(target.host, itoa(int64(target.port)))}
		}
		return httpGetResult{ok: false, errMsg: err.Error()}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return httpGetResult{ok: false, statusCode: resp.StatusCode, errMsg: err.Error()}
	}
	return httpGetResult{ok: resp.StatusCode == 200, statusCode: resp.StatusCode, body: string(body)}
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

var stubStatusRe = regexp.MustCompile(`(?is)Active connections:\s*(\d+)[\s\S]*?server accepts handled requests\s*([\d\s]+)[\s\S]*?Reading:\s*(\d+)\s*Writing:\s*(\d+)\s*Waiting:\s*(\d+)`)

func parseStubStatus(text string) *StubStatus {
	m := stubStatusRe.FindStringSubmatch(text)
	if m == nil {
		return nil
	}
	fields := strings.Fields(m[2])
	if len(fields) < 3 {
		return nil
	}
	nums := make([]int, 3)
	for i := 0; i < 3; i++ {
		n, err := strconv.Atoi(fields[i])
		if err != nil {
			return nil
		}
		nums[i] = n
	}
	active, _ := strconv.Atoi(m[1])
	reading, _ := strconv.Atoi(m[3])
	writing, _ := strconv.Atoi(m[4])
	waiting, _ := strconv.Atoi(m[5])
	return &StubStatus{
		Active:   active,
		Accepts:  nums[0],
		Handled:  nums[1],
		Requests: nums[2],
		Reading:  reading,
		Writing:  writing,
		Waiting:  waiting,
	}
}

// readStubStatus 返回 { stub, reason, detail }；reason 用于前端区分失败原因
func readStubStatus() (*StubStatus, string, string) {
	customEnv := os.Getenv("NGINX_STUB_URL")
	var targets []stubTarget
	if customEnv != "" {
		if custom := parseStubUrl(customEnv); custom != nil {
			targets = []stubTarget{*custom}
		} else {
			targets = []stubTarget{}
		}
	} else {
		targets = stubTargetsFromConfig()
	}

	if len(targets) == 0 {
		moduleAvailable := hasStubModule()
		if customEnv == "" && moduleAvailable != nil && !*moduleAvailable {
			return nil, "module-missing", "内置 Nginx 未使用 --with-http_stub_status_module 编译"
		}
		detail := ""
		if customEnv != "" {
			detail = "NGINX_STUB_URL 格式无效"
		}
		return nil, "not-configured", detail
	}

	failures := make([]string, 0)
	for _, t := range targets {
		result := stubHTTPGet(t, 1500*time.Millisecond)
		label := formatTarget(t)
		if result.ok {
			if parsed := parseStubStatus(result.body); parsed != nil {
				return parsed, "ok", ""
			}
			failures = append(failures, label+" 返回内容无法解析")
		} else if result.statusCode != 0 {
			failures = append(failures, label+" 返回 HTTP "+itoa(int64(result.statusCode)))
		} else {
			msg := result.errMsg
			if msg == "" {
				msg = "无法连接"
			}
			failures = append(failures, label+"："+msg)
		}
	}

	moduleOk := hasStubModule()
	if customEnv == "" && moduleOk != nil && !*moduleOk {
		return nil, "module-missing", "内置 Nginx 未使用 --with-http_stub_status_module 编译"
	}
	shown := failures
	if len(shown) > 3 {
		shown = shown[:3]
	}
	return nil, "unreachable", strings.Join(shown, "；")
}

type WorkerInfo struct {
	Workers int     `json:"workers"`
	CPU     float64 `json:"cpu"`
	Memory  int     `json:"memory"`
}

// readWorkers worker 进程数量 / CPU / 常驻内存（Linux 通过 ps 采集）
func readWorkers() *WorkerInfo {
	if uiIsWin {
		return nil
	}
	stdout, _, err, _ := execWithTimeout("ps", []string{"-eo", "pcpu=,rss=,args="}, 4*time.Second)
	if err != nil {
		return nil
	}
	workers := 0
	cpu := 0.0
	rss := 0
	for _, line := range strings.Split(stdout, "\n") {
		if !strings.Contains(line, "nginx: worker process") {
			continue
		}
		parts := strings.Fields(strings.TrimSpace(line))
		if len(parts) == 0 {
			continue
		}
		if c, err := strconv.ParseFloat(parts[0], 64); err == nil {
			cpu += c
		}
		if len(parts) > 1 {
			if kb, err := strconv.Atoi(parts[1]); err == nil {
				rss += kb
			}
		}
		workers++
	}
	return &WorkerInfo{
		Workers: workers,
		CPU:     math.Round(cpu*10) / 10,
		Memory:  int(math.Round(float64(rss) / 1024)),
	}
}

type LoadResult struct {
	Stub       *StubStatus `json:"stub"`
	Process    *WorkerInfo `json:"process"`
	StubReason string      `json:"stubReason"`
	StubDetail string      `json:"stubDetail"`
}

func nginxLoad() LoadResult {
	var stub *StubStatus
	var reason, detail string
	var workers *WorkerInfo
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		stub, reason, detail = readStubStatus()
	}()
	go func() {
		defer wg.Done()
		workers = readWorkers()
	}()
	wg.Wait()
	return LoadResult{Stub: stub, Process: workers, StubReason: reason, StubDetail: detail}
}

/* ------------------------------ 性能参数 ------------------------------ */

type perfDefault struct {
	Key     string
	Default string
}

var perfDefaults = []perfDefault{
	{"worker_processes", "1"},
	{"worker_connections", "512"},
	{"keepalive_timeout", "75"},
	{"gzip", "off"},
	{"gzip_min_length", "20"},
	{"gzip_comp_level", "1"},
	{"client_max_body_size", "1m"},
	{"server_names_hash_bucket_size", "32"},
	{"client_header_buffer_size", "1k"},
	{"client_body_buffer_size", "8k"},
}

var wsRunRe = regexp.MustCompile(`\s+`)

func findDirective(text, key string) string {
	re := regexp.MustCompile(`(?m)^[ \t]*` + regexp.QuoteMeta(key) + `[ \t]+([^;{]+)`)
	m := re.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	return trimJS(wsRunRe.ReplaceAllString(m[1], " "))
}

func readMainConfigText() string {
	data, err := os.ReadFile(cfg.NginxC)
	if err != nil {
		return ""
	}
	return string(data)
}

type PerfItem struct {
	Key       string `json:"key"`
	Value     string `json:"value"`
	IsDefault bool   `json:"isDefault"`
}

type PerfResponse struct {
	Items []PerfItem `json:"items"`
}

func performance() PerfResponse {
	text := readMainConfigText()
	items := make([]PerfItem, 0, len(perfDefaults))
	for _, d := range perfDefaults {
		value := findDirective(text, d.Key)
		if value == "" {
			items = append(items, PerfItem{Key: d.Key, Value: d.Default, IsDefault: true})
		} else {
			items = append(items, PerfItem{Key: d.Key, Value: value, IsDefault: false})
		}
	}
	return PerfResponse{Items: items}
}

type perfRule struct {
	context string
	re      *regexp.Regexp
}

var perfRules = map[string]perfRule{
	"worker_processes":              {context: "main", re: regexp.MustCompile(`(?i)^(auto|[1-9][0-9]{0,2})$`)},
	"worker_connections":            {context: "events", re: regexp.MustCompile(`^[1-9][0-9]{0,6}$`)},
	"keepalive_timeout":             {context: "http", re: regexp.MustCompile(`^[1-9][0-9]{0,5}(?:[ \t]+[1-9][0-9]{0,5})?$`)},
	"gzip":                          {context: "http", re: regexp.MustCompile(`(?i)^(on|off)$`)},
	"gzip_min_length":               {context: "http", re: regexp.MustCompile(`^[0-9]+[kKmM]?$`)},
	"gzip_comp_level":               {context: "http", re: regexp.MustCompile(`^[1-9]$`)},
	"client_max_body_size":          {context: "http", re: regexp.MustCompile(`^[0-9]+[kKmMgG]?$`)},
	"server_names_hash_bucket_size": {context: "http", re: regexp.MustCompile(`^[1-9][0-9]{0,5}$`)},
	"client_header_buffer_size":     {context: "http", re: regexp.MustCompile(`^[0-9]+[kKmM]?$`)},
	"client_body_buffer_size":       {context: "http", re: regexp.MustCompile(`^[0-9]+[kKmM]?$`)},
}

type topBlock struct {
	name  string
	start int
	open  int
}

func isWordChar(ch byte) bool {
	return (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '_'
}

// scanTopBlocks 扫描顶层块（跳过注释与引号内容），返回 { name, start, open }
func scanTopBlocks(text string) []topBlock {
	blocks := make([]topBlock, 0)
	depth := 0
	word := ""
	wordStart := -1
	inComment := false
	var quote byte
	i := 0

	for i < len(text) {
		ch := text[i]

		if inComment {
			if ch == '\n' {
				inComment = false
			}
			i++
			continue
		}
		if quote != 0 {
			if ch == '\\' {
				i += 2
				continue
			}
			if ch == quote {
				quote = 0
			}
			i++
			continue
		}
		if ch == '#' {
			inComment = true
			i++
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			i++
			continue
		}

		if depth == 0 {
			if isWordChar(ch) {
				if word == "" {
					wordStart = i
				}
				word += string(ch)
				i++
				continue
			}
			if ch == '{' {
				if word != "" {
					blocks = append(blocks, topBlock{name: word, start: wordStart, open: i})
				}
				depth++
				word = ""
				i++
				continue
			}
			if ch == '}' {
				if depth > 0 {
					depth--
				}
				word = ""
				i++
				continue
			}
			if ch == ';' {
				word = ""
				i++
				continue
			}
			if !isJSSpace(ch) {
				word = ""
			}
			i++
			continue
		}

		if ch == '{' {
			depth++
		} else if ch == '}' {
			depth--
		}
		i++
	}
	return blocks
}

func replaceDirective(text, key, value string) (string, bool) {
	re := regexp.MustCompile(`(?m)^([ \t]*` + regexp.QuoteMeta(key) + `[ \t]+)[^;\n]*;`)
	loc := re.FindStringSubmatchIndex(text)
	if loc == nil {
		return text, false
	}
	result := text[:loc[0]] + text[loc[2]:loc[3]] + value + ";" + text[loc[1]:]
	return result, true
}

func insertDirective(text, context, key, value string) (string, bool) {
	blocks := scanTopBlocks(text)
	line := key + " " + value + ";"

	if context == "main" {
		for _, b := range blocks {
			if b.name == "events" || b.name == "http" || b.name == "stream" {
				return text[:b.start] + line + "\n\n" + text[b.start:], true
			}
		}
		return line + "\n\n" + text, true
	}

	for _, b := range blocks {
		if b.name == context {
			open := b.open
			return text[:open+1] + "\n    " + line + text[open+1:], true
		}
	}
	return "", false
}

func updatePerformance(rawValues json.RawMessage) (PerfResponse, error) {
	if rawValues == nil || rawIsNull(rawValues) || !rawIsObject(rawValues) || rawIsArray(rawValues) {
		return PerfResponse{}, fail("请求体缺少 values 对象", 400)
	}
	keys, vals, ok := orderedObjectKeys(rawValues)
	if !ok {
		return PerfResponse{}, fail("请求体缺少 values 对象", 400)
	}
	if len(keys) == 0 {
		return PerfResponse{}, fail("没有需要修改的参数", 400)
	}

	text := readMainConfigText()
	if text == "" {
		return PerfResponse{}, fail("无法读取主配置："+cfg.NginxC, 500)
	}
	original := text

	for _, key := range keys {
		rule, exists := perfRules[key]
		if !exists {
			return PerfResponse{}, fail("不支持的参数："+key, 400)
		}
		value := rawToTrimmedString(vals[key])
		if !rule.re.MatchString(value) {
			return PerfResponse{}, fail(key+" 取值不合法："+value, 400)
		}
	}

	for _, key := range keys {
		value := rawToTrimmedString(vals[key])
		next, replaced := replaceDirective(text, key, value)
		text = next
		if !replaced {
			inserted, insertedOK := insertDirective(text, perfRules[key].context, key, value)
			if !insertedOK {
				return PerfResponse{}, fail("未找到 "+perfRules[key].context+" 配置块，无法写入 "+key, 400)
			}
			text = inserted
		}
	}

	if okBasic, message := basicCheck(text); !okBasic {
		return PerfResponse{}, fail("配置语法错误："+message, 422)
	}

	if err := os.WriteFile(cfg.NginxC, []byte(text), 0o644); err != nil {
		return PerfResponse{}, err
	}
	recordHistoryWriteSafe("main", filepath.Base(cfg.NginxC), &original, &text, "performance")
	return performance(), nil
}

/* ------------------------------ 对外方法 ------------------------------ */

type NginxStatus struct {
	Running bool    `json:"running"`
	Pid     *int    `json:"pid"`
	Version *string `json:"version"`
}

func nginxStatus() NginxStatus {
	version := getVersion()
	pid, found, err := readPid()
	if err != nil || !found {
		return NginxStatus{Running: false, Pid: nil, Version: version}
	}
	if !processAlive(pid) {
		return NginxStatus{Running: false, Pid: nil, Version: version}
	}
	p := pid
	return NginxStatus{Running: true, Pid: &p, Version: version}
}

func pollUntil(check func() bool, timeout, interval time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if check() {
			return true
		}
		time.Sleep(interval)
	}
	return check()
}

func nginxStart() (map[string]interface{}, error) {
	current := nginxStatus()
	if current.Running {
		pidStr := "null"
		if current.Pid != nil {
			pidStr = itoa(int64(*current.Pid))
		}
		return nil, fail("Nginx 已在运行（PID "+pidStr+"）", 409)
	}
	if !pathExists(cfg.Nginx) {
		return nil, fail("找不到 nginx 可执行文件："+cfg.Nginx, 500)
	}
	if !pathExists(cfg.NginxC) {
		return nil, fail("找不到主配置文件："+cfg.NginxC, 500)
	}

	// 运行目录与日志目录是 pid 文件的前提
	_ = os.MkdirAll(cfg.NginxP, 0o755)
	_ = os.MkdirAll(filepath.Join(cfg.NginxP, "logs"), 0o755)

	if _, _, err := runNginx("-p", prefixArg(cfg.NginxP), "-c", cfg.NginxC); err != nil {
		return nil, err
	}

	started := pollUntil(func() bool { return nginxStatus().Running }, 3*time.Second, 100*time.Millisecond)
	if !started {
		return nil, fail("启动命令已执行，但未检测到 Nginx 进程，请检查 logs/error.log", 500)
	}
	after := nginxStatus()
	return map[string]interface{}{"ok": true, "pid": after.Pid}, nil
}

func nginxStop() (map[string]interface{}, error) {
	current := nginxStatus()
	if !current.Running {
		return nil, fail("Nginx 未运行", 409)
	}

	// 强制停止（SIGTERM），不等待活跃请求
	if _, _, err := runNginx("-p", prefixArg(cfg.NginxP), "-c", cfg.NginxC, "-s", "stop"); err != nil {
		return nil, err
	}

	stopped := pollUntil(func() bool { return !nginxStatus().Running }, 3*time.Second, 100*time.Millisecond)

	// 仍未退出则直接 SIGKILL
	if !stopped && current.Pid != nil {
		_ = killProcess(*current.Pid, 9)
		stopped = pollUntil(func() bool { return !nginxStatus().Running }, 2*time.Second, 100*time.Millisecond)
	}

	if !stopped {
		pidStr := "null"
		if current.Pid != nil {
			pidStr = itoa(int64(*current.Pid))
		}
		return nil, fail("Nginx 进程无法终止（PID "+pidStr+"），请检查 logs/error.log", 500)
	}

	// 进程已退出，清理可能残留的 pid 文件，避免下次误判为运行中
	for _, f := range pidFiles() {
		_ = os.Remove(f)
	}
	return map[string]interface{}{"ok": true}, nil
}

func nginxReload() (map[string]interface{}, error) {
	current := nginxStatus()
	if !current.Running {
		return nil, fail("Nginx 未运行", 409)
	}
	if _, _, err := runNginx("-p", prefixArg(cfg.NginxP), "-c", cfg.NginxC, "-s", "reload"); err != nil {
		return nil, err
	}
	return map[string]interface{}{"ok": true}, nil
}

func nginxReopenLogs() map[string]interface{} {
	current := nginxStatus()
	if !current.Running {
		return map[string]interface{}{"ok": false, "skipped": true}
	}
	if current.Pid == nil {
		return map[string]interface{}{"ok": false, "skipped": true}
	}
	if err := sendReopen(*current.Pid); err != nil {
		return map[string]interface{}{"ok": false, "message": err.Error()}
	}
	return map[string]interface{}{"ok": true}
}
