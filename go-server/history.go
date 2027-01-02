package main

import (
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// 配置历史版本记录：
// 每次成功修改配置后把内容快照写入 NGINX_P/history 下：
//   history/main/<id>.json
//   history/files/<name>/<id>.json
// 每个目标保留最近 MAX_VERSIONS 个版本，用于查看与回滚。

const maxHistoryVersions = 30

var historySafeNameRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)
var historySafeIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type historyRecord struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Action    string `json:"action"`
	CreatedAt string `json:"createdAt"`
	Size      int    `json:"size"`
	Content   string `json:"content"`
}

type historyMeta struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Action    string `json:"action"`
	CreatedAt string `json:"createdAt"`
	Size      int    `json:"size"`
	Current   bool   `json:"current"`
}

func isSafeHistoryName(name string) bool {
	return name != "" && historySafeNameRe.MatchString(name) && !strings.Contains(name, "..")
}

func historyTargetDir(kind, name string) (string, error) {
	if kind == "main" {
		return filepath.Join(cfg.HistoryDir, "main"), nil
	}
	if kind == "file" {
		if !isSafeHistoryName(name) {
			return "", fail("非法的历史记录目标："+name, 400)
		}
		return filepath.Join(cfg.HistoryDir, "files", name), nil
	}
	return "", fail("非法的历史记录类型："+kind, 400)
}

const randomChars = "0123456789abcdefghijklmnopqrstuvwxyz"

func newHistoryID() string {
	now := time.Now()
	ms := now.Nanosecond() / 1e6
	stamp := now.Format("20060102150405") + padLeft(ms, 3)
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = randomChars[int(b[i])%len(randomChars)]
	}
	return stamp + "-" + string(b)
}

func padLeft(n, width int) string {
	s := itoa(int64(n))
	for len(s) < width {
		s = "0" + s
	}
	return s
}

func historyToMeta(rec *historyRecord) historyMeta {
	return historyMeta{
		ID:        rec.ID,
		Kind:      rec.Kind,
		Name:      rec.Name,
		Action:    rec.Action,
		CreatedAt: rec.CreatedAt,
		Size:      rec.Size,
	}
}

func listHistoryJSONFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0)
	for _, e := range entries {
		if strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

func pruneHistory(dir string) {
	names, err := listHistoryJSONFiles(dir)
	if err != nil || len(names) <= maxHistoryVersions {
		return
	}
	sort.Strings(names)
	remove := names[:len(names)-maxHistoryVersions]
	for _, n := range remove {
		_ = os.Remove(filepath.Join(dir, n))
	}
}

func recordHistory(kind, name, content, action string) historyMeta {
	dir, err := historyTargetDir(kind, name)
	if err != nil {
		return historyMeta{}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return historyMeta{}
	}
	id := newHistoryID()
	recName := name
	if kind == "main" {
		if name == "" {
			recName = "nginx.conf"
		}
	}
	if action == "" {
		action = "update"
	}
	data := &historyRecord{
		ID:        id,
		Kind:      kind,
		Name:      recName,
		Action:    action,
		CreatedAt: isoNow(),
		Size:      len([]byte(content)),
		Content:   content,
	}
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return historyMeta{}
	}
	if err := os.WriteFile(filepath.Join(dir, id+".json"), raw, 0o644); err != nil {
		return historyMeta{}
	}
	pruneHistory(dir)
	return historyToMeta(data)
}

func recordHistoryWriteSafe(kind, name string, before, after *string, action string) {
	func() {
		defer func() {
			if r := recover(); r != nil {
				logError("记录配置历史失败", r)
			}
		}()
		beforeText := (*string)(nil)
		if before != nil {
			s := *before
			beforeText = &s
		}
		var afterText *string
		if after != nil {
			s := *after
			afterText = &s
		}
		if beforeText != nil && afterText != nil && *beforeText == *afterText {
			return
		}
		if beforeText != nil {
			existing, err := listHistory(kind, name)
			if err == nil && len(existing) == 0 {
				recordHistory(kind, name, *beforeText, "initial")
			}
		}
		afterStr := ""
		if afterText != nil {
			afterStr = *afterText
		}
		act := action
		if act == "" {
			if beforeText == nil {
				act = "create"
			} else {
				act = "update"
			}
		}
		recordHistory(kind, name, afterStr, act)
	}()
}

func recordHistoryDelete(kind, name string, content *string) {
	if content == nil {
		return
	}
	recordHistory(kind, name, *content, "delete")
}

func normalizeHistoryText(text string) string {
	return strings.ReplaceAll(text, "\r\n", "\n")
}

