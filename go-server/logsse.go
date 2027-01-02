package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

const (
	// 轮询文件变化间隔（纯标准库实现，不依赖平台 inotify）
	logStreamPollInterval = 500 * time.Millisecond
	// SSE 心跳间隔，避免网关/反向代理因空闲断开连接
	logStreamHeartbeat = 15 * time.Second
	// 单次增量读取上限，超过则直接下发新的尾部快照，避免一次读入过多数据
	logStreamMaxChunk = 256 * 1024
)

type logPayload struct {
	Source     string   `json:"source"`
	Lines      []string `json:"lines"`
	TotalLines *int     `json:"totalLines"`
	Truncated  bool     `json:"truncated"`
	Exists     bool     `json:"exists"`
	Size       int64    `json:"size"`
}

type logAppendPayload struct {
	Source     string   `json:"source"`
	Lines      []string `json:"lines"`
	TotalLines *int     `json:"totalLines"`
	Size       int64    `json:"size"`
}

// logStreamTracker 维护单个日志文件的跟随状态（文件身份、读取偏移、未完成行）
type logStreamTracker struct {
	file    string
	source  string
	stat    os.FileInfo
	offset  int64
	exists  bool
	total   *int
	pending []byte
}

// loadSnapshot 重新读取末尾快照并把跟踪状态对齐到当前文件末尾
func (t *logStreamTracker) loadSnapshot(linesParam string) (logPayload, error) {
	res, err := readTail(t.file, linesParam)
	if err != nil {
		return logPayload{}, err
	}
	st, statErr := os.Stat(t.file)
	if statErr != nil {
		st = nil
	}
	t.exists = res.Exists
	t.offset = res.Size
	t.total = res.TotalLines
	t.pending = nil
	t.stat = st

	lines := res.Lines
	if lines == nil {
		lines = []string{}
	}
	return logPayload{
		Source:     t.source,
		Lines:      lines,
		TotalLines: res.TotalLines,
		Truncated:  res.Truncated,
		Exists:     res.Exists,
		Size:       res.Size,
	}, nil
}

// poll 检查文件变化，返回需要下发的事件（init 表示整体替换，append 表示增量行）
func (t *logStreamTracker) poll(linesParam string) (string, interface{}, error) {
	st, err := os.Stat(t.file)
	if err != nil {
		if os.IsNotExist(err) {
			if !t.exists {
				return "", nil, nil
			}
			t.exists = false
			t.offset = 0
			t.pending = nil
			t.total = intPtr(0)
			t.stat = nil
			return "init", logPayload{
				Source:     t.source,
				Lines:      []string{},
				TotalLines: intPtr(0),
				Truncated:  false,
				Exists:     false,
				Size:       0,
			}, nil
		}
		return "", nil, err
	}
	if !st.Mode().IsRegular() {
		return "", nil, fail("目标不是普通日志文件", 400)
	}

	// 文件被删除后重建、logrotate 轮转（inode 变化）或被截断（size 变小）：整体重置
	if !t.exists || t.stat == nil || !os.SameFile(t.stat, st) || st.Size() < t.offset {
		payload, err := t.loadSnapshot(linesParam)
		if err != nil {
			return "", nil, err
		}
		return "init", payload, nil
	}

	t.stat = st
	if st.Size() == t.offset {
		return "", nil, nil
	}
	delta := st.Size() - t.offset
	if delta > logStreamMaxChunk {
		payload, err := t.loadSnapshot(linesParam)
		if err != nil {
			return "", nil, err
		}
		return "init", payload, nil
	}

	f, err := os.Open(t.file)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil, nil
		}
		return "", nil, err
	}
	defer f.Close()

	buf := make([]byte, delta)
	n, rerr := f.ReadAt(buf, t.offset)
	if rerr != nil && rerr != io.EOF {
		return "", nil, rerr
	}

	combined := make([]byte, 0, len(t.pending)+n)
	combined = append(combined, t.pending...)
	combined = append(combined, buf[:n]...)

	var lines []string
	start := 0
	for i, b := range combined {
		if b == '\n' {
			lines = append(lines, string(combined[start:i]))
			start = i + 1
		}
	}
	// 末尾未换行的半行留到下次补齐，避免把一行日志拆成两条推送
	if start < len(combined) {
		t.pending = append([]byte(nil), combined[start:]...)
	} else {
		t.pending = nil
	}
	t.offset += int64(n)
	t.stat = st

	if len(lines) == 0 {
		return "", nil, nil
	}
	if t.total != nil {
		total := *t.total + len(lines)
		t.total = &total
	}
	return "append", logAppendPayload{
		Source:     t.source,
		Lines:      lines,
		TotalLines: t.total,
		Size:       st.Size(),
	}, nil
}

func marshalSSEData(v interface{}) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// handleLogStream 以 SSE 推送日志：先发送 init 尾部快照，随后持续追加 append 增量行。
// 文件被截断/轮转/删除重建时重新发送 init 让前端整体替换。
func handleLogStream(w http.ResponseWriter, r *http.Request, token string) error {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return fail("当前服务不支持流式响应", 500)
	}

	source := queryValue(r, "source")
	linesParam := queryValue(r, "lines")

	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	// 断线后浏览器自动重连间隔
	_, _ = io.WriteString(w, "retry: 3000\n\n")
	flusher.Flush()

	send := func(event string, data interface{}) bool {
		b, err := marshalSSEData(data)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	sendFail := func(msg string) {
		send("fail", map[string]string{"message": msg})
	}

	picked, err := resolveLogFile(source)
	if err != nil {
		if ae, ok := err.(*APIError); ok {
			sendFail(ae.Message)
		} else {
			sendFail(err.Error())
		}
		return nil
	}

	tracker := &logStreamTracker{file: picked.File, source: picked.Key}
	payload, err := tracker.loadSnapshot(linesParam)
	if err != nil {
		sendFail("读取日志失败：" + err.Error())
		return nil
	}
	if !send("init", payload) {
		return nil
	}

	pollTicker := time.NewTicker(logStreamPollInterval)
	defer pollTicker.Stop()
	heartbeat := time.NewTicker(logStreamHeartbeat)
	defer heartbeat.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-heartbeat.C:
			if getSession(token) == nil {
				sendFail("登录已过期，请重新登录")
				return nil
			}
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return nil
			}
			flusher.Flush()
		case <-pollTicker.C:
			if getSession(token) == nil {
				sendFail("登录已过期，请重新登录")
				return nil
			}
			event, data, err := tracker.poll(linesParam)
			if err != nil {
				if ae, ok := err.(*APIError); ok {
					sendFail(ae.Message)
				} else {
					sendFail("读取日志失败：" + err.Error())
				}
				return nil
			}
			if event != "" && !send(event, data) {
				return nil
			}
		}
	}
}
