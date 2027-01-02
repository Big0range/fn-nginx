package main

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const maxLogBrowseEntries = 2000

type logBrowseEntry struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	IsDir      bool   `json:"isDir"`
	Selectable bool   `json:"selectable"`
	Size       int64  `json:"size"`
	MTime      string `json:"mtime"`
}

type logBrowseShortcut struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

// isLogFileName 与 resolveCustomPath 的校验保持一致：以 .log 结尾或文件名包含 log
func isLogFileName(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".log") || strings.Contains(lower, "log")
}

func logBrowseDefaultDir() string {
	for _, dir := range []string{filepath.Dir(cfg.LogError), cfg.NginxP, cfg.BaseDir} {
		if isDir(dir) {
			return absPath_(dir)
		}
	}
	return absPath_(".")
}

func logBrowseShortcuts() []logBrowseShortcut {
	seen := map[string]bool{}
	out := make([]logBrowseShortcut, 0, 8)
	add := func(label, dir string) {
		if dir == "" {
			return
		}
		abs := absPath_(dir)
		if seen[abs] || !isDir(abs) {
			return
		}
		seen[abs] = true
		out = append(out, logBrowseShortcut{Label: label, Path: abs})
	}
	add("Nginx 运行目录", cfg.NginxP)
	add("Nginx 日志目录", filepath.Dir(cfg.LogError))
	for _, src := range getLogSources() {
		if src.Kind == "default" {
			continue
		}
		dir := filepath.Dir(src.File)
		add(dir, dir)
	}
	add("/var/log/nginx", "/var/log/nginx")
	add("/var/log", "/var/log")
	return out
}

// handleLogBrowse 浏览服务器上的目录，只列出子目录与日志文件，供选择自定义日志路径。
// query: path=目录或日志文件的绝对/相对（相对 Nginx 运行目录）路径；留空时默认打开日志目录。
func handleLogBrowse(w http.ResponseWriter, r *http.Request, token string) error {
	raw := trimJS(queryValue(r, "path"))
	if strings.ContainsRune(raw, 0) {
		return fail("非法的目录路径", 400)
	}

	var target string
	switch {
	case raw == "":
		target = logBrowseDefaultDir()
	case isAbsPath(raw):
		target = absPath_(raw)
	default:
		target = absPath_(joinPath(cfg.NginxP, raw))
	}

	st, err := os.Stat(target)
	if err != nil {
		if os.IsNotExist(err) {
			return fail("路径不存在："+target, 404)
		}
		if os.IsPermission(err) {
			return fail("没有权限访问："+target, 403)
		}
		return err
	}

	dir := target
	selected := ""
	if !st.IsDir() {
		if !st.Mode().IsRegular() {
			return fail("目标不是目录或普通文件", 400)
		}
		// 传入完整文件路径时打开所在目录并预选中该文件
		selected = target
		dir = filepath.Dir(target)
	}

	rawEntries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsPermission(err) {
			return fail("没有权限读取目录："+dir, 403)
		}
		return fail("无法读取目录："+err.Error(), 400)
	}

	entries := make([]logBrowseEntry, 0, len(rawEntries))
	for _, de := range rawEntries {
		name := de.Name()
		if name == "" || strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(dir, name)
		info, ierr := os.Stat(full) // 跟随符号链接
		if ierr != nil {
			continue
		}
		isDir := info.IsDir()
		if !isDir && !info.Mode().IsRegular() {
			continue
		}
		if !isDir && !isLogFileName(name) {
			continue
		}
		entry := logBrowseEntry{
			Name:       name,
			Path:       absPath_(full),
			IsDir:      isDir,
			Selectable: !isDir,
		}
		if !isDir {
			entry.Size = info.Size()
			entry.MTime = info.ModTime().Format(time.RFC3339)
		}
		entries = append(entries, entry)
	}

	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		a := strings.ToLower(entries[i].Name)
		b := strings.ToLower(entries[j].Name)
		if a != b {
			return a < b
		}
		return entries[i].Name < entries[j].Name
	})
	truncated := false
	if len(entries) > maxLogBrowseEntries {
		entries = entries[:maxLogBrowseEntries]
		truncated = true
	}

	parent := filepath.Dir(dir)
	if parent == dir {
		parent = ""
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"path":      absPath_(dir),
		"parent":    parent,
		"selected":  selected,
		"entries":   entries,
		"shortcuts": logBrowseShortcuts(),
		"truncated": truncated,
	})
	return nil
}
