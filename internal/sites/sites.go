package sites

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"nginx-panel/internal/config"
)

// 面板保留配置：随包提供、不出现在配置列表中，也不允许通过配置接口读写或删除
var reservedConfigs = map[string]bool{"stub_status.conf": true}

func IsReservedConfig(name string) bool {
	return reservedConfigs[strings.ToLower(name)]
}

func IsConfFile(name string) bool {
	return !strings.HasPrefix(name, ".") && strings.HasSuffix(strings.ToLower(name), ".conf")
}

type token struct {
	typ   byte // 'w' word, '{', '}', ';'
	value string
	line  int
}

// Node 表示一条指令（Children == nil）或一个配置块（Children != nil）。
type Node struct {
	Name     string
	Args     []string
	Line     int
	Children []*Node
}

func tokenize(text string) []token {
	var out []token
	line := 1
	i := 0
	n := len(text)
	for i < n {
		ch := text[i]
		if ch == '\n' {
			line++
			i++
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\v' || ch == '\f' {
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
			out = append(out, token{typ: ch, value: string(ch), line: line})
			i++
			continue
		}
		if ch == '"' || ch == '\'' {
			quote := ch
			startLine := line
			var b strings.Builder
			i++
			for i < n && text[i] != quote {
				if text[i] == '\\' && i+1 < n {
					b.WriteByte(text[i+1])
					i += 2
					continue
				}
				if text[i] == '\n' {
					line++
				}
				b.WriteByte(text[i])
				i++
			}
			if i < n {
				i++
			}
			out = append(out, token{typ: 'w', value: b.String(), line: startLine})
			continue
		}
		start := i
		for i < n {
			c := text[i]
			if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\v' || c == '\f' || c == '{' || c == '}' || c == ';' || c == '#' {
				break
			}
			i++
		}
		out = append(out, token{typ: 'w', value: text[start:i], line: line})
	}
	return out
}

