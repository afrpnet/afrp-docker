package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestUnauthenticatedRequestIsRejected(t *testing.T) {
	setup(t)
	auth := newPanelAuth(panelCredential{User: "admin", Password: "s3cret"})

	rec := httptest.NewRecorder()
	auth.middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})).ServeHTTP(rec, httptest.NewRequest("GET", "/api/config", nil))

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("未鉴权应返回 401，实际 %d", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("WWW-Authenticate"), "Basic") {
		t.Fatal("应带 Basic 认证头")
	}
}

func TestBasicAuthPassesAndSetsSessionCookie(t *testing.T) {
	setup(t)
	auth := newPanelAuth(panelCredential{User: "admin", Password: "s3cret"})

	req := httptest.NewRequest("GET", "/", nil)
	req.SetBasicAuth("admin", "s3cret")
	rec := httptest.NewRecorder()
	auth.middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("正确口令应放行，实际 %d", rec.Code)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != panelSessionCookie {
		t.Fatal("通过后应下发会话 Cookie")
	}
}

func TestSessionCookieAuthorizesFollowUpRequests(t *testing.T) {
	setup(t)
	auth := newPanelAuth(panelCredential{User: "admin", Password: "s3cret"})

	req := httptest.NewRequest("GET", "/api/status", nil)
	req.AddCookie(&http.Cookie{Name: panelSessionCookie, Value: auth.sessionToken()})
	rec := httptest.NewRecorder()
	auth.middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("凭 Cookie 应放行，实际 %d", rec.Code)
	}
}

func TestTokenHeaderAuthorizes(t *testing.T) {
	setup(t)
	auth := newPanelAuth(panelCredential{User: "admin", Password: "s3cret"})

	req := httptest.NewRequest("GET", "/api/status", nil)
	req.Header.Set("X-AFRP-Token", "s3cret")
	rec := httptest.NewRecorder()
	auth.middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("令牌头应放行，实际 %d", rec.Code)
	}
}

func TestRepeatedFailuresGetLocked(t *testing.T) {
	setup(t)
	auth := newPanelAuth(panelCredential{User: "admin", Password: "s3cret"})

	handler := auth.middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	}))
	for i := 0; i < panelAuthMaxFails; i++ {
		req := httptest.NewRequest("GET", "/", nil)
		req.SetBasicAuth("admin", "wrong")
		req.RemoteAddr = "10.0.0.9:1234"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
	}

	// 继续用错口令应被临时锁定
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req.SetBasicAuth("admin", "wrong")
	req.RemoteAddr = "10.0.0.9:1234"
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("连续失败后应锁定，实际 %d", rec.Code)
	}

	// 锁定不应把正确口令的本人挡在门外
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/", nil)
	req.SetBasicAuth("admin", "s3cret")
	req.RemoteAddr = "10.0.0.9:1234"
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("正确口令应照常放行，实际 %d", rec.Code)
	}
}

func TestResolvePanelCredentialUsesEnvFirst(t *testing.T) {
	setup(t)
	t.Setenv("AFRP_WEB_USER", "root")
	t.Setenv("AFRP_WEB_PASSWORD", "from-env")

	cred, generated, err := resolvePanelCredential()
	if err != nil {
		t.Fatal(err)
	}
	if generated {
		t.Fatal("环境变量提供口令时不该重新生成")
	}
	if cred.User != "root" || cred.Password != "from-env" {
		t.Fatalf("应取环境变量，实际 %+v", cred)
	}
}

func TestResolvePanelCredentialGeneratesAndPersists(t *testing.T) {
	_, dir := setup(t)
	t.Setenv("AFRP_WEB_USER", "")
	t.Setenv("AFRP_WEB_PASSWORD", "")

	cred, generated, err := resolvePanelCredential()
	if err != nil {
		t.Fatal(err)
	}
	if !generated {
		t.Fatal("没有任何来源时应生成口令")
	}
	if cred.Password == "" {
		t.Fatal("生成的口令不能为空")
	}

	data, err := os.ReadFile(filepath.Join(dir, "config", panelAuthFileName))
	if err != nil {
		t.Fatalf("凭据文件未落盘: %v", err)
	}
	var saved panelCredential
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Password != cred.Password {
		t.Fatal("落盘的口令与返回的不一致")
	}

	// 再次读取应复用已生成的口令
	again, generated2, err := resolvePanelCredential()
	if err != nil {
		t.Fatal(err)
	}
	if generated2 || again.Password != cred.Password {
		t.Fatal("第二次应复用已生成的口令")
	}
}

func TestConfigAPIDoesNotLeakSecrets(t *testing.T) {
	setup(t)
	writeCfg(t, Config{
		User:              "u",
		ClientSecret:      "top-secret",
		LoginToken:        "login-token",
		AccountSecrets:    map[string]string{"u": "top-secret", "v": "other-secret"},
		WebServerEnabled:  true,
		WebServerUser:     "panel",
		WebServerPassword: "panel-pass",
	})

	rec := httptest.NewRecorder()
	handleConfig(rec, httptest.NewRequest("GET", "/api/config", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("应返回 200，实际 %d", rec.Code)
	}
	body := rec.Body.String()
	for _, leak := range []string{"top-secret", "other-secret", "login-token", "panel-pass"} {
		if strings.Contains(body, leak) {
			t.Fatalf("配置接口泄露了密钥 %q: %s", leak, body)
		}
	}
	// 面板自身的信息还要留着，页面要显示
	if !strings.Contains(body, "panel") {
		t.Fatal("面板账号不该被抹掉，页面需要显示")
	}
}

func TestPanelCredentialEndpointReturnsDashboardPassword(t *testing.T) {
	setup(t)
	writeCfg(t, Config{WebServerEnabled: true, WebServerUser: "panel", WebServerPassword: "panel-pass"})

	rec := httptest.NewRecorder()
	handlePanelCredential(rec, httptest.NewRequest("GET", "/api/panel-credential", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("应返回 200，实际 %d", rec.Code)
	}
	var got map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["user"] != "panel" || got["password"] != "panel-pass" {
		t.Fatalf("应返回面板账号密码，实际 %+v", got)
	}
}

func TestSecretFilePermissionsAreRestrictive(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 不支持 POSIX 权限位")
	}
	setup(t)
	cfg := Config{User: "u", ClientSecret: "s", ServerAddr: "127.0.0.1", ServerPort: 7000}
	saveConfig(cfg)
	writeFrpcConfig(cfg)

	for _, f := range []string{configFile, frpcConfigFile} {
		info, err := os.Stat(f)
		if err != nil {
			t.Fatalf("%s 不存在: %v", f, err)
		}
		if perm := info.Mode().Perm(); perm != 0600 {
			t.Fatalf("%s 权限应为 0600，实际 %o", f, perm)
		}
	}
}
