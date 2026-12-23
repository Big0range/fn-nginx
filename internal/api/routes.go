package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"nginx-panel/internal/history"
	"nginx-panel/internal/logutil"
	"nginx-panel/internal/sites"
)

// withWrite 串行化配置写入，避免校验与回滚期间被并发请求覆盖。
func (s *Server) withWrite(w http.ResponseWriter, fn func() (any, error)) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	result, err := fn()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, result)
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	st, err := s.nginx.Status()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, st)
}

func (s *Server) handleLoad(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.nginx.Load())
}

func (s *Server) handlePerformance(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.nginx.Performance())
}

func (s *Server) handleUpdatePerformance(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Values map[string]any `json:"values"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	s.withWrite(w, func() (any, error) {
		return s.nginx.UpdatePerformance(body.Values)
	})
}

func (s *Server) handleStart(w http.ResponseWriter, r *http.Request) {
	res, err := s.nginx.Start()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	res, err := s.nginx.Stop()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) handleReload(w http.ResponseWriter, r *http.Request) {
	res, err := s.nginx.Reload()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, sites.GetOverview(s.cfg))
}

/* ------------------------------ 日志 ------------------------------ */

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	lines := 200
	if raw := r.URL.Query().Get("lines"); raw != "" {
		var v int
		if _, err := fmt.Sscanf(raw, "%d", &v); err == nil {
			lines = v
		}
	}
	file, key, err := logutil.ResolveFile(s.cfg, r.URL.Query().Get("source"))
	if err != nil {
		writeError(w, err)
		return
	}
	result, err := logutil.ReadTail(file, lines)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"source":     key,
		"lines":      result.Lines,
		"totalLines": result.TotalLines,
		"truncated":  result.Truncated,
		"exists":     result.Exists,
		"size":       result.Size,
	})
}

func (s *Server) handleLogSources(w http.ResponseWriter, r *http.Request) {
	srcs := logutil.ListSources(s.cfg)
	out := make([]map[string]string, 0, len(srcs))
	for _, src := range srcs {
		out = append(out, map[string]string{"key": src.Key, "label": src.Label})
	}
	writeJSON(w, 200, map[string]any{"sources": out})
}

func (s *Server) handleLogsClear(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Source string `json:"source"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	file, key, err := logutil.ResolveFile(s.cfg, body.Source)
	if err != nil {
		writeError(w, err)
		return
	}
	s.withWrite(w, func() (any, error) {
		if err := logutil.ClearFile(file); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "source": key, "size": 0}, nil
	})
}

