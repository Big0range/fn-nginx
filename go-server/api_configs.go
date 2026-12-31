package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
)

const disabledSuffix = ".disabled"

var confNameRe = mustCompile(`(?i)^[A-Za-z0-9_][A-Za-z0-9._-]{0,120}\.conf$`)
var disabledNameRe = mustCompile(`(?i)\.conf\.disabled$`)

// 配置写入串行化，避免校验与回滚期间被并发写覆盖
var writeMu sync.Mutex

func serialized(fn func() error) error {
	writeMu.Lock()
	defer writeMu.Unlock()
	return fn()
}

// isDisabledName 停用态文件名：xxx.conf.disabled，nginx 的 include conf.d/*.conf 不会加载它
func isDisabledName(name string) bool {
	return disabledNameRe.MatchString(name)
}

func stripDisabled(raw string) string {
	if isDisabledName(raw) {
		return raw[:len(raw)-len(disabledSuffix)]
	}
	return raw
}

// checkName 对外统一使用基础名（xxx.conf），无论当前是启用还是停用状态
func checkName(raw string) (string, error) {
	name := stripDisabled(raw)
	if !confNameRe.MatchString(name) || strings.Contains(name, "..") {
		return "", fail("非法的配置文件名："+raw, 400)
	}
	return name, nil
}

func isConf(name string) bool {
	return len(name) > 0 && name[0] != '.' && strings.HasSuffix(strings.ToLower(name), ".conf")
}

func notFound(name string) error {
	return fail("配置文件不存在："+name, 404)
}

func checkEditableName(raw string) (string, error) {
	name, err := checkName(raw)
	if err != nil {
		return "", err
	}
	if isReservedConfig(name) {
		return "", fail("内置配置文件不允许查看或修改："+name, 403)
	}
	return name, nil
}

// resolveConfigFile 解析配置文件的磁盘位置：优先启用态，其次停用态
func resolveConfigFile(name string) (file string, enabled bool, ok bool) {
	enabledFile := filepath.Join(cfg.NginxD, name)
	disabledFile := filepath.Join(cfg.NginxD, name+disabledSuffix)
	if isFileExists(enabledFile) {
		return enabledFile, true, true
	}
	if isFileExists(disabledFile) {
		return disabledFile, false, true
	}
	return "", false, false
}

// readContent 只接受字符串 content，避免请求体异常时把文件清空
func readContentField(body map[string]json.RawMessage) (string, error) {
	raw, ok := body["content"]
	if !ok {
		return "", fail("请求体缺少 content 字段", 400)
	}
	s, ok := rawToStrictString(raw)
	if !ok {
		return "", fail("请求体缺少 content 字段", 400)
	}
	return s, nil
}

type checkedResult struct {
	checked bool
	output  string
}

/**
 * 保存前语法校验：
 *  1. 跨平台基础检查（引号 / 花括号配对）
 *  2. Linux 下写入候选内容后执行 nginx -t；失败则回滚原文件并抛 422
 */
func writeConfigWithCheck(file, content string) (checkedResult, error) {
	if okBasic, message := basicCheck(content); !okBasic {
		return checkedResult{}, fail("配置语法错误："+message, 422)
	}

	var original *string
	if data, err := os.ReadFile(file); err == nil {
		s := string(data)
		original = &s
	} else if !os.IsNotExist(err) {
		return checkedResult{}, err
	}

	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		return checkedResult{}, err
	}

	if !canTest() {
		output := "找不到 nginx 可执行文件，已跳过 nginx -t"
		if uiIsWin {
			output = "Windows 环境无法执行 nginx -t，仅完成基础语法检查"
		}
		return checkedResult{checked: false, output: output}, nil
	}

	checked, output, err := testConfig()
	if err != nil {
		// 校验失败：恢复原文件（新建文件则删除）
		if original != nil {
			if werr := os.WriteFile(file, []byte(*original), 0o644); werr != nil {
				logError("回滚配置失败", werr)
			}
		} else {
			if rerr := os.Remove(file); rerr != nil && !os.IsNotExist(rerr) {
				logError("回滚配置失败", rerr)
			}
		}
		return checkedResult{}, fail("配置语法校验失败，未保存："+err.Error(), 422)
	}
	return checkedResult{checked: checked, output: output}, nil
}

func handleVersion(w http.ResponseWriter, r *http.Request, token string) error {
	version := os.Getenv("TRIM_APPVER")
	if version == "" {
		version = "dev"
	}
	writeJSON(w, http.StatusOK, map[string]string{"version": version})
	return nil
}

type configItem struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Mtime   string `json:"mtime"`
	Enabled bool   `json:"enabled"`
}

type mainConfigMeta struct {
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	Mtime string `json:"mtime"`
}

