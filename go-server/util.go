package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

func mustCompile(pattern string) *regexp.Regexp {
	return regexp.MustCompile(pattern)
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func atoiSafe(s string) int {
	n, _ := strconv.Atoi(trimJS(s))
	return n
}

func joinPath(parts ...string) string { return filepath.Join(parts...) }

func logError(args ...interface{}) { log.Println(args...) }

// trimJS 模拟 JS String.prototype.trim（额外处理 BOM）
func trimJS(s string) string {
	return strings.Trim(s, " \t\n\r\v\f\u00a0\ufeff\u1680\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u2028\u2029\u202f\u205f\u3000")
}

func isFileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func readTextMaybe(file string) *string {
	data, err := os.ReadFile(file)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return nil
	}
	s := string(data)
	return &s
}

// readJSONMap 读取请求体并解析为 JSON 对象；非对象/解析失败返回 nil
func readJSONMap(r io.Reader, limit int64) map[string]json.RawMessage {
	body, err := io.ReadAll(io.LimitReader(r, limit))
	if err != nil || len(body) == 0 {
		return nil
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &m); err != nil {
		return nil
	}
	return m
}

func rawIsNull(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return true
	}
	s := strings.TrimSpace(string(raw))
	return s == "" || s == "null"
}

// rawStringValue 对应 JS 的 String(value)（对象/数组等不常用类型返回空）
func rawStringValue(raw json.RawMessage) string {
	if rawIsNull(raw) {
		return "null"
	}
	s := strings.TrimSpace(string(raw))
	if len(s) == 0 {
		return ""
	}
	if s[0] == '"' {
		var out string
		if json.Unmarshal(raw, &out) == nil {
			return out
		}
		return ""
	}
	return s
}

// rawToOptString 对应 body.x === undefined || body.x === null ? ” : String(body.x)
func rawToOptString(raw json.RawMessage, present bool) string {
	if !present || rawIsNull(raw) {
		return ""
	}
	return rawStringValue(raw)
}

// rawToStrictString 仅接受 JSON 字符串
func rawToStrictString(raw json.RawMessage) (string, bool) {
	if rawIsNull(raw) {
		return "", false
	}
	s := strings.TrimSpace(string(raw))
	if len(s) == 0 || s[0] != '"' {
		return "", false
	}
	var out string
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", false
	}
	return out, true
}

func rawToBool(raw json.RawMessage) (bool, bool) {
	s := strings.TrimSpace(string(raw))
	if s == "true" {
		return true, true
	}
	if s == "false" {
		return false, true
	}
	return false, false
}

func rawIsObject(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	return len(s) > 0 && s[0] == '{'
}

func rawIsArray(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	return len(s) > 0 && s[0] == '['
}

// rawToTrimmedString 对应 String(value).trim()，用于性能参数值
func rawToTrimmedString(raw json.RawMessage) string {
	if rawIsNull(raw) {
		return "null"
	}
	s := strings.TrimSpace(string(raw))
	if len(s) > 0 && s[0] == '"' {
		var out string
		if json.Unmarshal(raw, &out) == nil {
			return trimJS(out)
		}
	}
	if len(s) > 0 && (s[0] == '{' || s[0] == '[') {
		return "[object Object]"
	}
	return trimJS(s)
}

// orderedObjectKeys 读取 JSON 对象的所有顶层 key（保持原始顺序）及对应原始值
func orderedObjectKeys(raw json.RawMessage) ([]string, map[string]json.RawMessage, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return nil, nil, false
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, nil, false
	}
	keys := make([]string, 0)
	vals := make(map[string]json.RawMessage)
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return nil, nil, false
		}
		key, ok := kTok.(string)
		if !ok {
			return nil, nil, false
		}
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			return nil, nil, false
		}
		keys = append(keys, key)
		vals[key] = val
	}
	return keys, vals, true
}

// ensureExecutable 确保二进制具备可执行权限：打包、解压或跨系统拷贝可能丢失执行位，
// 缺少时补上 0755（Windows 下无意义，直接跳过）。
func ensureExecutable(path string) {
	if runtime.GOOS == "windows" {
		return
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return
	}
	if info.Mode().Perm()&0o111 == 0 {
		_ = os.Chmod(path, 0o755)
	}
}

// copyDir 递归复制目录（文件权限保持一致）
func copyDir(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm())
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
}

func cmpLocale(a, b string) int {
	la, lb := strings.ToLower(a), strings.ToLower(b)
	if la != lb {
		if la < lb {
			return -1
		}
		return 1
	}
	if a == b {
		return 0
	}
	if a < b {
		return -1
	}
	return 1
}

func fixedSlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
