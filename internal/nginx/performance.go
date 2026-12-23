package nginx

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

var perfDefaults = []struct{ key, value string }{
	{"worker_processes", "1"},
	{"worker_connections", "512"},
	{"keepalive_timeout", "75"},
	{"gzip", "off"},
	{"gzip_min_length", "20"},
	{"gzip_comp_level", "1"},
	{"client_max_body_size", "1m"},
	{"server_names_hash_bucket_size", "32"},
	{"client_header_buffer_size", "1k"},
	{"client_body_buffer_size", "8k"},
}

type PerfItem struct {
	Key       string `json:"key"`
	Value     string `json:"value"`
	IsDefault bool   `json:"isDefault"`
}

type PerformanceData struct {
	Items []PerfItem `json:"items"`
}

type perfRule struct {
	context string
	pattern *regexp.Regexp
}

var perfRules = map[string]perfRule{
	"worker_processes":              {"main", regexp.MustCompile(`(?i)^(auto|[1-9][0-9]{0,2})$`)},
	"worker_connections":            {"events", regexp.MustCompile(`^[1-9][0-9]{0,6}$`)},
	"keepalive_timeout":             {"http", regexp.MustCompile(`^[1-9][0-9]{0,5}(?:[ \t]+[1-9][0-9]{0,5})?$`)},
	"gzip":                          {"http", regexp.MustCompile(`(?i)^(on|off)$`)},
	"gzip_min_length":               {"http", regexp.MustCompile(`^[0-9]+[kKmM]?$`)},
	"gzip_comp_level":               {"http", regexp.MustCompile(`^[1-9]$`)},
	"client_max_body_size":          {"http", regexp.MustCompile(`^[0-9]+[kKmMgG]?$`)},
	"server_names_hash_bucket_size": {"http", regexp.MustCompile(`^[1-9][0-9]{0,5}$`)},
	"client_header_buffer_size":     {"http", regexp.MustCompile(`^[0-9]+[kKmM]?$`)},
	"client_body_buffer_size":       {"http", regexp.MustCompile(`^[0-9]+[kKmM]?$`)},
}

func findDirective(text, key string) string {
	re := regexp.MustCompile(`(?m)^[ \t]*` + regexp.QuoteMeta(key) + `[ \t]+([^;{]+)`)
	if m := re.FindStringSubmatch(text); len(m) > 1 {
		return strings.Join(strings.Fields(m[1]), " ")
	}
	return ""
}

func (c *Controller) readMainConfig() string {
	data, err := os.ReadFile(c.cfg.NginxC)
	if err != nil {
		return ""
	}
	return string(data)
}

func (c *Controller) Performance() PerformanceData {
	text := c.readMainConfig()
	items := make([]PerfItem, 0, len(perfDefaults))
	for _, d := range perfDefaults {
		v := findDirective(text, d.key)
		items = append(items, PerfItem{
			Key:       d.key,
			Value:     v,
			IsDefault: v == "",
		})
		if v == "" {
			items[len(items)-1].Value = d.value
		}
	}
	return PerformanceData{Items: items}
}

type topBlock struct {
	name  string
	start int
	open  int
}