func mtimeISO(st os.FileInfo) string {
	return st.ModTime().UTC().Format("2006-01-02T15:04:05.000Z")
}

// handleConfigList 列出 conf.d 下的配置文件（含停用态，统一用基础名 + enabled 标识）
func handleConfigList(w http.ResponseWriter, r *http.Request, token string) error {
	dir := cfg.NginxD
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}

	byName := make(map[string]configItem)
	for _, ent := range entries {
		entry := ent.Name()
		var base string
		var enabled bool
		if isConf(entry) {
			base = entry
			enabled = true
		} else if isDisabledName(entry) {
			base = stripDisabled(entry)
			if !isConf(base) {
				continue
			}
			enabled = false
		} else {
			continue
		}
		if isReservedConfig(base) {
			continue
		}
		// 同名启用态优先，忽略异常的重复停用文件
		if existing, ok := byName[base]; ok && (existing.Enabled || !enabled) {
			continue
		}
		st, err := os.Stat(filepath.Join(dir, entry))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		if st.IsDir() {
			continue
		}
		byName[base] = configItem{
			Name:    base,
			Size:    st.Size(),
			Mtime:   mtimeISO(st),
			Enabled: enabled,
		}
	}

	files := make([]configItem, 0, len(byName))
	for _, item := range byName {
		files = append(files, item)
	}
	sort.SliceStable(files, func(i, j int) bool {
		return cmpLocale(files[i].Name, files[j].Name) < 0
	})

	// 主配置 nginx.conf 单独返回，供页面置顶展示
	var main *mainConfigMeta
	if st, err := os.Stat(cfg.NginxC); err == nil && !st.IsDir() {
		main = &mainConfigMeta{
			Name:  filepath.Base(cfg.NginxC),
			Size:  st.Size(),
			Mtime: mtimeISO(st),
		}
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{"files": files, "main": main})
	return nil
}

func handleConfigGet(w http.ResponseWriter, r *http.Request, token, rawName string) error {
	name, err := checkEditableName(rawName)
	if err != nil {
		return err
	}
	file, enabled, ok := resolveConfigFile(name)
	if !ok {
		return notFound(name)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		if os.IsNotExist(err) {
			return notFound(name)
		}
		return err
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"name":    name,
		"content": string(data),
		"enabled": enabled,
	})
	return nil
}

type writeResult struct {
	checked bool
	output  string
}

func handleConfigPut(w http.ResponseWriter, r *http.Request, token, rawName string) error {
	name, err := checkEditableName(rawName)
	if err != nil {
		return err
	}
	content, err := readContentField(readJSONMap(r.Body, maxJSONBody))
	if err != nil {
		return err
	}
	dir := cfg.NginxD

	var result writeResult
	err = serialized(func() error {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		// 已存在的停用文件保持停用状态写入，新文件默认启用
		file := filepath.Join(dir, name)
		if resolvedFile, _, ok := resolveConfigFile(name); ok {
			file = resolvedFile
		}
		before := readTextMaybe(file)
		checked, err := writeConfigWithCheck(file, content)
		if err != nil {
			return err
		}
		recordHistoryWriteSafe("file", name, before, &content, "")
		result = writeResult{checked: checked.checked, output: checked.output}
		return nil
	})
	if err != nil {
		return err
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":      true,
		"name":    name,
		"size":    len([]byte(content)),
		"checked": result.checked,
		"output":  result.output,
	})
	return nil
}

func handleConfigDelete(w http.ResponseWriter, r *http.Request, token, rawName string) error {
	name, err := checkEditableName(rawName)
	if err != nil {
		return err
	}
	err = serialized(func() error {
		file, _, ok := resolveConfigFile(name)
		if !ok {
			return notFound(name)
		}
		content := readTextMaybe(file)
		if content == nil {
			return notFound(name)
		}
		if err := os.Remove(file); err != nil {
			return err
		}
		recordHistoryDelete("file", name, content)
		return nil
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "name": name})
	return nil
}