// ParseConfig 把 nginx 配置文本解析成指令/块树。
func ParseConfig(text string) *Node {
	toks := tokenize(text)
	root := &Node{Children: []*Node{}}
	stack := []*Node{root}
	i := 0
	for i < len(toks) {
		var words []string
		startLine := toks[i].line
		for i < len(toks) {
			t := toks[i]
			i++
			if t.typ == ';' {
				if len(words) > 0 {
					parent := stack[len(stack)-1]
					parent.Children = append(parent.Children, &Node{Name: words[0], Args: words[1:], Line: startLine})
				}
				break
			}
			if t.typ == '{' {
				node := &Node{Name: "", Args: nil, Line: startLine, Children: []*Node{}}
				if len(words) > 0 {
					node.Name = words[0]
					node.Args = words[1:]
				}
				parent := stack[len(stack)-1]
				parent.Children = append(parent.Children, node)
				stack = append(stack, node)
				break
			}
			if t.typ == '}' {
				if len(words) > 0 {
					parent := stack[len(stack)-1]
					parent.Children = append(parent.Children, &Node{Name: words[0], Args: words[1:], Line: startLine})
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

// Walk 遍历配置树的所有子节点。
func Walk(node *Node, fn func(*Node)) {
	for _, child := range node.Children {
		fn(child)
		if child.Children != nil {
			Walk(child, fn)
		}
	}
}

type FileInfo struct {
	File    string
	Kind    string // main | file
	Content string
}

const maxConfigFiles = 200

func hasGlob(pattern string) bool {
	return strings.ContainsAny(pattern, "*?")
}

func globSegmentRegExp(part string) *regexp.Regexp {
	var b strings.Builder
	b.WriteByte('^')
	for _, ch := range part {
		switch ch {
		case '*':
			b.WriteString(`[^\\/]*`)
		case '?':
			b.WriteString(`[^\\/]`)
		default:
			b.WriteString(regexp.QuoteMeta(string(ch)))
		}
	}
	b.WriteByte('$')
	return regexp.MustCompile(b.String())
}

// expandGlob 展开含 * / ? 的路径模式，只返回存在的文件。
func expandGlob(pattern string) []string {
	norm := filepath.Clean(pattern)
	root := volumeName(norm)
	rest := norm[len(root):]
	segments := strings.FieldsFunc(rest, func(r rune) bool { return r == '/' || r == '\\' })
	candidates := []string{root}
	for _, seg := range segments {
		var next []string
		if !hasGlob(seg) {
			for _, c := range candidates {
				joined := filepath.Join(c, seg)
				if _, err := os.Stat(joined); err == nil {
					next = append(next, joined)
				}
			}
		} else {
			re := globSegmentRegExp(seg)
			for _, c := range candidates {
				entries, err := os.ReadDir(c)
				if err != nil {
					continue
				}
				for _, ent := range entries {
					if re.MatchString(ent.Name()) {
						next = append(next, filepath.Join(c, ent.Name()))
					}
				}
			}
		}
		candidates = next
		if len(candidates) == 0 {
			break
		}
	}
	var files []string
	for _, f := range candidates {
		if st, err := os.Stat(f); err == nil && !st.IsDir() {
			files = append(files, f)
		}
	}
	sort.Strings(files)
	return files
}

func volumeName(p string) string {
	vol := filepath.VolumeName(p)
	if vol != "" {
		return vol
	}
	if strings.HasPrefix(p, "/") {
		return "/"
	}
	return ""
}

// ReadConfigFiles 收集主配置、conf.d 下配置，可选递归展开 include。
func ReadConfigFiles(cfg *config.Config, followIncludes bool) []FileInfo {
	var out []FileInfo
	seen := make(map[string]bool)
	includeBase := filepath.Dir(cfg.NginxC)

	var scanIncludes func(content string)
	var addFile func(abs, displayName, kind string)

	addFile = func(abs, displayName, kind string) {
		clean := filepath.Clean(abs)
		if seen[clean] {
			return
		}
		seen[clean] = true
		if len(out) >= maxConfigFiles {
			return
		}
		data, err := os.ReadFile(clean)
		if err != nil {
			return
		}
		if displayName == "" {
			displayName = filepath.Base(clean)
		}
		if kind == "" {
			kind = "file"
		}
		out = append(out, FileInfo{File: displayName, Kind: kind, Content: string(data)})
		if followIncludes {
			scanIncludes(string(data))
		}
	}

	scanIncludes = func(content string) {
		tree := ParseConfig(content)
		Walk(tree, func(node *Node) {
			if node.Children != nil || node.Name != "include" || len(node.Args) == 0 {
				return
			}
			raw := strings.TrimSpace(node.Args[0])
			if raw == "" || strings.Contains(raw, "$") {
				return
			}
			full := raw
			if !filepath.IsAbs(full) {
				full = filepath.Join(includeBase, raw)
			}
			var files []string
			if hasGlob(full) {
				files = expandGlob(full)
			} else if _, err := os.Stat(full); err == nil {
				files = []string{full}
			}
			for _, f := range files {
				addFile(f, filepath.Base(f), "file")
			}
		})
	}

	addFile(cfg.NginxC, filepath.Base(cfg.NginxC), "main")
	if entries, err := os.ReadDir(cfg.NginxD); err == nil {
		var names []string
		for _, e := range entries {
			if IsConfFile(e.Name()) {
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

type Listen struct {
	Raw     string `json:"raw"`
	Address string `json:"address"`
	Port    *int   `json:"port"`
	SSL     bool   `json:"ssl"`
	Label   string `json:"label"`
	Default bool   `json:"isDefault,omitempty"`
}

func intPtr(v int) *int { return &v }

// ParseListen 解析 listen 指令参数。
func ParseListen(raw string, extra []string) Listen {
	ssl := false
	for _, a := range extra {
		if strings.EqualFold(a, "ssl") {
			ssl = true
		}
	}
	if strings.HasPrefix(strings.ToLower(raw), "unix:") {
		return Listen{Raw: raw, Address: "unix", Port: nil, SSL: ssl, Label: raw}
	}
	var port *int
	host := raw
	idx := strings.LastIndex(raw, ":")
	if idx >= 0 && isDigits(raw[idx+1:]) {
		v := atoi(raw[idx+1:])
		port = &v
		if idx == 0 {
			host = "*"
		} else {
			host = raw[:idx]
		}
	} else if isDigits(raw) {
		v := atoi(raw)
		port = &v
		host = "*"
	} else {
		port = intPtr(80)
		host = raw
	}
	label := raw
	if ssl {
		label += " ssl"
	}
	return Listen{Raw: raw, Address: host, Port: port, SSL: ssl, Label: label}
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func atoi(s string) int {
	v := 0
	for i := 0; i < len(s); i++ {
		v = v*10 + int(s[i]-'0')
	}
	return v
}

type Site struct {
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

type ConflictSite struct {
	File string `json:"file"`
	Kind string `json:"kind"`
	Line int    `json:"line"`
}

type Conflict struct {
	Port       int            `json:"port"`
	ServerName string         `json:"serverName"`
	Files      []string       `json:"files"`
	Sites      []ConflictSite `json:"sites"`
}

type Overview struct {
	Sites     []Site     `json:"sites"`
	Conflicts []Conflict `json:"conflicts"`
}

func extractSite(server *Node, fileInfo FileInfo) Site {
	var listens []Listen
	var serverNames []string
	root := ""
	sslCert := ""
	for _, child := range server.Children {
		if child.Children != nil || len(child.Args) == 0 {
			continue
		}
		switch child.Name {
		case "listen":
			listens = append(listens, ParseListen(child.Args[0], child.Args[1:]))
		case "server_name":
			for _, n := range child.Args {
				if !contains(serverNames, n) {
					serverNames = append(serverNames, n)
				}
			}
		case "root":
			if root == "" {
				root = child.Args[0]
			}
		case "ssl_certificate":
			if sslCert == "" {
				sslCert = child.Args[0]
			}
		}
	}
	if len(listens) == 0 {
		listens = append(listens, Listen{Raw: "80", Address: "*", Port: intPtr(80), SSL: false, Label: "80（默认）", Default: true})
	}
	if len(serverNames) == 0 {
		serverNames = append(serverNames, "_")
	}
	var proxyPasses []string
	Walk(server, func(n *Node) {
		if n.Name == "proxy_pass" && n.Children == nil && len(n.Args) > 0 {
			proxyPasses = append(proxyPasses, strings.Join(n.Args, " "))
		}
	})
	ssl := sslCert != ""
	for _, l := range listens {
		if l.SSL {
			ssl = true
		}
	}
	return Site{
		ID:          fileInfo.File + ":" + itoa(server.Line),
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

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func contains(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

// GetOverview 分析所有 server 块及端口/域名冲突。
func GetOverview(cfg *config.Config) Overview {
	sites := []Site{}
	for _, fi := range ReadConfigFiles(cfg, false) {
		if IsReservedConfig(fi.File) {
			continue
		}
		tree := ParseConfig(fi.Content)
		Walk(tree, func(n *Node) {
			if n.Name == "server" && n.Children != nil {
				sites = append(sites, extractSite(n, fi))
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
		return sites[i].ServerNames[0] < sites[j].ServerNames[0]
	})

	type key struct {
		port int
		name string
	}
	groups := make(map[key][]ConflictSite)
	var order []key
	for _, s := range sites {
		for _, name := range s.ServerNames {
			for _, l := range s.Listens {
				if l.Port == nil {
					continue
				}
				k := key{port: *l.Port, name: strings.ToLower(name)}
				if _, ok := groups[k]; !ok {
					order = append(order, k)
				}
				groups[k] = append(groups[k], ConflictSite{File: s.File, Kind: s.Kind, Line: s.Line})
			}
		}
	}
	conflicts := []Conflict{}
	for _, k := range order {
		uniq := make(map[string]ConflictSite)
		for _, s := range groups[k] {
			uniq[s.File+":"+itoa(s.Line)] = s
		}
		if len(uniq) <= 1 {
			continue
		}
		var keys []string
		for kk := range uniq {
			keys = append(keys, kk)
		}
		sort.Strings(keys)
		var distinct []ConflictSite
		var files []string
		for _, kk := range keys {
			s := uniq[kk]
			distinct = append(distinct, s)
			files = append(files, s.File)
		}
		conflicts = append(conflicts, Conflict{
			Port:       k.port,
			ServerName: k.name,
			Files:      files,
			Sites:      distinct,
		})
	}
	return Overview{Sites: sites, Conflicts: conflicts}
}

type LogSource struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	File  string `json:"file"`
	Kind  string `json:"kind"`
}

func toPosixRelative(base, file string) string {
	rel, err := filepath.Rel(base, file)
	if err != nil || rel == "" || strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(file)
	}
	return filepath.ToSlash(rel)
}

var varPattern = regexp.MustCompile(`\$\{[^}]+\}|\$[A-Za-z0-9_]+`)

func resolveLogPath(cfg *config.Config, raw string) []string {
	pattern := varPattern.ReplaceAllString(strings.TrimSpace(raw), "*")
	full := pattern
	if !filepath.IsAbs(full) {
		full = filepath.Join(cfg.NginxHome, full)
	}
	if hasGlob(full) {
		return expandGlob(full)
	}
	return []string{filepath.Clean(full)}
}

// GetLogSources 返回全局日志与配置中出现的站点级日志。
func GetLogSources(cfg *config.Config) []LogSource {
	sources := []LogSource{
		{Key: "error", Label: "Nginx 错误日志", File: cfg.LogError, Kind: "default"},
		{Key: "access", Label: "Nginx 访问日志", File: cfg.LogAccess, Kind: "default"},
	}
	seen := map[string]bool{
		filepath.Clean(cfg.LogError):  true,
		filepath.Clean(cfg.LogAccess): true,
	}
	for _, fi := range ReadConfigFiles(cfg, true) {
		tree := ParseConfig(fi.Content)
		Walk(tree, func(n *Node) {
			if n.Children != nil || len(n.Args) == 0 {
				return
			}
			if n.Name != "access_log" && n.Name != "error_log" {
				return
			}
			raw := n.Args[0]
			if raw == "off" || strings.HasPrefix(strings.ToLower(raw), "syslog:") {
				return
			}
			if raw == "stderr" || raw == "/dev/stderr" || raw == "/dev/stdout" || raw == "/dev/null" {
				return
			}
			kind := "access"
			kindLabel := "访问日志"
			if n.Name == "error_log" {
				kind = "error"
				kindLabel = "错误日志"
			}
			for _, resolved := range resolveLogPath(cfg, raw) {
				abs := filepath.Clean(resolved)
				if seen[abs] {
					continue
				}
				seen[abs] = true
				rel := toPosixRelative(cfg.NginxHome, abs)
				sources = append(sources, LogSource{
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