// scanTopBlocks 扫描顶层块（跳过注释与引号内容）。
func scanTopBlocks(text string) []topBlock {
	var blocks []topBlock
	runes := []rune(text)
	depth := 0
	word := ""
	wordStart := -1
	inComment := false
	quote := rune(0)
	for i := 0; i < len(runes); i++ {
		ch := runes[i]
		if inComment {
			if ch == '\n' {
				inComment = false
			}
			continue
		}
		if quote != 0 {
			if ch == '\\' {
				i++
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '#' {
			inComment = true
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			continue
		}
		if depth == 0 {
			if unicode.IsLetter(ch) || unicode.IsDigit(ch) || ch == '_' {
				if word == "" {
					wordStart = i
				}
				word += string(ch)
				continue
			}
			if ch == '{' {
				if word != "" {
					blocks = append(blocks, topBlock{name: word, start: wordStart, open: i})
				}
				depth++
				word = ""
				continue
			}
			if ch == '}' {
				word = ""
				continue
			}
			if ch == ';' {
				word = ""
				continue
			}
			if unicode.IsSpace(ch) {
				continue
			}
			word = ""
			continue
		}
		if ch == '{' {
			depth++
		} else if ch == '}' {
			depth--
		}
	}
	return blocks
}

func replaceDirective(text, key, value string) (string, bool) {
	re := regexp.MustCompile(`(?m)^([ \t]*` + regexp.QuoteMeta(key) + `[ \t]+)[^;\n]*;`)
	if !re.MatchString(text) {
		return text, false
	}
	return re.ReplaceAllStringFunc(text, func(match string) string {
		sub := re.FindStringSubmatch(match)
		return sub[1] + value + ";"
	}), true
}

func insertDirective(text, context, key, value string) (string, bool) {
	blocks := scanTopBlocks(text)
	runes := []rune(text)
	line := key + " " + value + ";"
	if context == "main" {
		var anchor *topBlock
		for i := range blocks {
			b := &blocks[i]
			if b.name == "events" || b.name == "http" || b.name == "stream" {
				anchor = b
				break
			}
		}
		if anchor != nil {
			return string(runes[:anchor.start]) + line + "\n\n" + string(runes[anchor.start:]), true
		}
		return line + "\n\n" + text, true
	}
	for _, b := range blocks {
		if b.name == context {
			return string(runes[:b.open+1]) + "\n    " + line + string(runes[b.open+1:]), true
		}
	}
	return "", false
}

// UpdatePerformance 校验并更新主配置中的性能参数，同时记录历史。
func (c *Controller) UpdatePerformance(values map[string]any) (PerformanceData, error) {
	if len(values) == 0 {
		return PerformanceData{}, fail(400, "请求体缺少 values 对象或为空")
	}
	text := c.readMainConfig()
	if text == "" {
		return PerformanceData{}, fail(500, "无法读取主配置："+c.cfg.NginxC)
	}
	original := text
	// 参数按固定顺序处理，避免 map 遍历顺序影响结果
	for _, d := range perfDefaults {
		raw, ok := values[d.key]
		if !ok {
			continue
		}
		rule, exists := perfRules[d.key]
		if !exists {
			return PerformanceData{}, fail(400, "不支持的参数："+d.key)
		}
		val := strings.TrimSpace(fmt.Sprint(raw))
		if !rule.pattern.MatchString(val) {
			return PerformanceData{}, fail(400, d.key+" 取值不合法："+val)
		}
		var replaced bool
		text, replaced = replaceDirective(text, d.key, val)
		if !replaced {
			next, ok := insertDirective(text, rule.context, d.key, val)
			if !ok {
				return PerformanceData{}, fail(400, "未找到 "+rule.context+" 配置块，无法写入 "+d.key)
			}
			text = next
		}
	}
	for k := range values {
		if _, ok := perfRules[k]; !ok {
			return PerformanceData{}, fail(400, "不支持的参数："+k)
		}
	}
	if ok, msg := BasicCheck(text); !ok {
		return PerformanceData{}, fail(422, "配置语法错误："+msg)
	}
	if err := os.MkdirAll(filepath.Dir(c.cfg.NginxC), 0755); err != nil {
		return PerformanceData{}, err
	}
	if err := os.WriteFile(c.cfg.NginxC, []byte(text), 0644); err != nil {
		return PerformanceData{}, err
	}
	if c.hist != nil {
		if _, err := c.hist.RecordWrite("main", filepath.Base(c.cfg.NginxC), &original, &text, "performance"); err != nil {
			fmt.Fprintln(os.Stderr, "记录性能修改历史失败", err)
		}
	}
	return c.Performance(), nil
}
