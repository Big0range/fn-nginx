package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Nginx 配置解析：站点 / 端口总览与日志文件发现（与 Node 版 utils/sites.js 一致）
// 只做轻量词法扫描，不追求完整 nginx 语义，覆盖常用指令即可。

var reservedConfigs = []string{"stub_status.conf"}

func isReservedConfig(name string) bool {
	lower := strings.ToLower(name)
	for _, r := range reservedConfigs {
		if lower == r {
			return true
		}
	}
	return false
}

/* ------------------------------ 配置扫描 ------------------------------ */

type cfgToken struct {
	typ   byte // 'w' word, '{', '}', ';'
	value string
	line  int
}

func isJSSpace(ch byte) bool {
	return ch == ' ' || ch == '\t' || ch == '\n' || ch == '\v' || ch == '\f' || ch == '\r'
}

func tokenize(text string) []cfgToken {
	tokens := make([]cfgToken, 0)
	i := 0
	line := 1
	n := len(text)

	for i < n {
		ch := text[i]

		if ch == '\n' {
			line++
			i++
			continue
		}
		if isJSSpace(ch) {
			i++
			continue
		}
		if ch == '#' {
			for i < n && text[i] != '\n' {
				i++
			}
			continue
		}
		if ch == '{' || ch == '}' || ch == ';' {
			tokens = append(tokens, cfgToken{typ: ch, value: string(ch), line: line})
			i++
			continue
		}
		if ch == '"' || ch == '\'' {
			quote := ch
			startLine := line
			var sb strings.Builder
			i++
			for i < n && text[i] != quote {
				if text[i] == '\\' && i+1 < n {
					sb.WriteByte(text[i+1])
					i += 2
					continue
				}
				if text[i] == '\n' {
					line++
				}
				sb.WriteByte(text[i])
				i++
			}
			if i < n {
				i++ // 跳过闭合引号
			}
			tokens = append(tokens, cfgToken{typ: 'w', value: sb.String(), line: startLine})
			continue
		}

		start := i
		for i < n && !isWordBoundary(text[i]) {
			i++
		}
		tokens = append(tokens, cfgToken{typ: 'w', value: text[start:i], line: line})
	}
	return tokens
}

func isWordBoundary(ch byte) bool {
	return isJSSpace(ch) || ch == '{' || ch == '}' || ch == ';' || ch == '#'
}

type cfgNode struct {
	Name     string
	Args     []string
	Line     int
	IsBlock  bool
	Children []*cfgNode
}

func parseConfig(text string) *cfgNode {
	tokens := tokenize(text)
	root := &cfgNode{Children: make([]*cfgNode, 0)}
	stack := []*cfgNode{root}
	i := 0

	for i < len(tokens) {
		words := make([]string, 0)
		startLine := tokens[i].line

		for i < len(tokens) {
			t := tokens[i]
			i++
			if t.typ == ';' {
				if len(words) > 0 {
					parent := stack[len(stack)-1]
					parent.Children = append(parent.Children, &cfgNode{
						Name: words[0],
						Args: append([]string{}, words[1:]...),
						Line: startLine,
					})
				}
				break
			}
			if t.typ == '{' {
				name := ""
				if len(words) > 0 {
					name = words[0]
				}
				node := &cfgNode{
					Name:     name,
					Args:     append([]string{}, words[1:]...),
					Line:     startLine,
					IsBlock:  true,
					Children: make([]*cfgNode, 0),
				}
				parent := stack[len(stack)-1]
				parent.Children = append(parent.Children, node)
				stack = append(stack, node)
				break
			}
			if t.typ == '}' {
				if len(words) > 0 {
					parent := stack[len(stack)-1]
					parent.Children = append(parent.Children, &cfgNode{
						Name: words[0],
						Args: append([]string{}, words[1:]...),
						Line: startLine,
					})
				}
				if len(stack) > 1 {
					stack = stack[:len(stack)-1]
				}
				break
			}
			words = append(words, t.value)
		}
	}
	return root
}

func isConfFile(name string) bool {
	return len(name) > 0 && name[0] != '.' && strings.HasSuffix(strings.ToLower(name), ".conf")
}

const maxConfigFiles = 200

func hasGlob(pattern string) bool {
	return strings.ContainsAny(pattern, "*?")
}

