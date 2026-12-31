package main

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// 账号密码认证（无需数据库，凭证存本地 JSON 文件），与 Node 版 utils/auth.js 行为一致：
//   - 凭证文件：AUTH_FILE（默认 <DATA_DIR>/auth.json）
//   - 首次启动自动初始化为 admin / 123456（PBKDF2-SHA512 加盐哈希，不存明文）
//   - 会话使用内存令牌，token 为随机 32 字节 hex，有效期 7 天

const (
	defaultUsername = "admin"
	defaultPassword = "123456"

	pbkdf2Iterations = 120000
	pbkdf2KeyLen     = 64

	sessionTTL = 7 * 24 * 60 * 60 * 1000

	maxLoginFails = 8
	failWindow    = 10 * 60 * 1000
	lockDuration  = 60 * 1000
)

type authRecord struct {
	Username        string `json:"username"`
	Salt            string `json:"salt"`
	Hash            string `json:"hash"`
	UsingDefault    bool   `json:"usingDefault"`
	UpdatedAt       string `json:"updatedAt"`
	hasDefaultField bool
}

type session struct {
	username  string
	createdAt int64
	expiresAt int64
}

type loginFailEntry struct {
	count       int
	firstAt     int64
	lockedUntil int64
}

type authManager struct {
	mu         sync.Mutex
	sessions   map[string]*session
	loginFails map[string]*loginFailEntry
}

var authMgr = &authManager{
	sessions:   make(map[string]*session),
	loginFails: make(map[string]*loginFailEntry),
}

func nowMillis() int64 { return time.Now().UnixMilli() }

func isoNow() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
}

func hashPassword(password, salt string) string {
	// 与 Node crypto.pbkdf2Sync 一致：salt 使用其字符串内容的 UTF-8 字节（并非 hex 解码）
	key, err := pbkdf2.Key(sha512.New, password, []byte(salt), pbkdf2Iterations, pbkdf2KeyLen)
	if err != nil {
		return ""
	}
	return hex.EncodeToString(key)
}

func verifyHash(password string, rec *authRecord) bool {
	expected, err := hex.DecodeString(rec.Hash)
	if err != nil || len(expected) == 0 {
		return false
	}
	actual, err := hex.DecodeString(hashPassword(password, rec.Salt))
	if err != nil || len(actual) != len(expected) {
		return false
	}
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

func isUsingDefault(rec *authRecord) bool {
	if rec.hasDefaultField {
		return rec.UsingDefault
	}
	// 兼容旧凭证文件：没有标记时按默认密码比对
	return verifyHash(defaultPassword, rec)
}

func readAuth() *authRecord {
	raw, err := os.ReadFile(cfg.AuthFile)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("读取账号凭证失败，将重新初始化：%v", err)
		}
		return nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		log.Printf("读取账号凭证失败，将重新初始化：%v", err)
		return nil
	}
	readStr := func(key string) string {
		var s string
		if v, ok := m[key]; ok {
			_ = json.Unmarshal(v, &s)
		}
		return s
	}
	rec := &authRecord{
		Username:  readStr("username"),
		Salt:      readStr("salt"),
		Hash:      readStr("hash"),
		UpdatedAt: readStr("updatedAt"),
	}
	if rec.Username == "" || rec.Salt == "" || rec.Hash == "" {
		return nil
	}
	if v, ok := m["usingDefault"]; ok && string(v) != "null" {
		var b bool
		if json.Unmarshal(v, &b) == nil {
			rec.UsingDefault = b
			rec.hasDefaultField = true
		}
	}
	return rec
}

func writeAuth(rec *authRecord) error {
	dir := filepath.Dir(cfg.AuthFile)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	tmp := cfg.AuthFile + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, cfg.AuthFile); err != nil {
		return err
	}
	_ = os.Chmod(cfg.AuthFile, 0o600)
	return nil
}

func buildRecord(username, password string, usingDefault bool) *authRecord {
	saltBytes := make([]byte, 16)
	_, _ = rand.Read(saltBytes)
	salt := hex.EncodeToString(saltBytes)
	return &authRecord{
		Username:        username,
		Salt:            salt,
		Hash:            hashPassword(password, salt),
		UsingDefault:    usingDefault,
		UpdatedAt:       isoNow(),
		hasDefaultField: true,
	}
}

