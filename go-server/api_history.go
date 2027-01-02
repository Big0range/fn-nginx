package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type historyTarget struct {
	Kind string
	Name string
}

func resolveHistoryTarget(get func(key string) string) (historyTarget, error) {
	kind := strings.ToLower(get("kind"))
	if kind == "main" {
		return historyTarget{Kind: "main", Name: filepath.Base(cfg.NginxC)}, nil
	}
	if kind == "file" {
		name, err := checkEditableName(get("name"))
		if err != nil {
			return historyTarget{}, err
		}
		return historyTarget{Kind: "file", Name: name}, nil
	}
	return historyTarget{}, fail("非法的历史记录目标类型："+kind, 400)
}

func queryTarget(r *http.Request) (historyTarget, error) {
	return resolveHistoryTarget(func(key string) string { return queryValue(r, key) })
}

func bodyTarget(body map[string]json.RawMessage) (historyTarget, error) {
	return resolveHistoryTarget(func(key string) string {
		raw, ok := body[key]
		return rawToOptString(raw, ok)
	})
}

// handleHistoryList 列出目标配置的历史版本（不返回正文，按时间倒序）
func handleHistoryList(w http.ResponseWriter, r *http.Request, token string) error {
	target, err := queryTarget(r)
	if err != nil {
		return err
	}
	items, err := listHistory(target.Kind, target.Name)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"kind":  target.Kind,
		"name":  target.Name,
		"items": items,
		"keep":  maxHistoryVersions,
	})
	return nil
}

// handleHistoryItem 读取某个历史版本的完整内容
func handleHistoryItem(w http.ResponseWriter, r *http.Request, token string) error {
	target, err := queryTarget(r)
	if err != nil {
		return err
	}
	rec, err := getHistory(target.Kind, target.Name, queryValue(r, "id"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"id":        rec.ID,
		"kind":      rec.Kind,
		"name":      rec.Name,
		"action":    rec.Action,
		"createdAt": rec.CreatedAt,
		"size":      rec.Size,
		"content":   rec.Content,
	})
	return nil
}

// handleHistoryClear 清空目标配置的全部历史版本（不影响当前配置文件内容）
func handleHistoryClear(w http.ResponseWriter, r *http.Request, token string) error {
	body := readJSONMap(r.Body, maxJSONBody)
	target, err := bodyTarget(body)
	if err != nil {
		return err
	}
	if err := clearHistory(target.Kind, target.Name); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":   true,
		"kind": target.Kind,
		"name": target.Name,
	})
	return nil
}

// handleHistoryRestore 回滚到某个历史版本（回滚后的内容就是该历史版本，不重复记录；回滚前内容不在历史中时才补备份）
func handleHistoryRestore(w http.ResponseWriter, r *http.Request, token string) error {
	body := readJSONMap(r.Body, maxJSONBody)
	target, err := bodyTarget(body)
	if err != nil {
		return err
	}
	idRaw, hasID := body["id"]
	id := rawToOptString(idRaw, hasID)
	rec, err := getHistory(target.Kind, target.Name, id)
	if err != nil {
		return err
	}
	content := rec.Content
	isMain := target.Kind == "main"
	file := filepath.Join(cfg.NginxD, target.Name)
	if isMain {
		file = cfg.NginxC
	}

	var checked bool
	var output string
	err = serialized(func() error {
		if !isMain {
			if err := os.MkdirAll(cfg.NginxD, 0o755); err != nil {
				return err
			}
		}
		before := readTextMaybe(file)
		res, err := writeConfigWithCheck(file, content)
		if err != nil {
			return err
		}
		recordHistoryRestore(target.Kind, target.Name, before, content)
		checked = res.checked
		output = res.output
		return nil
	})
	if err != nil {
		return err
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":           true,
		"kind":         target.Kind,
		"name":         target.Name,
		"content":      content,
		"restoredFrom": rec.ID,
		"checked":      checked,
		"output":       output,
	})
	return nil
}
