package logutil

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"nginx-panel/internal/config"
	"nginx-panel/internal/sites"
)

const (
	chunkSize = 64 * 1024
	maxLines  = 5000
)

type TailResult struct {
	Lines      []string `json:"lines"`
	TotalLines *int     `json:"totalLines"`
	Truncated  bool     `json:"truncated"`
	Exists     bool     `json:"exists"`
	Size       int64    `json:"size"`
}

type apiError struct {
	status  int
	message string
}

func (e *apiError) Error() string { return e.message }
func (e *apiError) Status() int   { return e.status }

func badRequest(msg string) error { return &apiError{400, msg} }
func notFound(msg string) error   { return &apiError{404, msg} }

// ReadTail 从文件末尾反向分块读取，只取最后 maxLines 行，不把整个文件载入内存。
func ReadTail(file string, want int) (TailResult, error) {
	if want < 1 {
		want = 200
	}
	if want > maxLines {
		want = maxLines
	}
	f, err := os.Open(file)
	if err != nil {
		if os.IsNotExist(err) {
			return TailResult{Lines: []string{}, Exists: false}, nil
		}
		return TailResult{}, err
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return TailResult{}, err
	}
	size := st.Size()
	if size == 0 {
		return TailResult{Lines: []string{}, Exists: true, Size: 0}, nil
	}

	position := size
	var chunks [][]byte
	newlineCount := 0
	needed := want + 1
	for position > 0 && newlineCount < needed {
		readLen := int64(chunkSize)
		if readLen > position {
			readLen = position
		}
		position -= readLen
		buf := make([]byte, readLen)
		n, err := f.ReadAt(buf, position)
		if err != nil && !errors.Is(err, io.EOF) {
			return TailResult{}, err
		}
		part := buf[:n]
		chunks = append([][]byte{part}, chunks...)
		for _, b := range part {
			if b == '\n' {
				newlineCount++
			}
		}
	}

	var full []byte
	for _, c := range chunks {
		full = append(full, c...)
	}
	text := string(full)
	all := strings.Split(text, "\n")
	if len(all) > 0 && all[len(all)-1] == "" {
		all = all[:len(all)-1]
	}
	truncated := position > 0
	if truncated && len(all) > 0 {
		all = all[1:]
	}
	var total *int
	if !truncated {
		v := len(all)
		total = &v
	}
	lines := all
	if len(lines) > want {
		lines = lines[len(lines)-want:]
	}
	if lines == nil {
		lines = []string{}
	}
	return TailResult{
		Lines:      lines,
		TotalLines: total,
		Truncated:  truncated,
		Exists:     true,
		Size:       size,
	}, nil
}

func ListSources(cfg *config.Config) []sites.LogSource {
	return sites.GetLogSources(cfg)
}

func resolveCustomPath(cfg *config.Config, raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", badRequest("请输入日志文件路径")
	}
	if strings.ContainsRune(value, 0) {
		return "", badRequest("非法的日志文件路径")
	}
	file := value
	if !filepath.IsAbs(file) {
		file = filepath.Join(cfg.NginxHome, file)
	}
	file = filepath.Clean(file)
	lower := strings.ToLower(file)
	if !strings.HasSuffix(lower, ".log") && !strings.Contains(lower, "log") {
		return "", badRequest("仅支持读取日志文件（.log 或以 log 命名的路径/文件）")
	}
	return file, nil
}

// ResolveFile 将 source 映射到实际日志文件路径。
func ResolveFile(cfg *config.Config, source string) (string, string, error) {
	wanted := source
	if wanted == "" {
		wanted = "error"
	}
	if strings.HasPrefix(wanted, "path:") {
		file, err := resolveCustomPath(cfg, strings.TrimPrefix(wanted, "path:"))
		return file, wanted, err
	}
	sources := sites.GetLogSources(cfg)
	var found *sites.LogSource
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
	if found == nil && len(sources) > 0 {
		found = &sources[0]
	}
	if found == nil {
		return "", "", notFound("日志来源不存在")
	}
	return found.File, found.Key, nil
}

func checkRegularFile(file string) (os.FileInfo, error) {
	st, err := os.Stat(file)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, notFound("日志文件不存在")
		}
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, badRequest("目标不是普通日志文件")
	}
	return st, nil
}

// ClearFile 截断文件而不删除，避免正在写日志的进程持有已删除的 fd。
func ClearFile(file string) error {
	if _, err := checkRegularFile(file); err != nil {
		return err
	}
	return os.Truncate(file, 0)
}

// RemoveFile 删除日志文件。
func RemoveFile(file string) error {
	if _, err := checkRegularFile(file); err != nil {
		return err
	}
	if err := os.Remove(file); err != nil {
		if os.IsNotExist(err) {
			return notFound("日志文件不存在")
		}
		return err
	}
	return nil
}