func historyHasContent(kind, name, content string) bool {
	dir, err := historyTargetDir(kind, name)
	if err != nil {
		return false
	}
	names, err := listHistoryJSONFiles(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return false
		}
		return false
	}
	target := normalizeHistoryText(content)
	for _, n := range names {
		raw, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			continue
		}
		var rec historyRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			continue
		}
		if normalizeHistoryText(rec.Content) == target {
			return true
		}
	}
	return false
}

// recordHistoryRestore 回滚后的内容已存在于历史中，不重复记录；仅当回滚前内容不在历史中时补一份备份
func recordHistoryRestore(kind, name string, before *string, after string) {
	if before == nil {
		return
	}
	beforeText := *before
	if beforeText == after {
		return
	}
	if historyHasContent(kind, name, beforeText) {
		return
	}
	recordHistory(kind, name, beforeText, "backup")
}

func readCurrentConfigText(kind, name string) *string {
	file := filepath.Join(cfg.NginxD, name)
	if kind == "main" {
		file = cfg.NginxC
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	s := normalizeHistoryText(string(data))
	return &s
}

type historyItemWithContent struct {
	meta    historyMeta
	content string
}

func listHistory(kind, name string) ([]historyMeta, error) {
	dir, err := historyTargetDir(kind, name)
	if err != nil {
		return nil, err
	}
	names, err := listHistoryJSONFiles(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []historyMeta{}, nil
		}
		return nil, err
	}
	records := make([]historyItemWithContent, 0)
	for _, n := range names {
		raw, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			continue
		}
		var rec historyRecord
		if err := json.Unmarshal(raw, &rec); err != nil || rec.ID == "" {
			continue
		}
		meta := historyToMeta(&rec)
		records = append(records, historyItemWithContent{meta: meta, content: normalizeHistoryText(rec.Content)})
	}
	sort.SliceStable(records, func(i, j int) bool {
		if records[i].meta.CreatedAt != records[j].meta.CreatedAt {
			return records[i].meta.CreatedAt > records[j].meta.CreatedAt
		}
		return records[i].meta.ID > records[j].meta.ID
	})
	currentText := readCurrentConfigText(kind, name)
	marked := false
	out := make([]historyMeta, 0, len(records))
	for _, item := range records {
		meta := item.meta
		if !marked && currentText != nil && item.content == *currentText {
			meta.Current = true
			marked = true
		} else {
			meta.Current = false
		}
		out = append(out, meta)
	}
	return out, nil
}

func getHistory(kind, name, id string) (*historyRecord, error) {
	if !historySafeIDRe.MatchString(id) {
		return nil, fail("非法的历史记录 ID", 400)
	}
	dir, err := historyTargetDir(kind, name)
	if err != nil {
		return nil, err
	}
	file := filepath.Join(dir, id+".json")
	raw, err := os.ReadFile(file)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fail("历史记录不存在："+id, 404)
		}
		return nil, err
	}
	var rec historyRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return nil, fail("历史记录不存在："+id, 404)
	}
	if rec.Kind != kind {
		return nil, fail("历史记录不存在："+id, 404)
	}
	if kind == "file" && rec.Name != name {
		return nil, fail("历史记录不属于该配置文件："+name, 404)
	}
	return &rec, nil
}

// clearHistory 删除目标配置的全部历史版本目录
func clearHistory(kind, name string) error {
	dir, err := historyTargetDir(kind, name)
	if err != nil {
		return err
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return nil
}

// renameHistory 配置文件重命名后迁移历史目录
func renameHistory(kind, oldName, newName string) {
	from, err := historyTargetDir(kind, oldName)
	if err != nil {
		return
	}
	to, err := historyTargetDir(kind, newName)
	if err != nil {
		return
	}
	if from == to {
		return
	}
	names, err := os.ReadDir(from)
	if err != nil {
		return
	}
	if err := os.MkdirAll(to, 0o755); err != nil {
		return
	}
	for _, ent := range names {
		file := ent.Name()
		if !strings.HasSuffix(strings.ToLower(file), ".json") {
			continue
		}
		src := filepath.Join(from, file)
		dest := filepath.Join(to, file)
		if pathExists(dest) {
			continue
		}
		raw, err := os.ReadFile(src)
		if err != nil {
			continue
		}
		var rec historyRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			continue
		}
		if rec.Kind != kind {
			continue
		}
		if kind == "main" {
			rec.Name = filepath.Base(cfg.NginxC)
		} else {
			rec.Name = newName
		}
		out, err := json.MarshalIndent(&rec, "", "  ")
		if err != nil {
			continue
		}
		if err := os.WriteFile(dest, out, 0o644); err != nil {
			continue
		}
		_ = os.Remove(src)
	}
	_ = os.Remove(from)
}