// ensureInitialized 凭证文件不存在时自动初始化为 admin / 123456
func ensureInitialized() *authRecord {
	authMgr.mu.Lock()
	defer authMgr.mu.Unlock()
	rec := readAuth()
	if rec != nil {
		return rec
	}
	rec = buildRecord(defaultUsername, defaultPassword, true)
	if err := writeAuth(rec); err != nil {
		log.Printf("写入初始账号凭证失败：%v", err)
	}
	return rec
}

func newToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (a *authManager) pruneSessionsLocked() {
	now := nowMillis()
	for token, s := range a.sessions {
		if s == nil || s.expiresAt <= now {
			delete(a.sessions, token)
		}
	}
}

func (a *authManager) pruneLoginFailsLocked() {
	now := nowMillis()
	for key, entry := range a.loginFails {
		if entry == nil {
			delete(a.loginFails, key)
			continue
		}
		if entry.lockedUntil != 0 && entry.lockedUntil > now {
			continue
		}
		if now-entry.firstAt > failWindow {
			delete(a.loginFails, key)
		}
	}
}

func (a *authManager) checkThrottleLocked(key string) error {
	a.pruneLoginFailsLocked()
	entry := a.loginFails[key]
	if entry == nil {
		return nil
	}
	now := nowMillis()
	if entry.lockedUntil != 0 && entry.lockedUntil > now {
		wait := (entry.lockedUntil - now + 999) / 1000
		return fail("登录失败次数过多，请 "+itoa(wait)+" 秒后再试", 429)
	}
	return nil
}

func (a *authManager) recordLoginFailLocked(key string) {
	now := nowMillis()
	entry := a.loginFails[key]
	if entry == nil || now-entry.firstAt > failWindow {
		entry = &loginFailEntry{count: 0, firstAt: now, lockedUntil: 0}
	}
	entry.count++
	if entry.count >= maxLoginFails {
		entry.lockedUntil = now + lockDuration
		entry.count = 0
		entry.firstAt = now
	}
	a.loginFails[key] = entry
}

func (a *authManager) clearLoginFailLocked(key string) {
	delete(a.loginFails, key)
}

type authStatus struct {
	Authenticated bool   `json:"authenticated"`
	Username      string `json:"username"`
	UsingDefault  bool   `json:"usingDefault"`
}

func getAuthStatus(token string) authStatus {
	authMgr.mu.Lock()
	defer authMgr.mu.Unlock()
	rec := ensureInitializedLocked()
	s := (*session)(nil)
	if token != "" {
		s = authMgr.sessions[token]
	}
	now := nowMillis()
	if s == nil || s.expiresAt <= now {
		if token != "" {
			delete(authMgr.sessions, token)
		}
		return authStatus{Authenticated: false, Username: "", UsingDefault: isUsingDefault(rec)}
	}
	return authStatus{Authenticated: true, Username: s.username, UsingDefault: isUsingDefault(rec)}
}

// ensureInitializedLocked 需在持有 authMgr.mu 时调用
func ensureInitializedLocked() *authRecord {
	rec := readAuth()
	if rec != nil {
		return rec
	}
	rec = buildRecord(defaultUsername, defaultPassword, true)
	_ = writeAuth(rec)
	return rec
}

type loginResult struct {
	Token        string `json:"-"`
	Username     string `json:"username"`
	UsingDefault bool   `json:"usingDefault"`
}

func authLogin(username, password, clientKey string) (loginResult, error) {
	authMgr.mu.Lock()
	defer authMgr.mu.Unlock()
	rec := ensureInitializedLocked()
	key := clientKey
	if key == "" {
		key = "local"
	}
	if err := authMgr.checkThrottleLocked(key); err != nil {
		return loginResult{}, err
	}

	nameOK := username == rec.Username
	passOK := verifyHash(password, rec)
	if !nameOK || !passOK {
		authMgr.recordLoginFailLocked(key)
		return loginResult{}, fail("账号或密码错误", 401)
	}

	authMgr.clearLoginFailLocked(key)
	authMgr.pruneSessionsLocked()
	token := newToken()
	now := nowMillis()
	authMgr.sessions[token] = &session{username: rec.Username, createdAt: now, expiresAt: now + sessionTTL}
	return loginResult{Token: token, Username: rec.Username, UsingDefault: isUsingDefault(rec)}, nil
}

