package main

import (
	"encoding/json"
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

type backupManifest struct {
	App        string   `json:"app"`
	ExportedAt string   `json:"exportedAt"`
	Main       string   `json:"main"`
	Files      []string `json:"files"`
}

// handleBackupExport 导出 nginx.conf + conf.d 下所有配置（含停用文件）为 zip
func handleBackupExport(w http.ResponseWriter, r *http.Request, token string) error {
	mainText := readTextMaybe(cfg.NginxC)
	if mainText == nil {
		return fail("主配置 nginx.conf 不存在，无法导出备份", 404)
	}

	entries := []zipEntry{{Name: "nginx.conf", Data: []byte(*mainText)}}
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
	exported := make([]string, 0)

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
		entries = append(entries, zipEntry{Name: "conf.d/" + entry, Data: data})
		exported = append(exported, entry)
	}

	manifest := backupManifest{
		App:        "fn-nginx",
		ExportedAt: isoNow(),
		Main:       filepath.Base(cfg.NginxC),
		Files:      exported,
	}
	manifestData, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	entries = append(entries, zipEntry{Name: "manifest.json", Data: manifestData})

	zipData := createZip(entries)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename=\"nginx-backup-"+backupStamp()+".zip\"")
	w.Header().Set("Content-Length", itoa(int64(len(zipData))))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(zipData)
	return nil
}

type importClass struct {
	target   string
	name     string
	disabled bool
}

// classifyImportPath 把 zip 内路径归类为 nginx.conf 或 conf.d 下的配置文件（允许带一层顶层目录）
func classifyImportPath(rawPath string) *importClass {
	p := strings.ReplaceAll(rawPath, "\\", "/")
	if strings.HasPrefix(p, "./") {
		p = p[2:]
	} else if strings.HasPrefix(p, "/") {
		p = p[1:]
	}
	lower := strings.ToLower(p)
	idx := strings.LastIndex(lower, "conf.d/")
	if idx > -1 {
		rest := p[idx+7:]
		if rest == "" || strings.Contains(rest, "/") {
			return nil
		}
		if strings.Contains(rest, "..") {
			return nil
		}
		base := stripDisabled(rest)
		if !isConf(base) {
			return nil
		}
		if isReservedConfig(base) {
			return nil
		}
		return &importClass{target: "file", name: base, disabled: isDisabledName(rest)}
	}
	fileName := p
	if i := strings.LastIndex(p, "/"); i >= 0 {
		fileName = p[i+1:]
	}
	if strings.EqualFold(fileName, filepath.Base(cfg.NginxC)) {
		return &importClass{target: "main"}
	}
	return nil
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

// handleBackupImport 导入配置备份：query mode=skip（默认，跳过同名）| overwrite（覆盖同名）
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

	var mainItem *string
	fileItems := make([]importFileItem, 0)
	for _, entry := range entries {
		cls := classifyImportPath(entry.Name)
		if cls == nil {
			continue
		}
		content := string(entry.Data)
		if cls.target == "main" {
			if mainItem == nil {
				c := content
				mainItem = &c
			}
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
		fileItems = append(fileItems, importFileItem{name: cls.name, disabled: cls.disabled, content: content})
	}

	if mainItem == nil && len(fileItems) == 0 {
		return fail("备份文件中没有可导入的配置文件", 400)
	}

	var result backupImportResult
	err = serialized(func() error {
		imported := make([]string, 0)
		skipped := make([]string, 0)
		backups := make([]backupEntry, 0)
		historyOps := make([]func(), 0)

		// 主配置
		if mainItem != nil {
			mainBefore := readTextMaybe(cfg.NginxC)
			if mainBefore != nil && !overwrite {
				skipped = append(skipped, filepath.Base(cfg.NginxC))
			} else {
				backups = append(backups, backupEntry{file: cfg.NginxC, content: mainBefore})
				if err := os.MkdirAll(filepath.Dir(cfg.NginxC), 0o755); err != nil {
					return err
				}
				if err := os.WriteFile(cfg.NginxC, []byte(*mainItem), 0o644); err != nil {
					return err
				}
				imported = append(imported, filepath.Base(cfg.NginxC))
				beforeCopy := mainBefore
				contentCopy := *mainItem
				historyOps = append(historyOps, func() {
					recordHistoryWriteSafe("main", filepath.Base(cfg.NginxC), beforeCopy, &contentCopy, "")
				})
			}
		}

		// conf.d 配置文件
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
