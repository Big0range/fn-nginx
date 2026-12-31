package main

import (
	"errors"
	"io"
	"os"
	"strings"
)

const (
	logChunkSize = 64 * 1024
	maxLogLines  = 5000
)

type tailResult struct {
	Lines      []string `json:"lines"`
	TotalLines *int     `json:"totalLines"`
	Truncated  bool     `json:"truncated"`
	Exists     bool     `json:"exists"`
	Size       int64    `json:"size"`
}

// parseJSIntPrefix 模拟 JS parseInt(str, 10)：解析开头可选的空白/符号和连续数字
func parseJSIntPrefix(s string) (int, bool) {
	i := 0
	for i < len(s) && isJSSpace(s[i]) {
		i++
	}
	sign := 1
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		if s[i] == '-' {
			sign = -1
		}
		i++
	}
	start := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == start {
		return 0, false
	}
	n := 0
	for _, c := range s[start:i] {
		n = n*10 + int(c-'0')
		if n > 1<<30 {
			break
		}
	}
	return sign * n, true
}

func clampLogLines(raw string) int {
	n, ok := parseJSIntPrefix(raw)
	if !ok || n == 0 {
		n = 200
	}
	if n < 1 {
		n = 1
	}
	if n > maxLogLines {
		n = maxLogLines
	}
	return n
}

// readTail 从文件末尾反向分块读取，只取最后 maxLines 行，不把整个文件读入内存
func readTail(file string, rawMaxLines string) (tailResult, error) {
	maxLines := clampLogLines(rawMaxLines)

	f, err := os.Open(file)
	if err != nil {
		if os.IsNotExist(err) {
			return tailResult{Lines: []string{}, TotalLines: intPtr(0), Truncated: false, Exists: false, Size: 0}, nil
		}
		return tailResult{}, err
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return tailResult{}, err
	}
	size := st.Size()
	if size == 0 {
		return tailResult{Lines: []string{}, TotalLines: intPtr(0), Truncated: false, Exists: true, Size: 0}, nil
	}

	position := size
	chunks := make([][]byte, 0)
	newlineCount := 0
	wanted := maxLines + 1

	for position > 0 && newlineCount < wanted {
		readLen := int64(logChunkSize)
		if position < readLen {
			readLen = position
		}
		position -= readLen
		buf := make([]byte, readLen)
		n, rerr := f.ReadAt(buf, position)
		if rerr != nil && rerr != io.EOF {
			return tailResult{}, rerr
		}
		part := buf[:n]
		for _, b := range part {
			if b == '\n' {
				newlineCount++
			}
		}
		chunks = append([][]byte{part}, chunks...)
	}

	total := 0
	for _, c := range chunks {
		total += len(c)
	}
	allBytes := make([]byte, 0, total)
	for _, c := range chunks {
		allBytes = append(allBytes, c...)
	}
	all := strings.Split(string(allBytes), "\n")
	if len(all) > 0 && all[len(all)-1] == "" {
		all = all[:len(all)-1]
	}

	truncated := position > 0
	if truncated && len(all) > 0 {
		all = all[1:]
	}

	var totalLines *int
	if !truncated {
		n := len(all)
		totalLines = &n
	}
	lines := all
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	if lines == nil {
		lines = []string{}
	}
	return tailResult{Lines: lines, TotalLines: totalLines, Truncated: truncated, Exists: true, Size: size}, nil
}

type logPick struct {
	File string
	Key  string
}

func resolveCustomPath(raw string) (string, error) {
	value := trimJS(raw)
	if value == "" {
		return "", fail("请输入日志文件路径", 400)
	}
	if strings.ContainsRune(value, 0) {
		return "", fail("非法的日志文件路径", 400)
	}
	var file string
	if isAbsPath(value) {
		file = absPath_(value)
	} else {
		file = absPath_(joinPath(cfg.NginxP, value))
	}
	lower := strings.ToLower(file)
	if !strings.HasSuffix(lower, ".log") && !strings.Contains(lower, "log") {
		return "", fail("仅支持读取日志文件（.log 或以 log 命名的路径/文件）", 400)
	}
	return file, nil
}

func resolveLogFile(source string) (logPick, error) {
	wanted := source
	if wanted == "" {
		wanted = "error"
	}
	if strings.HasPrefix(wanted, "path:") {
		file, err := resolveCustomPath(wanted[5:])
		if err != nil {
			return logPick{}, err
		}
		return logPick{File: file, Key: wanted}, nil
	}

	sources := getLogSources()
	var found *logSource
	for i := range sources {
		if sources[i].Key == wanted {
			found = &sources[i]
			break
		}
	}
	if found == nil {
		for i := range sources {
			if sources[i].Key == "error" {
				found = &sources[i]
				break
			}
		}
	}
	if found == nil {
		found = &sources[0]
	}
	return logPick{File: found.File, Key: found.Key}, nil
}

func clearLogFile(file string) error {
	st, err := os.Stat(file)
	if err != nil {
		if os.IsNotExist(err) {
			return fail("日志文件不存在", 404)
		}
		return err
	}
	if !st.Mode().IsRegular() {
		return fail("目标不是普通日志文件", 400)
	}
	// 截断文件而不删除：正在写日志的进程持有点文件描述符，清空后可继续写入新日志
	return os.Truncate(file, 0)
}

func removeLogFile(file string) error {
	st, err := os.Stat(file)
	if err != nil {
		if os.IsNotExist(err) {
			return fail("日志文件不存在", 404)
		}
		return err
	}
	if !st.Mode().IsRegular() {
		return fail("目标不是普通日志文件", 400)
	}
	if err := os.Remove(file); err != nil {
		if os.IsNotExist(err) || errors.Is(err, os.ErrNotExist) {
			return fail("日志文件不存在", 404)
		}
		return err
	}
	return nil
}
