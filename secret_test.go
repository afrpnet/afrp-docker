package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
)

// 老版本留下的宽松权限，写回时必须收紧
func TestSaveTightensExistingFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 不支持 POSIX 权限位")
	}
	setup(t)
	os.WriteFile(configFile, []byte("{}"), 0644)
	os.WriteFile(frpcConfigFile, []byte("serverPort = 7000\n"), 0644)

	cfg := Config{User: "u", ClientSecret: "s", ServerAddr: "127.0.0.1", ServerPort: 7000}
	saveConfig(cfg)
	writeFrpcConfig(cfg)

	for _, f := range []string{configFile, frpcConfigFile} {
		info, err := os.Stat(f)
		if err != nil {
			t.Fatalf("%s 不存在: %v", f, err)
		}
		if perm := info.Mode().Perm(); perm != 0600 {
			t.Fatalf("%s 权限应被收紧到 0600，实际 %o", f, perm)
		}
	}
}

// 密钥接口不回显明文，只给掩码和磁盘上的密文
func TestSecretAPIDoesNotReturnPlaintext(t *testing.T) {
	setup(t)
	saveConfig(Config{User: "u", ClientSecret: "plain-secret-value",
		AccountSecrets: map[string]string{"u": "plain-secret-value"}})

	rec := httptest.NewRecorder()
	handleSecret(rec, httptest.NewRequest("GET", "/api/secret", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("应返回 200，实际 %d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "plain-secret-value") {
		t.Fatalf("密钥接口泄露了明文: %s", body)
	}

	var got map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["secret_set"] != true {
		t.Fatal("应标记密钥已设置")
	}
	if masked, _ := got["secret_masked"].(string); masked == "" {
		t.Fatal("应给出掩码")
	}
	cipher, _ := got["secret_cipher"].(string)
	if !strings.HasPrefix(cipher, secretCipherPrefix) {
		t.Fatalf("应给出磁盘上的密文，实际 %q", cipher)
	}
}

// 配置文件里的密钥在页面上换成占位符，保存时还原成真实密钥
func TestFrpcTomlMasksSecretAndRestoresOnSave(t *testing.T) {
	setup(t)
	saveConfig(Config{User: "u", ClientSecret: "real-secret",
		AccountSecrets: map[string]string{"u": "real-secret"}})

	content := `serverAddr = "1.2.3.4"
serverPort = 7000
user = "u"

auth.method = "oidc"
auth.oidc.clientID = "u"
auth.oidc.clientSecret = "real-secret"
auth.oidc.tokenEndpointURL = "https://example.com/token"
`
	os.WriteFile(frpcConfigFile, []byte(content), 0600)

	rec := httptest.NewRecorder()
	handleFrpcToml(rec, httptest.NewRequest("GET", "/api/frpc-toml", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("应返回 200，实际 %d", rec.Code)
	}
	var got map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	shown, _ := got["content"].(string)
	if strings.Contains(shown, "real-secret") {
		t.Fatalf("配置文件接口泄露了明文: %s", shown)
	}
	if !strings.Contains(shown, tomlSecretPlaceholder) {
		t.Fatalf("应显示占位符: %s", shown)
	}

	// 保存时占位符要还原成真实密钥
	payload, _ := json.Marshal(map[string]string{"content": shown})
	rec = httptest.NewRecorder()
	handleFrpcToml(rec, httptest.NewRequest("POST", "/api/frpc-toml", strings.NewReader(string(payload))))
	if rec.Code != http.StatusOK {
		t.Fatalf("应返回 200，实际 %d", rec.Code)
	}
	saved, err := os.ReadFile(frpcConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), `auth.oidc.clientSecret = "real-secret"`) {
		t.Fatalf("保存后应还原真实密钥，实际:\n%s", saved)
	}
}