func globSegmentRegExp(part string) *regexp.Regexp {
	var sb strings.Builder
	sb.WriteString("^")
	for i := 0; i < len(part); i++ {
		ch := part[i]
		switch {
		case ch == '*':
			sb.WriteString(`[^\\/]*`)
		case ch == '?':
			sb.WriteString(`[^\\/]`)
		case strings.IndexByte(`.*+?^${}()|[]\`, ch) >= 0:
			sb.WriteByte('\\')
			sb.WriteByte(ch)
		default:
			sb.WriteByte(ch)
		}
	}
	sb.WriteString("$")
	re, err := regexp.Compile(sb.String())
	if err != nil {
		return regexp.MustCompile(`$^`)
	}
	return re
}

func isAbsPath(p string) bool {
	if filepath.IsAbs(p) {
		return true
	}
	if len(p) > 0 && (p[0] == '/' || p[0] == '\\') {
		return true
	}
	return false
}

func splitRootPath(p string) (string, string) {
	if vol := filepath.VolumeName(p); vol != "" {
		rest := p[len(vol):]
		if len(rest) > 0 && (rest[0] == '/' || rest[0] == '\\') {
			return vol + string(os.PathSeparator), rest[1:]
		}
		return vol, rest
	}
	if len(p) > 0 && (p[0] == '/' || p[0] == '\\') {
		return string(os.PathSeparator), p[1:]
	}
	return "", p
}

// expandGlob 展开含 * / ? 的路径模式，只返回存在的文件
func expandGlob(pattern string) []string {
	normalized := filepath.Clean(pattern)
	root, rest := splitRootPath(normalized)
	parts := regexp.MustCompile(`[\\/]+`).Split(rest, -1)
	segments := make([]string, 0, len(parts))
	for _, seg := range parts {
		if seg != "" {
			segments = append(segments, seg)
		}
	}
	candidates := []string{root}

	for _, seg := range segments {
		next := make([]string, 0)
		if !hasGlob(seg) {
			for _, cand := range candidates {
				joined := filepath.Join(cand, seg)
				if pathExists(joined) {
					next = append(next, joined)
				}
			}
		} else {
			re := globSegmentRegExp(seg)
			for _, cand := range candidates {
				entries, err := os.ReadDir(cand)
				if err != nil {
					continue
				}
				for _, ent := range entries {
					if re.MatchString(ent.Name()) {
						next = append(next, filepath.Join(cand, ent.Name()))
					}
				}
			}
		}
		candidates = next
		if len(candidates) == 0 {
			break
		}
	}

	files := make([]string, 0)
	for _, file := range candidates {
		if st, err := os.Stat(file); err == nil && st.Mode().IsRegular() {
			files = append(files, file)
		}
	}
	sort.Strings(files)
	return files
}

type configFileInfo struct {
	File    string
	Kind    string
	Content string
}

func readConfigFiles(followIncludes bool) []configFileInfo {
	out := make([]configFileInfo, 0)
	seen := make(map[string]bool)
	includeBase := filepath.Dir(cfg.NginxC)

	var addFile func(absPath, displayName, kind string)
	var scanIncludes func(content string)

	addFile = func(absPath, displayName, kind string) {
		abs := absPath_(absPath)
		if seen[abs] {
			return
		}
		seen[abs] = true
		if len(out) >= maxConfigFiles {
			return
		}
		data, err := os.ReadFile(abs)
		if err != nil {
			return
		}
		if displayName == "" {
			displayName = filepath.Base(abs)
		}
		if kind == "" {
			kind = "file"
		}
		content := string(data)
		out = append(out, configFileInfo{File: displayName, Kind: kind, Content: content})
		if followIncludes {
			scanIncludes(content)
		}
	}

	scanIncludes = func(content string) {
		tree := parseConfig(content)
		walkCfg(tree, func(node *cfgNode) {
			if node.IsBlock || node.Name != "include" {
				return
			}
			if len(node.Args) == 0 {
				return
			}
			raw := trimJS(node.Args[0])
			if raw == "" || strings.Contains(raw, "$") {
				return
			}
			var full string
			if isAbsPath(raw) {
				full = raw
			} else {
				full = filepath.Join(includeBase, raw)
			}
			var files []string
			if hasGlob(full) {
				files = expandGlob(full)
			} else if pathExists(full) {
				files = []string{full}
			}
			for _, f := range files {
				addFile(f, filepath.Base(f), "file")
			}
		})
	}

	addFile(cfg.NginxC, filepath.Base(cfg.NginxC), "main")

	entries, err := os.ReadDir(cfg.NginxD)
	if err == nil {
		names := make([]string, 0)
		for _, e := range entries {
			if isConfFile(e.Name()) {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			addFile(filepath.Join(cfg.NginxD, name), name, "file")
		}
	}
	return out
}

func absPath_(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(p)
}

func walkCfg(node *cfgNode, fn func(*cfgNode)) {
	for _, child := range node.Children {
		fn(child)
		if child.IsBlock {
			walkCfg(child, fn)
		}
	}
}

/* ------------------------------ 站点解析 ------------------------------ */

type Listen struct {
	Raw       string `json:"raw"`
	Address   string `json:"address"`
	Port      *int   `json:"port"`
	SSL       bool   `json:"ssl"`
	Label     string `json:"label"`
	IsDefault bool   `json:"isDefault,omitempty"`
}

var listenPortEndRe = regexp.MustCompile(`:(\d+)$`)
var digitsOnlyRe = regexp.MustCompile(`^\d+$`)
var unixListenRe = regexp.MustCompile(`(?i)^unix:`)

func intPtr(n int) *int { return &n }

func parseListen(arg string, extraArgs []string) Listen {
	raw := arg
	ssl := false
	for _, a := range extraArgs {
		if strings.ToLower(a) == "ssl" {
			ssl = true
			break
		}
	}
	if unixListenRe.MatchString(raw) {
		return Listen{Raw: raw, Address: "unix", Port: nil, SSL: ssl, Label: raw}
	}

	var port int
	host := raw
	loc := listenPortEndRe.FindStringSubmatchIndex(raw)
	if loc != nil {
		port = atoiSafe(raw[loc[2]:loc[3]])
		host = raw[:loc[0]]
		if host == "" {
			host = "*"
		}
	} else if digitsOnlyRe.MatchString(raw) {
		port = atoiSafe(raw)
		host = "*"
	} else {
		port = 80
		host = raw
	}

	label := raw
	if ssl {
		label += " ssl"
	}
	return Listen{Raw: raw, Address: host, Port: intPtr(port), SSL: ssl, Label: label}
}

type SiteInfo struct {
	ID          string   `json:"id"`
	File        string   `json:"file"`
	Kind        string   `json:"kind"`
	Line        int      `json:"line"`
	Listens     []Listen `json:"listens"`
	ServerNames []string `json:"serverNames"`
	Root        string   `json:"root"`
	ProxyPasses []string `json:"proxyPasses"`
	SSL         bool     `json:"ssl"`
}

func extractSite(server *cfgNode, fileInfo configFileInfo) SiteInfo {
	listens := make([]Listen, 0)
	serverNames := make([]string, 0)
	root := ""
	sslCert := ""

	for _, child := range server.Children {
		if child.IsBlock {
			continue
		}
		args := child.Args
		switch child.Name {
		case "listen":
			if len(args) > 0 {
				listens = append(listens, parseListen(args[0], args[1:]))
			}
		case "server_name":
			for _, n := range args {
				found := false
				for _, existing := range serverNames {
					if existing == n {
						found = true
						break
					}
				}
				if !found {
					serverNames = append(serverNames, n)
				}
			}
		case "root":
			if len(args) > 0 && root == "" {
				root = args[0]
			}
		case "ssl_certificate":
			if len(args) > 0 && sslCert == "" {
				sslCert = args[0]
			}
		}
	}

	if len(listens) == 0 {
		listens = append(listens, Listen{
			Raw:       "80",
			Address:   "*",
			Port:      intPtr(80),
			SSL:       false,
			Label:     "80（默认）",
			IsDefault: true,
		})
	}
	if len(serverNames) == 0 {
		serverNames = append(serverNames, "_")
	}

	proxyPasses := make([]string, 0)
	walkCfg(server, func(child *cfgNode) {
		if child.Name == "proxy_pass" && !child.IsBlock && len(child.Args) > 0 {
			proxyPasses = append(proxyPasses, strings.Join(child.Args, " "))
		}
	})

	ssl := sslCert != ""
	if !ssl {
		for _, l := range listens {
			if l.SSL {
				ssl = true
				break
			}
		}
	}

	return SiteInfo{
		ID:          fileInfo.File + ":" + itoa(int64(server.Line)),
		File:        fileInfo.File,
		Kind:        fileInfo.Kind,
		Line:        server.Line,
		Listens:     listens,
		ServerNames: serverNames,
		Root:        root,
		ProxyPasses: proxyPasses,
		SSL:         ssl,
	}
}

type siteRef struct {
	File string `json:"file"`
	Kind string `json:"kind"`
	Line int    `json:"line"`
}

type SiteConflict struct {
	Port       int       `json:"port"`
	ServerName string    `json:"serverName"`
	Sites      []siteRef `json:"sites"`
	Files      []string  `json:"files"`
}

type Overview struct {
	Sites     []SiteInfo     `json:"sites"`
	Conflicts []SiteConflict `json:"conflicts"`
}

func getOverview() Overview {
	sites := make([]SiteInfo, 0)
	files := readConfigFiles(false)

	for _, fileInfo := range files {
		if isReservedConfig(fileInfo.File) {
			continue
		}
		tree := parseConfig(fileInfo.Content)
		walkCfg(tree, func(node *cfgNode) {
			if node.Name == "server" && node.IsBlock {
				sites = append(sites, extractSite(node, fileInfo))
			}
		})
	}

	sort.SliceStable(sites, func(i, j int) bool {
		pa, pb := 0, 0
		if len(sites[i].Listens) > 0 && sites[i].Listens[0].Port != nil {
			pa = *sites[i].Listens[0].Port
		}
		if len(sites[j].Listens) > 0 && sites[j].Listens[0].Port != nil {
			pb = *sites[j].Listens[0].Port
		}
		if pa != pb {
			return pa < pb
		}
		na, nb := "", ""
		if len(sites[i].ServerNames) > 0 {
			na = sites[i].ServerNames[0]
		}
		if len(sites[j].ServerNames) > 0 {
			nb = sites[j].ServerNames[0]
		}
		return cmpLocale(na, nb) < 0
	})

	type conflictAcc struct {
		port       int
		serverName string
		sites      []siteRef
	}
	accMap := make(map[string]*conflictAcc)
	accOrder := make([]string, 0)
	for _, site := range sites {
		for _, name := range site.ServerNames {
			for _, listen := range site.Listens {
				if listen.Port == nil {
					continue
				}
				key := itoa(int64(*listen.Port)) + "|" + strings.ToLower(name)
				acc, ok := accMap[key]
				if !ok {
					acc = &conflictAcc{port: *listen.Port, serverName: name}
					accMap[key] = acc
					accOrder = append(accOrder, key)
				}
				acc.sites = append(acc.sites, siteRef{File: site.File, Kind: site.Kind, Line: site.Line})
			}
		}
	}

	conflicts := make([]SiteConflict, 0)
	for _, key := range accOrder {
		item := accMap[key]
		seen := make(map[string]bool)
		distinct := make([]siteRef, 0)
		for _, s := range item.sites {
			sig := s.File + ":" + itoa(int64(s.Line))
			if seen[sig] {
				continue
			}
			seen[sig] = true
			distinct = append(distinct, s)
		}
		if len(distinct) > 1 {
			filesList := make([]string, 0, len(distinct))
			for _, s := range distinct {
				filesList = append(filesList, s.File)
			}
			conflicts = append(conflicts, SiteConflict{
				Port:       item.port,
				ServerName: item.serverName,
				Sites:      distinct,
				Files:      filesList,
			})
		}
	}

	return Overview{Sites: sites, Conflicts: conflicts}
}

/* ------------------------------ 日志来源发现 ------------------------------ */

type logSource struct {
	Key   string
	Label string
	File  string
	Kind  string
}

func toPosixRelative(file string) string {
	rel, err := filepath.Rel(cfg.NginxP, file)
	if err != nil || rel == "" || strings.HasPrefix(rel, "..") {
		return strings.ReplaceAll(file, "\\", "/")
	}
	return filepath.ToSlash(rel)
}

var logVarRe = regexp.MustCompile(`\$\{[^}]+\}|\$[A-Za-z0-9_]+`)

// resolveLogPath 解析日志路径：含 $变量 时把变量替换为 * 后按通配符匹配实际存在的文件
func resolveLogPath(raw string) []string {
	value := trimJS(raw)
	pattern := logVarRe.ReplaceAllString(value, "*")
	var full string
	if isAbsPath(pattern) {
		full = pattern
	} else {
		full = filepath.Join(cfg.NginxP, pattern)
	}
	if hasGlob(full) {
		return expandGlob(full)
	}
	return []string{filepath.Clean(full)}
}

var syslogRe = regexp.MustCompile(`(?i)^syslog:`)

func getLogSources() []logSource {
	sources := []logSource{
		{Key: "error", Label: "Nginx 错误日志", File: cfg.LogError, Kind: "default"},
		{Key: "access", Label: "Nginx 访问日志", File: cfg.LogAccess, Kind: "default"},
	}
	seen := map[string]bool{
		absPath_(sources[0].File): true,
		absPath_(sources[1].File): true,
	}

	for _, fileInfo := range readConfigFiles(true) {
		tree := parseConfig(fileInfo.Content)
		walkCfg(tree, func(node *cfgNode) {
			if node.IsBlock {
				return
			}
			name := node.Name
			if name != "access_log" && name != "error_log" {
				return
			}
			if len(node.Args) == 0 {
				return
			}
			raw := node.Args[0]
			if raw == "" || raw == "off" || syslogRe.MatchString(raw) {
				return
			}
			if raw == "stderr" || raw == "/dev/stderr" || raw == "/dev/stdout" || raw == "/dev/null" {
				return
			}

			kind := "error"
			if name == "access_log" {
				kind = "access"
			}
			kindLabel := "错误日志"
			if kind == "access" {
				kindLabel = "访问日志"
			}
			for _, resolved := range resolveLogPath(raw) {
				abs := absPath_(resolved)
				if seen[abs] {
					continue
				}
				seen[abs] = true
				rel := toPosixRelative(abs)
				sources = append(sources, logSource{
					Key:   kind + ":" + rel,
					Label: rel + " · " + kindLabel,
					File:  abs,
					Kind:  kind,
				})
			}
		})
	}

	return sources
}