func (s *Server) handleLogsDelete(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Source string `json:"source"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	file, key, err := logutil.ResolveFile(s.cfg, body.Source)
	if err != nil {
		writeError(w, err)
		return
	}
	s.withWrite(w, func() (any, error) {
		if err := logutil.RemoveFile(file); err != nil {
			return nil, err
		}
		reopened := false
		if res := s.nginx.ReopenLogs(); res["ok"] == true {
			reopened = true
		}
		return map[string]any{"ok": true, "source": key, "reopened": reopened}, nil
	})
}

func (s *Server) handleLogDownload(w http.ResponseWriter, r *http.Request) {
	file, _, err := logutil.ResolveFile(s.cfg, r.URL.Query().Get("source"))
	if err != nil {
		writeError(w, err)
		return
	}
	st, err := os.Stat(file)
	if err != nil {
		if os.IsNotExist(err) {
			writeError(w, fail(404, "日志文件不存在"))
		} else {
			writeError(w, err)
		}
		return
	}
	if !st.Mode().IsRegular() {
		writeError(w, fail(400, "目标不是普通日志文件"))
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filepath.Base(file)))
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeFile(w, r, file)
}

/* ------------------------------ 历史版本 ------------------------------ */

var nameRe = regexp.MustCompile(`(?i)^[A-Za-z0-9_][A-Za-z0-9._-]{0,120}\.conf$`)

func checkName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if !nameRe.MatchString(name) || strings.Contains(name, "..") {
		return "", fail(400, "非法的配置文件名："+name)
	}
	return name, nil
}

func checkEditableName(raw string) (string, error) {
	name, err := checkName(raw)
	if err != nil {
		return "", err
	}
	if sites.IsReservedConfig(name) {
		return "", fail(403, "内置配置文件不允许查看或修改："+name)
	}
	return name, nil
}

type historyTarget struct {
	kind string
	name string
	file string
}

func (s *Server) resolveHistoryTarget(kind, name string) (historyTarget, error) {
	switch strings.ToLower(kind) {
	case "main":
		return historyTarget{kind: "main", name: filepath.Base(s.cfg.NginxC), file: s.cfg.NginxC}, nil
	case "file":
		clean, err := checkEditableName(name)
		if err != nil {
			return historyTarget{}, err
		}
		return historyTarget{kind: "file", name: clean, file: filepath.Join(s.cfg.NginxD, clean)}, nil
	default:
		return historyTarget{}, fail(400, "非法的历史记录目标类型："+kind)
	}
}

func (s *Server) handleHistoryList(w http.ResponseWriter, r *http.Request) {
	target, err := s.resolveHistoryTarget(r.URL.Query().Get("kind"), r.URL.Query().Get("name"))
	if err != nil {
		writeError(w, err)
		return
	}
	items, err := s.hist.List(target.kind, target.name)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"kind":  target.kind,
		"name":  target.name,
		"items": items,
		"keep":  history.MaxVersions,
	})
}

func (s *Server) handleHistoryItem(w http.ResponseWriter, r *http.Request) {
	target, err := s.resolveHistoryTarget(r.URL.Query().Get("kind"), r.URL.Query().Get("name"))
	if err != nil {
		writeError(w, err)
		return
	}
	rec, err := s.hist.Get(target.kind, target.name, r.URL.Query().Get("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, rec)
}

func (s *Server) handleHistoryRestore(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
		ID   string `json:"id"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	target, err := s.resolveHistoryTarget(body.Kind, body.Name)
	if err != nil {
		writeError(w, err)
		return
	}
	s.withWrite(w, func() (any, error) {
		rec, err := s.hist.Get(target.kind, target.name, body.ID)
		if err != nil {
			return nil, err
		}
		content := rec.Content
		beforeBytes, err := readTextMaybe(target.file)
		if err != nil {
			return nil, err
		}
		checked, output, err := s.nginx.WriteConfigWithCheck(target.file, content)
		if err != nil {
			return nil, err
		}
		_, _ = s.hist.RecordRestore(target.kind, target.name, beforeBytes, &content)
		return map[string]any{
			"ok":           true,
			"kind":         target.kind,
			"name":         target.name,
			"content":      content,
			"restoredFrom": rec.ID,
			"checked":      checked,
			"output":       output,
		}, nil
	})
}

/* ------------------------------ 配置文件 CRUD ------------------------------ */

func readTextMaybe(file string) (*string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	val := string(data)
	return &val, nil
}

func fileMeta(name string, st os.FileInfo) map[string]any {
	return map[string]any{
		"name":  name,
		"size":  st.Size(),
		"mtime": st.ModTime().UTC().Format(time.RFC3339Nano),
	}
}

func (s *Server) handleConfigsList(w http.ResponseWriter, r *http.Request) {
	if err := os.MkdirAll(s.cfg.NginxD, 0755); err != nil {
		writeError(w, err)
		return
	}
	entries, err := os.ReadDir(s.cfg.NginxD)
	if err != nil {
		writeError(w, err)
		return
	}
	files := []map[string]any{}
	for _, e := range entries {
		name := e.Name()
		if !sites.IsConfFile(name) || sites.IsReservedConfig(name) {
			continue
		}
		st, err := e.Info()
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		files = append(files, fileMeta(name, st))
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i]["name"].(string) < files[j]["name"].(string)
	})
	var main any
	if st, err := os.Stat(s.cfg.NginxC); err == nil && st.Mode().IsRegular() {
		main = fileMeta(filepath.Base(s.cfg.NginxC), st)
	}
	writeJSON(w, 200, map[string]any{"files": files, "main": main})
}