func handleConfigToggle(w http.ResponseWriter, r *http.Request, token, rawName string) error {
	name, err := checkEditableName(rawName)
	if err != nil {
		return err
	}
	body := readJSONMap(r.Body, maxJSONBody)
	wantRaw, exists := body["enabled"]
	want, okBool := rawToBool(wantRaw)
	if !exists || !okBool {
		return fail("请求体缺少 enabled 布尔字段", 400)
	}

	var resultEnabled, resultChanged bool
	err = serialized(func() error {
		file, enabled, ok := resolveConfigFile(name)
		if !ok {
			return notFound(name)
		}
		if enabled == want {
			resultEnabled = want
			resultChanged = false
			return nil
		}

		target := filepath.Join(cfg.NginxD, name)
		if !want {
			target += disabledSuffix
		}
		if isFileExists(target) {
			return fail("目标配置文件已存在："+filepath.Base(target), 409)
		}

		if err := os.Rename(file, target); err != nil {
			return err
		}

		if canTest() {
			if _, _, terr := testConfig(); terr != nil {
				// 校验失败：恢复原状态
				if rerr := os.Rename(target, file); rerr != nil {
					logError("回滚配置文件状态失败", rerr)
				}
				action := "启用"
				if !want {
					action = "停用"
				}
				return fail(action+"后配置语法校验失败，已恢复原状态："+terr.Error(), 422)
			}
		}

		resultEnabled = want
		resultChanged = true
		return nil
	})
	if err != nil {
		return err
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":      true,
		"name":    name,
		"enabled": resultEnabled,
		"changed": resultChanged,
	})
	return nil
}

// renameConfig 重命名配置文件：与写入/删除共用串行锁，仅改文件名不改内容，迁移历史记录
// 停用态文件（xxx.conf.disabled）改名后保持停用状态
func renameConfig(oldName, newName string) error {
	caseInsensitive := runtime.GOOS == "windows" || runtime.GOOS == "darwin"

	return serialized(func() error {
		// 源文件必须存在（启用态或停用态）
		oldFile, oldEnabled, ok := resolveConfigFile(oldName)
		if !ok {
			return notFound(oldName)
		}
		oldEntry := filepath.Base(oldFile)
		newFile := filepath.Join(cfg.NginxD, newName)
		if !oldEnabled {
			newFile += disabledSuffix
		}

		// 目标文件不可已存在；大小写不敏感平台排除自身，以支持仅修改大小写
		if err := os.MkdirAll(cfg.NginxD, 0o755); err != nil {
			return err
		}
		entries, err := os.ReadDir(cfg.NginxD)
		if err != nil {
			return err
		}
		for _, ent := range entries {
			entry := ent.Name()
			if entry == oldEntry {
				continue
			}
			entryBase := stripDisabled(entry)
			clash := entryBase == newName
			if caseInsensitive {
				clash = strings.EqualFold(entryBase, newName)
			}
			if clash {
				return fail("目标配置文件已存在："+newName, 409)
			}
		}

		if err := os.Rename(oldFile, newFile); err != nil {
			return err
		}
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					logError("迁移配置历史失败", rec)
				}
			}()
			renameHistory("file", oldName, newName)
		}()
		return nil
	})
}

func readNewName(body map[string]json.RawMessage) (string, error) {
	var raw json.RawMessage
	found := false
	if v, ok := body["newName"]; ok && !rawIsNull(v) {
		raw = v
		found = true
	} else if v, ok := body["name"]; ok && !rawIsNull(v) {
		raw = v
		found = true
	}
	if !found {
		return "", fail("请求体缺少 newName 字段", 400)
	}
	value := trimJS(rawStringValue(raw))
	if value == "" {
		return "", fail("请求体缺少 newName 字段", 400)
	}
	return checkEditableName(value)
}

func handleConfigRename(w http.ResponseWriter, r *http.Request, token, rawOldName string) error {
	oldName, err := checkEditableName(rawOldName)
	if err != nil {
		return err
	}
	newName, err := readNewName(readJSONMap(r.Body, maxJSONBody))
	if err != nil {
		return err
	}
	if oldName == newName {
		return fail("新文件名与原文件名相同："+oldName, 400)
	}
	if err := renameConfig(oldName, newName); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "name": newName, "oldName": oldName})
	return nil
}

func handleMainConfigGet(w http.ResponseWriter, r *http.Request, token string) error {
	data, err := os.ReadFile(cfg.NginxC)
	if err != nil {
		if os.IsNotExist(err) {
			return notFound("nginx.conf")
		}
		return err
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"name":    filepath.Base(cfg.NginxC),
		"content": string(data),
	})
	return nil
}

func handleMainConfigPut(w http.ResponseWriter, r *http.Request, token string) error {
	content, err := readContentField(readJSONMap(r.Body, maxJSONBody))
	if err != nil {
		return err
	}
	var result writeResult
	err = serialized(func() error {
		if err := os.MkdirAll(filepath.Dir(cfg.NginxC), 0o755); err != nil {
			return err
		}
		before := readTextMaybe(cfg.NginxC)
		checked, err := writeConfigWithCheck(cfg.NginxC, content)
		if err != nil {
			return err
		}
		recordHistoryWriteSafe("main", filepath.Base(cfg.NginxC), before, &content, "")
		result = writeResult{checked: checked.checked, output: checked.output}
		return nil
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":      true,
		"name":    filepath.Base(cfg.NginxC),
		"size":    len([]byte(content)),
		"checked": result.checked,
		"output":  result.output,
	})
	return nil
}
