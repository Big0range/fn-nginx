package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const backupImportLimit = 10 * 1024 * 1024

func backupStamp() string {
	return time.Now().Format("20060102-150405")
}

// handleBackupExport 只导出 conf.d 下的配置文件（含停用文件）为 zip
func handleBackupExport(w http.ResponseWriter, r *http.Request, token string) error {
	dir := cfg.NginxD
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	dirEntries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(dirEntries))
	for _, e := range dirEntries {
		names = append(names, e.Name())
	}
	sort.Strings(names)

	entries := make([]zipEntry, 0, len(names))
	for _, entry := range names {
		var base string
		if isConf(entry) {
			base = entry
		} else if isDisabledName(entry) && isConf(stripDisabled(entry)) {
			base = stripDisabled(entry)
		} else {
			continue
		}
		if isReservedConfig(base) {
			continue
		}
		st, err := os.Stat(filepath.Join(dir, entry))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		if !st.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		entries = append(entries, zipEntry{Name: entry, Data: data})
	}

	zipData := createZip(entries)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename=\"nginx-confd-"+backupStamp()+".zip\"")
	w.Header().Set("Content-Length", itoa(int64(len(zipData))))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(zipData)
	return nil
}

type importClass struct {
	name     string
	disabled bool
}

// classifyImportPath 只把 zip 内的 conf.d 配置文件归类出来：
// 支持 "conf.d/xxx.conf"、带一层顶层目录的 "xxx/conf.d/xxx.conf"，以及 zip 根目录下直接的 "xxx.conf"。
func classifyImportPath(rawPath string) *importClass {
	p := strings.ReplaceAll(rawPath, "\\", "/")
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimPrefix(p, "/")
	if p == "" || strings.HasSuffix(p, "/") {
		return nil
	}
	lower := strings.ToLower(p)
	// 跳过 macOS 打包附带的元数据
	if strings.HasPrefix(lower, "__macosx/") || strings.Contains(lower, "/__macosx/") {
		return nil
	}
	rest := ""
	if idx := strings.LastIndex(lower, "conf.d/"); idx > -1 {
		rest = p[idx+len("conf.d/"):]
	} else if !strings.Contains(p, "/") {
		rest = p
	} else {
		return nil
	}
	if rest == "" || strings.Contains(rest, "/") || strings.Contains(rest, "..") {
		return nil
	}
	base := stripDisabled(rest)
	if !isConf(base) || !confNameRe.MatchString(base) {
		return nil
	}
	if isReservedConfig(base) || strings.EqualFold(base, filepath.Base(cfg.NginxC)) {
		return nil
	}
	return &importClass{name: base, disabled: isDisabledName(rest)}
}

func readRawBodyLimited(r *http.Request, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fail("备份文件过大（上限 10MB）", 413)
	}
	return data, nil
}

type importFileItem struct {
	name     string
	disabled bool
	content  string
}

type backupEntry struct {
	file    string
	content *string
}

type backupImportResult struct {
	imported []string
	skipped  []string
	checked  bool
	output   string
}

// handleBackupImport 导入 conf.d 配置备份：query mode=skip（默认，跳过同名）| overwrite（覆盖同名）
func handleBackupImport(w http.ResponseWriter, r *http.Request, token string) error {
	mode := strings.ToLower(queryValue(r, "mode"))
	overwrite := mode == "overwrite"

	raw, err := readRawBodyLimited(r, backupImportLimit)
	if err != nil {
		return err
	}
	if len(raw) == 0 {
		return fail("请求体为空，请上传 zip 备份文件", 400)
	}

	entries, err := readZip(raw)
	if err != nil {
		return fail("无法解析备份文件："+err.Error(), 400)
	}

	fileItems := make([]importFileItem, 0)
	for _, entry := range entries {
		cls := classifyImportPath(entry.Name)
		if cls == nil {
			continue
		}
		dup := false
		for _, f := range fileItems {
			if f.name == cls.name {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		fileItems = append(fileItems, importFileItem{name: cls.name, disabled: cls.disabled, content: string(entry.Data)})
	}

	if len(fileItems) == 0 {
		return fail("压缩包中没有可导入的 conf.d 配置文件（需为 .conf 或 .conf.disabled）", 400)
	}

	var result backupImportResult
	err = serialized(func() error {
		imported := make([]string, 0)
		skipped := make([]string, 0)
		backups := make([]backupEntry, 0)
		historyOps := make([]func(), 0)

		if err := os.MkdirAll(cfg.NginxD, 0o755); err != nil {
			return err
		}
		for _, item := range fileItems {
			enabledFile := filepath.Join(cfg.NginxD, item.name)
			disabledFile := enabledFile + disabledSuffix
			curEnabled := readTextMaybe(enabledFile)
			curDisabled := readTextMaybe(disabledFile)
			exists := curEnabled != nil || curDisabled != nil

			if exists && !overwrite {
				skipped = append(skipped, item.name)
				continue
			}

			targetFile := enabledFile
			otherFile := disabledFile
			var targetContent *string = curEnabled
			var otherContent *string = curDisabled
			var before *string = curEnabled
			if item.disabled {
				targetFile = disabledFile
				otherFile = enabledFile
				targetContent = curDisabled
				otherContent = curEnabled
			}
			if before == nil {
				before = curDisabled
			}

			backups = append(backups, backupEntry{file: targetFile, content: targetContent})
			if otherContent != nil {
				backups = append(backups, backupEntry{file: otherFile, content: otherContent})
			}

			if otherContent != nil {
				_ = os.Remove(otherFile)
			}
			if err := os.WriteFile(targetFile, []byte(item.content), 0o644); err != nil {
				return err
			}
			imported = append(imported, item.name)

			nameCopy := item.name
			beforeCopy := before
			contentCopy := item.content
			historyOps = append(historyOps, func() {
				recordHistoryWriteSafe("file", nameCopy, beforeCopy, &contentCopy, "")
			})
		}

		checked := false
		output := ""
		if len(imported) > 0 && canTest() {
			c, out, terr := testConfig()
			if terr != nil {
				// 校验失败：按逆序回滚全部写入
				for i := len(backups) - 1; i >= 0; i-- {
					bk := backups[i]
					if bk.content == nil {
						_ = os.Remove(bk.file)
					} else {
						if werr := os.WriteFile(bk.file, []byte(*bk.content), 0o644); werr != nil {
							logError("回滚导入配置失败", werr)
						}
					}
				}
				return fail("导入后配置语法校验失败，已回滚："+terr.Error(), 422)
			}
			checked = c
			output = out
		}

		for _, op := range historyOps {
			op()
		}

		result = backupImportResult{imported: imported, skipped: skipped, checked: checked, output: output}
		return nil
	})
	if err != nil {
		return err
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":       true,
		"imported": result.imported,
		"skipped":  result.skipped,
		"checked":  result.checked,
		"output":   result.output,
	})
	return nil
}