func authLogout(token string) {
	if token == "" {
		return
	}
	authMgr.mu.Lock()
	delete(authMgr.sessions, token)
	authMgr.mu.Unlock()
}

type sessionInfo struct {
	token    string
	username string
}

func getSession(token string) *sessionInfo {
	if token == "" {
		return nil
	}
	authMgr.mu.Lock()
	defer authMgr.mu.Unlock()
	s := authMgr.sessions[token]
	if s == nil {
		return nil
	}
	if s.expiresAt <= nowMillis() {
		delete(authMgr.sessions, token)
		return nil
	}
	return &sessionInfo{token: token, username: s.username}
}

var usernameRe = mustCompile(`^[A-Za-z0-9_.-]{1,32}$`)

func validateUsername(raw string) (string, error) {
	value := trimJS(raw)
	if !usernameRe.MatchString(value) {
		return "", fail("账号仅支持 1-32 位字母、数字、点、下划线、短横线", 400)
	}
	return value, nil
}

func validatePassword(raw, label string) (string, error) {
	if label == "" {
		label = "密码"
	}
	if len([]rune(raw)) < 6 {
		return "", fail(label+"至少 6 位", 400)
	}
	if len([]rune(raw)) > 128 {
		return "", fail(label+"过长（最多 128 位）", 400)
	}
	return raw, nil
}

type accountInput struct {
	Username        *string
	CurrentPassword string
	NewPassword     string
}

type accountResult struct {
	Username     string
	UsingDefault bool
}

// updateAccount 修改账号 / 密码：需要提供当前密码确认身份。
// 修改成功后所有会话失效（含当前会话），需要重新登录。
func updateAccount(token string, input accountInput) (accountResult, error) {
	authMgr.mu.Lock()
	defer authMgr.mu.Unlock()
	s := authMgr.sessions[token]
	if token == "" || s == nil || s.expiresAt <= nowMillis() {
		delete(authMgr.sessions, token)
		return accountResult{}, fail("未登录或会话已过期", 401)
	}

	rec := ensureInitializedLocked()
	currentPassword := input.CurrentPassword
	if currentPassword == "" {
		return accountResult{}, fail("请输入当前密码", 400)
	}
	if !verifyHash(currentPassword, rec) {
		return accountResult{}, fail("当前密码错误", 401)
	}

	nextUsername := rec.Username
	if input.Username != nil {
		u, err := validateUsername(*input.Username)
		if err != nil {
			return accountResult{}, err
		}
		nextUsername = u
	}

	rawNewPassword := input.NewPassword
	passwordChanged := rawNewPassword != ""
	if passwordChanged {
		if _, err := validatePassword(rawNewPassword, "新密码"); err != nil {
			return accountResult{}, err
		}
		if rawNewPassword == currentPassword {
			return accountResult{}, fail("新密码不能与当前密码相同", 400)
		}
	}

	if !passwordChanged && nextUsername == rec.Username {
		return accountResult{}, fail("账号信息没有变化", 400)
	}

	var next *authRecord
	if passwordChanged {
		next = buildRecord(nextUsername, rawNewPassword, false)
	} else {
		next = &authRecord{
			Username:        nextUsername,
			Salt:            rec.Salt,
			Hash:            rec.Hash,
			UsingDefault:    isUsingDefault(rec),
			UpdatedAt:       isoNow(),
			hasDefaultField: true,
		}
	}
	if err := writeAuth(next); err != nil {
		return accountResult{}, errors.New("保存账号凭证失败")
	}

	// 凭证变化后所有会话立即失效（包括当前会话），强制使用新凭证重新登录
	authMgr.sessions = make(map[string]*session)

	return accountResult{Username: nextUsername, UsingDefault: isUsingDefault(next)}, nil
}
