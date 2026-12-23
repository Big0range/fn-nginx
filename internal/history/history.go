package history

import (
	"encoding/json"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"nginx-panel/internal/config"
)

const MaxVersions = 30

var safeNameRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)
var safeIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type Meta struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Action    string `json:"action"`
	CreatedAt string `json:"createdAt"`
	Size      int    `json:"size"`
	Current   bool   `json:"current"`
}

type Record struct {
	Meta
	Content string `json:"content"`
}

type Store struct {
	cfg     *config.Config
	baseDir string
}

func New(cfg *config.Config) *Store {
	return &Store{cfg: cfg, baseDir: filepath.Join(cfg.NginxHome, "history")}
}

func isSafeName(name string) bool {
	return name != "" && safeNameRe.MatchString(name) && !strings.Contains(name, "..")
}

func (s *Store) targetDir(kind, name string) (string, error) {
	if kind == "main" {
		return filepath.Join(s.baseDir, "main"), nil
	}
	if kind == "file" {
		if !isSafeName(name) {
			return "", &apiError{400, "非法的历史记录目标：" + name}
		}
		return filepath.Join(s.baseDir, "files", name), nil
	}
	return "", &apiError{400, "非法的历史记录类型：" + kind}
}

type apiError struct {
	status  int
	message string
}

func (e *apiError) Error() string { return e.message }
func (e *apiError) Status() int   { return e.status }

func newID() string {
	now := time.Now()
	stamp := now.Format("20060102150405") + now.Format("000")
	const chars = "abcdefghijklmnopqrstuvwxyz0123456789"
	buf := make([]byte, 6)
	for i := range buf {
		buf[i] = chars[rand.Intn(len(chars))]
	}
	return stamp + "-" + string(buf)
}

func toMeta(r *Record) Meta {
	return Meta{
		ID:        r.ID,
		Kind:      r.Kind,
		Name:      r.Name,
		Action:    r.Action,
		CreatedAt: r.CreatedAt,
		Size:      r.Size,
	}
}

func jsonFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

func (s *Store) prune(dir string) error {
	names, err := jsonFiles(dir)
	if err != nil || len(names) <= MaxVersions {
		return err
	}
	sort.Strings(names)
	for _, n := range names[:len(names)-MaxVersions] {
		_ = os.Remove(filepath.Join(dir, n))
	}
	return nil
}

func (s *Store) record(kind, name, content, action string) (Meta, error) {
	dir, err := s.targetDir(kind, name)
	if err != nil {
		return Meta{}, err
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return Meta{}, err
	}
	id := newID()
	if action == "" {
		action = "update"
	}
	recName := name
	if kind == "main" {
		recName = filepath.Base(s.cfg.NginxC)
	}
	rec := &Record{
		Meta: Meta{
			ID:        id,
			Kind:      kind,
			Name:      recName,
			Action:    action,
			CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
			Size:      len([]byte(content)),
		},
		Content: content,
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return Meta{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, id+".json"), data, 0644); err != nil {
		return Meta{}, err
	}
	if err := s.prune(dir); err != nil {
		return Meta{}, err
	}
	return toMeta(rec), nil
}

func normalizeText(s string) string {
	return strings.ReplaceAll(s, "\r\n", "\n")
}

// RecordWrite 在成功写入后登记历史；首次修改前补记 initial。
func (s *Store) RecordWrite(kind, name string, before, after *string, action string) (Meta, error) {
	bt := ""
	if before != nil {
		bt = *before
	}
	at := ""
	if after != nil {
		at = *after
	}
	if before != nil && after != nil && bt == at {
		return Meta{}, nil
	}
	if before != nil {
		existing, err := s.List(kind, name)
		if err != nil {
			return Meta{}, err
		}
		if len(existing) == 0 {
			if _, err := s.record(kind, name, bt, "initial"); err != nil {
				return Meta{}, err
			}
		}
	}
	if action == "" {
		if before == nil {
			action = "create"
		} else {
			action = "update"
		}
	}
	return s.record(kind, name, at, action)
}

func (s *Store) RecordDelete(kind, name, content string) (Meta, error) {
	return s.record(kind, name, content, "delete")
}

func (s *Store) hasContent(kind, name, content string) (bool, error) {
	dir, err := s.targetDir(kind, name)
	if err != nil {
		return false, err
	}
	names, err := jsonFiles(dir)
	if err != nil {
		return false, err
	}
	target := normalizeText(content)
	for _, n := range names {
		data, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			continue
		}
		var r Record
		if json.Unmarshal(data, &r) == nil && normalizeText(r.Content) == target {
			return true, nil
		}
	}
	return false, nil
}

// RecordRestore 回滚后的内容已存在于历史中，仅在回滚前内容不在历史中时补备份。
func (s *Store) RecordRestore(kind, name string, before, after *string) (Meta, error) {
	if before == nil {
		return Meta{}, nil
	}
	bt := *before
	at := ""
	if after != nil {
		at = *after
	}
	if bt == at {
		return Meta{}, nil
	}
	found, err := s.hasContent(kind, name, bt)
	if err != nil || found {
		return Meta{}, err
	}
	return s.record(kind, name, bt, "backup")
}

func (s *Store) readCurrent(kind, name string) *string {
	file := s.cfg.NginxC
	if kind != "main" {
		if !isSafeName(name) {
			return nil
		}
		file = filepath.Join(s.cfg.NginxD, name)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	val := normalizeText(string(data))
	return &val
}

// List 返回按时间倒序的元数据，并标记与当前文件内容一致的最新版本。
func (s *Store) List(kind, name string) ([]Meta, error) {
	dir, err := s.targetDir(kind, name)
	if err != nil {
		return nil, err
	}
	names, err := jsonFiles(dir)
	if err != nil {
		return nil, err
	}
	type item struct {
		meta    Meta
		content string
	}
	var items []item
	for _, n := range names {
		data, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			continue
		}
		var r Record
		if json.Unmarshal(data, &r) != nil || r.ID == "" {
			continue
		}
		items = append(items, item{meta: toMeta(&r), content: normalizeText(r.Content)})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].meta.CreatedAt != items[j].meta.CreatedAt {
			return items[i].meta.CreatedAt > items[j].meta.CreatedAt
		}
		return items[i].meta.ID > items[j].meta.ID
	})
	current := s.readCurrent(kind, name)
	marked := false
	out := make([]Meta, 0, len(items))
	for _, it := range items {
		if !marked && current != nil && it.content == *current {
			it.meta.Current = true
			marked = true
		}
		out = append(out, it.meta)
	}
	return out, nil
}

func (s *Store) Get(kind, name, id string) (*Record, error) {
	if !safeIDRe.MatchString(id) {
		return nil, &apiError{400, "非法的历史记录 ID"}
	}
	dir, err := s.targetDir(kind, name)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(dir, id+".json"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, &apiError{404, "历史记录不存在：" + id}
		}
		return nil, err
	}
	var r Record
	if json.Unmarshal(data, &r) != nil || r.Kind != kind || (kind == "file" && r.Name != name) {
		return nil, &apiError{404, "历史记录不存在：" + id}
	}
	return &r, nil
}

// IsHistoryError 供路由层判断状态码。
func IsHistoryError(err error) (int, bool) {
	if e, ok := err.(interface{ Status() int }); ok {
		return e.Status(), true
	}
	return 0, false
}
