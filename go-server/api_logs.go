package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func queryValue(r *http.Request, key string) string {
	return r.URL.Query().Get(key)
}

// handleLogs 只读文件末尾的若干行，避免大日志一次性载入内存。query: lines=200&source=error|access
func handleLogs(w http.ResponseWriter, r *http.Request, token string) error {
	picked, err := resolveLogFile(queryValue(r, "source"))
	if err != nil {
		return err
	}
	result, err := readTail(picked.File, queryValue(r, "lines"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"source":     picked.Key,
		"lines":      result.Lines,
		"totalLines": result.TotalLines,
		"truncated":  result.Truncated,
		"exists":     result.Exists,
		"size":       result.Size,
	})
	return nil
}

func bodySource(r *http.Request) string {
	body := readJSONMap(r.Body, maxJSONBody)
	raw, ok := body["source"]
	if !ok {
		return ""
	}
	s := strings.TrimSpace(string(raw))
	if len(s) > 0 && s[0] == '"' {
		var out string
		if json.Unmarshal(raw, &out) == nil {
			return out
		}
	}
	return rawStringValue(raw)
}

// handleLogClear 清空日志文件（截断为 0 字节，不删除文件）
func handleLogClear(w http.ResponseWriter, r *http.Request, token string) error {
	picked, err := resolveLogFile(bodySource(r))
	if err != nil {
		return err
	}
	if err := clearLogFile(picked.File); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "source": picked.Key, "size": 0})
	return nil
}

// handleLogDelete 删除日志文件（移除文件后通知 Nginx 重新打开日志，避免继续写入已删除的文件）
func handleLogDelete(w http.ResponseWriter, r *http.Request, token string) error {
	picked, err := resolveLogFile(bodySource(r))
	if err != nil {
		return err
	}
	if err := removeLogFile(picked.File); err != nil {
		return err
	}
	reopened := false
	if re := nginxReopenLogs(); re["ok"] == true {
		reopened = true
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "source": picked.Key, "reopened": reopened})
	return nil
}

// handleLogDownload 下载完整日志文件（原文件流式下载，不受读取行数限制）
func handleLogDownload(w http.ResponseWriter, r *http.Request, token string) error {
	picked, err := resolveLogFile(queryValue(r, "source"))
	if err != nil {
		return err
	}
	st, err := os.Stat(picked.File)
	if err != nil {
		if os.IsNotExist(err) {
			return fail("日志文件不存在", 404)
		}
		return err
	}
	if !st.Mode().IsRegular() {
		return fail("目标不是普通日志文件", 400)
	}
	filename := filepath.Base(picked.File)
	if filename == "" || filename == "." {
		filename = "nginx.log"
	}
	f, err := os.Open(picked.File)
	if err != nil {
		if os.IsNotExist(err) {
			return fail("日志文件不存在", 404)
		}
		return err
	}
	defer f.Close()
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", strings.ReplaceAll(filename, "\"", "")))
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, filename, st.ModTime(), f)
	return nil
}

// handleLogSources 日志来源：全局 error/access + 配置中出现的站点级 access_log/error_log
func handleLogSources(w http.ResponseWriter, r *http.Request, token string) error {
	type sourceItem struct {
		Key   string `json:"key"`
		Label string `json:"label"`
	}
	srcs := getLogSources()
	items := make([]sourceItem, 0, len(srcs))
	for _, s := range srcs {
		items = append(items, sourceItem{Key: s.Key, Label: s.Label})
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"sources": items})
	return nil
}

// handleOverview 站点 / 端口总览
func handleOverview(w http.ResponseWriter, r *http.Request, token string) error {
	writeJSON(w, http.StatusOK, getOverview())
	return nil
}
