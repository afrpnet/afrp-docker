package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	panelAuthFileName   = "web_auth.json"
	panelSessionCookie  = "afrp_panel"
	panelAuthFailWindow = 15 * time.Minute
	panelAuthMaxFails   = 10
)

// panelCredential 面板自身的访问口令，与 frpc 客户端密钥是两回事
type panelCredential struct {
	User     string `json:"user"`
	Password string `json:"password"`
}

type authFail struct {
	count int
	first time.Time
}

// panelAuth 面板访问鉴权：HTTP Basic + 会话 Cookie + 令牌头，三种方式任一通过即可
type panelAuth struct {
	user     string
	password string
	key      []byte
	mu       sync.Mutex
	fails    map[string]*authFail
}

// panelAuthPath 凭据文件路径，与配置同目录，容器重建后依然保留
func panelAuthPath() string {
	return filepath.Join(configDir, panelAuthFileName)
}

// resolvePanelCredential 依次取环境变量、凭据文件；都没有就随机生成一份并落盘
func resolvePanelCredential() (panelCredential, bool, error) {
	cred := panelCredential{}
	if data, err := os.ReadFile(panelAuthPath()); err == nil {
		var saved panelCredential
		if json.Unmarshal(data, &saved) == nil {
			cred = saved
		}
	}
	if u := strings.TrimSpace(os.Getenv("AFRP_WEB_USER")); u != "" {
		cred.User = u
	}
	if p := os.Getenv("AFRP_WEB_PASSWORD"); p != "" {
		cred.Password = p
	}
	if cred.User == "" {
		cred.User = "admin"
	}
	if cred.Password != "" {
		return cred, false, nil
	}

	cred.Password = randomPanelSecret(24)
	data, err := json.MarshalIndent(cred, "", "  ")
	if err != nil {
		return cred, false, err
	}
	if err := os.WriteFile(panelAuthPath(), data, 0600); err != nil {
		return cred, false, fmt.Errorf("写入面板凭据文件失败: %w", err)
	}
	return cred, true, nil
}

func newPanelAuth(cred panelCredential) *panelAuth {
	key := make([]byte, 32)
	rand.Read(key)
	return &panelAuth{
		user:     cred.User,
		password: cred.Password,
		key:      key,
		fails:    map[string]*authFail{},
	}
}

// sessionToken 会话 Cookie 的值：进程内随机密钥的 HMAC，进程重启即失效
func (a *panelAuth) sessionToken() string {
	m := hmac.New(sha256.New, a.key)
	m.Write([]byte("afrp-panel-session"))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (a *panelAuth) match(user, pass string) bool {
	if subtle.ConstantTimeCompare([]byte(user), []byte(a.user)) != 1 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(pass), []byte(a.password)) == 1
}

func (a *panelAuth) cookieValid(r *http.Request) bool {
	c, err := r.Cookie(panelSessionCookie)
	if err != nil || c.Value == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(a.sessionToken())) == 1
}

func (a *panelAuth) setSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     panelSessionCookie,
		Value:    a.sessionToken(),
		Path:     "/",
		MaxAge:   7 * 24 * 3600,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

// blocked 判断该来源是否因连续失败被临时锁定
func (a *panelAuth) blocked(ip string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	f, ok := a.fails[ip]
	if !ok {
		return false
	}
	if time.Since(f.first) > panelAuthFailWindow {
		delete(a.fails, ip)
		return false
	}
	return f.count >= panelAuthMaxFails
}

func (a *panelAuth) recordFail(ip string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	f, ok := a.fails[ip]
	if !ok || time.Since(f.first) > panelAuthFailWindow {
		a.fails[ip] = &authFail{count: 1, first: time.Now()}
		return
	}
	f.count++
}

// middleware 拦截所有请求，未通过鉴权一律拒绝
func (a *panelAuth) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.cookieValid(r) {
			next.ServeHTTP(w, r)
			return
		}
		if user, pass, ok := r.BasicAuth(); ok && a.match(user, pass) {
			a.setSessionCookie(w)
			next.ServeHTTP(w, r)
			return
		}
		// 脚本调用可以用令牌头，避免依赖浏览器的 Basic 缓存
		if tok := r.Header.Get("X-AFRP-Token"); tok != "" &&
			subtle.ConstantTimeCompare([]byte(tok), []byte(a.password)) == 1 {
			next.ServeHTTP(w, r)
			return
		}

		ip := clientIP(r)
		if a.blocked(ip) {
			w.Header().Set("Retry-After", "900")
			http.Error(w, "登录失败次数过多，请稍后再试", 429)
			return
		}
		a.recordFail(ip)
		log.Printf("面板鉴权失败: %s %s", ip, r.URL.Path)
		// 拖慢暴力破解
		time.Sleep(300 * time.Millisecond)
		w.Header().Set("WWW-Authenticate", `Basic realm="AFRP Web UI", charset="UTF-8"`)
		http.Error(w, "需要登录", 401)
	})
}

// clientIP 取来访来源，优先用反向代理传来的真实 IP
func clientIP(r *http.Request) string {
	if v := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); v != "" {
		if i := strings.Index(v, ","); i > 0 {
			v = v[:i]
		}
		if ip := strings.TrimSpace(v); ip != "" {
			return ip
		}
	}
	if v := strings.TrimSpace(r.Header.Get("X-Real-IP")); v != "" {
		return v
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// securityHeaders 给面板页面补上基础安全响应头
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}
