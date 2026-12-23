package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	pbkdf2Iterations = 120000
	pbkdf2KeyLen     = 64
)

type credential struct {
	Username string `json:"username"`
	Salt     string `json:"salt"`
	Hash     string `json:"hash"`
}

type session struct {
	Username  string
	CreatedAt time.Time
}

// HTTPError 携带前端需要的 HTTP 状态码与提示信息。
type HTTPError struct {
	Status  int
	Message string
}

func (e *HTTPError) Error() string { return e.Message }

func fail(status int, msg string) error {
	return &HTTPError{Status: status, Message: msg}
}

// Authenticator 管理文件凭证与内存会话。
type Authenticator struct {
	mu       sync.RWMutex
	file     string
	sessions map[string]session
}

func New(authFile string) *Authenticator {
	return &Authenticator{file: authFile, sessions: make(map[string]session)}
}

// pbkdf2SHA512 使用标准库实现 RFC 2898，与 Node crypto.pbkdf2Sync(..., 'sha512') 完全兼容。
func pbkdf2SHA512(password, salt []byte, iter, keyLen int) []byte {
	const hLen = sha512.Size
	blocks := (keyLen + hLen - 1) / hLen
	dk := make([]byte, 0, blocks*hLen)
	for block := 1; block <= blocks; block++ {
		mac := hmac.New(sha512.New, password)
		mac.Write(salt)
		mac.Write([]byte{byte(block >> 24), byte(block >> 16), byte(block >> 8), byte(block)})
		u := mac.Sum(nil)
		t := make([]byte, len(u))
		copy(t, u)
		for i := 1; i < iter; i++ {
			mac = hmac.New(sha512.New, password)
			mac.Write(u)
			u = mac.Sum(nil)
			for j := range t {
				t[j] ^= u[j]
			}
		}
		dk = append(dk, t...)
	}
	return dk[:keyLen]
}

func hashPassword(password, salt string) string {
	// 与 Node 版一致：salt 的十六进制字符串本身作为字节参与计算
	sum := pbkdf2SHA512([]byte(password), []byte(salt), pbkdf2Iterations, pbkdf2KeyLen)
	return hex.EncodeToString(sum)
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func (a *Authenticator) readAuth() (*credential, error) {
	raw, err := os.ReadFile(a.file)
	if err != nil {
		return nil, err
	}
	var c credential
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, err
	}
	if c.Username == "" || c.Salt == "" || c.Hash == "" {
		return nil, errors.New("invalid credential file")
	}
	return &c, nil
}

func (a *Authenticator) writeAuth(c credential) error {
	dir := filepath.Dir(a.file)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := a.file + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, a.file)
}

// IsInitialized 判断凭证文件是否存在且有效。
func (a *Authenticator) IsInitialized() bool {
	_, err := a.readAuth()
	return err == nil
}

func (a *Authenticator) verify(username, password string) bool {
	c, err := a.readAuth()
	if err != nil {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(username), []byte(c.Username)) != 1 {
		return false
	}
	got, err := hex.DecodeString(hashPassword(password, c.Salt))
	if err != nil {
		return false
	}
	want, err := hex.DecodeString(c.Hash)
	if err != nil || len(got) != len(want) {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

// Setup 首次设置账号密码。
func (a *Authenticator) Setup(username, password string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.IsInitialized() {
		return "", fail(409, "已经初始化过账号，无法重复设置")
	}
	salt, err := randomHex(16)
	if err != nil {
		return "", err
	}
	c := credential{
		Username: username,
		Salt:     salt,
		Hash:     hashPassword(password, salt),
	}
	if err := a.writeAuth(c); err != nil {
		return "", err
	}
	return username, nil
}

// Login 校验账号密码并签发会话 token。
func (a *Authenticator) Login(username, password string) (string, string, error) {
	a.mu.RLock()
	ok := a.verify(username, password)
	a.mu.RUnlock()
	if !ok {
		return "", "", fail(401, "账号或密码错误")
	}
	token, err := randomHex(32)
	if err != nil {
		return "", "", err
	}
	a.mu.Lock()
	a.sessions[token] = session{Username: username, CreatedAt: time.Now()}
	a.mu.Unlock()
	return token, username, nil
}

// Logout 销毁单个会话。
func (a *Authenticator) Logout(token string) {
	if token == "" {
		return
	}
	a.mu.Lock()
	delete(a.sessions, token)
	a.mu.Unlock()
}

// LogoutAll 销毁指定用户的全部会话（修改密码后调用）。
func (a *Authenticator) LogoutAll(username string) {
	a.mu.Lock()
	for token, s := range a.sessions {
		if s.Username == username {
			delete(a.sessions, token)
		}
	}
	a.mu.Unlock()
}

// ChangePassword 修改密码。
func (a *Authenticator) ChangePassword(username, oldPassword, newPassword string) error {
	if !a.verify(username, oldPassword) {
		return fail(401, "原密码错误")
	}
	salt, err := randomHex(16)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.writeAuth(credential{
		Username: username,
		Salt:     salt,
		Hash:     hashPassword(newPassword, salt),
	})
}

// IsValidToken 判断 token 是否对应有效会话。
func (a *Authenticator) IsValidToken(token string) bool {
	if token == "" {
		return false
	}
	a.mu.RLock()
	_, ok := a.sessions[token]
	a.mu.RUnlock()
	return ok
}

// UsernameOf 返回 token 对应的用户名。
func (a *Authenticator) UsernameOf(token string) string {
	if token == "" {
		return ""
	}
	a.mu.RLock()
	s, ok := a.sessions[token]
	a.mu.RUnlock()
	if !ok {
		return ""
	}
	return s.Username
}