func (s *Server) handleReadMain(w http.ResponseWriter, r *http.Request) {
	data, err := os.ReadFile(s.cfg.NginxC)
	if err != nil {
		if os.IsNotExist(err) {
			writeError(w, fail(404, "配置文件不存在：nginx.conf"))
		} else {
			writeError(w, err)
		}
		return
	}
	writeJSON(w, 200, map[string]any{"name": filepath.Base(s.cfg.NginxC), "content": string(data)})
}

func readContentField(r *http.Request) (string, error) {
	var body struct {
		Content *string `json:"content"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return "", err
	}
	if body.Content == nil {
		return "", fail(400, "请求体缺少 content 字段")
	}
	return *body.Content, nil
}

func (s *Server) recordWriteResult(kind, name, file string, before *string, content string, action string) (map[string]any, error) {
	checked, output, err := s.nginx.WriteConfigWithCheck(file, content)
	if err != nil {
		return nil, err
	}
	after := content
	_, _ = s.hist.RecordWrite(kind, name, before, &after, action)
	return map[string]any{
		"ok":      true,
		"name":    name,
		"size":    len([]byte(content)),
		"checked": checked,
		"output":  output,
	}, nil
}

func (s *Server) handleWriteMain(w http.ResponseWriter, r *http.Request) {
	content, err := readContentField(r)
	if err != nil {
		writeError(w, err)
		return
	}
	name := filepath.Base(s.cfg.NginxC)
	s.withWrite(w, func() (any, error) {
		if err := os.MkdirAll(filepath.Dir(s.cfg.NginxC), 0755); err != nil {
			return nil, err
		}
		before, err := readTextMaybe(s.cfg.NginxC)
		if err != nil {
			return nil, err
		}
		action := "update"
		if before == nil {
			action = "create"
		}
		return s.recordWriteResult("main", name, s.cfg.NginxC, before, content, action)
	})
}

func (s *Server) handleReadConfig(w http.ResponseWriter, r *http.Request) {
	name, err := checkEditableName(r.PathValue("name"))
	if err != nil {
		writeError(w, err)
		return
	}
	data, err := os.ReadFile(filepath.Join(s.cfg.NginxD, name))
	if err != nil {
		if os.IsNotExist(err) {
			writeError(w, fail(404, "配置文件不存在："+name))
		} else {
			writeError(w, err)
		}
		return
	}
	writeJSON(w, 200, map[string]any{"name": name, "content": string(data)})
}

func (s *Server) handleWriteConfig(w http.ResponseWriter, r *http.Request) {
	name, err := checkEditableName(r.PathValue("name"))
	if err != nil {
		writeError(w, err)
		return
	}
	content, err := readContentField(r)
	if err != nil {
		writeError(w, err)
		return
	}
	s.withWrite(w, func() (any, error) {
		if err := os.MkdirAll(s.cfg.NginxD, 0755); err != nil {
			return nil, err
		}
		file := filepath.Join(s.cfg.NginxD, name)
		before, err := readTextMaybe(file)
		if err != nil {
			return nil, err
		}
		action := "update"
		if before == nil {
			action = "create"
		}
		return s.recordWriteResult("file", name, file, before, content, action)
	})
}

func (s *Server) handleDeleteConfig(w http.ResponseWriter, r *http.Request) {
	name, err := checkEditableName(r.PathValue("name"))
	if err != nil {
		writeError(w, err)
		return
	}
	s.withWrite(w, func() (any, error) {
		file := filepath.Join(s.cfg.NginxD, name)
		before, err := readTextMaybe(file)
		if err != nil {
			return nil, err
		}
		if before == nil {
			return nil, fail(404, "配置文件不存在："+name)
		}
		if err := os.Remove(file); err != nil {
			return nil, err
		}
		_, _ = s.hist.RecordDelete("file", name, *before)
		return map[string]any{"ok": true, "name": name}, nil
	})
}
