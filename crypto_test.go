package main

import (
	"encoding/json"
	"os"
	"runtime"
	"strings"
	"testing"
)

// 每次测试都把运行时路径指到临时目录，并清掉可能干扰的环境变量
func setupSecure(t *testing.T) string {
	t.Helper()
	_, dir := setup(t)
	os.Unsetenv("AFRP_WEB_MASTER_KEY")
	os.Unsetenv("AFRP_WEB_USER")
	os.Unsetenv("AFRP_WEB_PASSWORD")
	return dir
}

func TestSecretEncryptedOnDisk(t *testing.T) {
	setupSecure(t)

	cfg := Config{Enabled: true, User: "u", ClientSecret: "plain-secret-value",
		AccountSecrets: map[string]string{"u": "plain-secret-value"}, LoginToken: "token-plain"}
	saveConfig(cfg)

	raw, err := os.ReadFile(configFile)
	if err != nil {
		t.Fatalf("读配置文件失败: %v", err)
	}
	if strings.Contains(string(raw), "plain-secret-value") {
		t.Fatal("密钥不该以明文落在配置文件里")
	}
	if !strings.Contains(string(raw), secretCipherPrefix) {
		t.Fatal("配置文件里应能看到密文标记")
	}

	// 文件权限收紧（Windows 没有 POSIX 权限，跳过）
	if runtime.GOOS != "windows" {
		info, err := os.Stat(configFile)
		if err != nil {
			t.Fatalf("取配置文件信息失败: %v", err)
		}
		if info.Mode().Perm() != 0600 {
			t.Fatalf("配置文件权限应为 0600，实际 %v", info.Mode().Perm())
		}
	}

	// 读回来仍是明文可用
	got := loadConfig()
	if got.currentSecret() != "plain-secret-value" {
		t.Fatalf("读回的密钥不对: %q", got.currentSecret())
	}
	if got.LoginToken != "token-plain" {
		t.Fatalf("读回的登录令牌不对: %q", got.LoginToken)
	}
}

func TestPlaintextConfigMigratesToCipher(t *testing.T) {
	setupSecure(t)

	// 老版本的配置文件里是明文
	legacy := Config{Enabled: true, User: "u", ClientSecret: "legacy-secret",
		AccountSecrets: map[string]string{"u": "legacy-secret"}}
	data, _ := json.Marshal(legacy)
	os.WriteFile(configFile, data, 0600)

	got := loadConfig()
	if got.currentSecret() != "legacy-secret" {
		t.Fatalf("老配置读出的密钥不对: %q", got.currentSecret())
	}

	saveConfig(got)
	raw, _ := os.ReadFile(configFile)
	if strings.Contains(string(raw), "legacy-secret") {
		t.Fatal("保存后不该再有明文密钥")
	}
}

func TestDecryptFailsWithOtherMasterKey(t *testing.T) {
	setupSecure(t)

	saveConfig(Config{User: "u", ClientSecret: "secret-a"})

	// 换一把主密钥，之前存的密文解不开
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	os.WriteFile(masterKeyPath(), key, 0600)

	got := loadConfig()
	if got.currentSecret() != "" {
		t.Fatalf("主密钥换了之后不该拿到密钥，实际 %q", got.currentSecret())
	}
	// 密文本身要留着，不能因为解不开就把数据丢了
	raw, _ := os.ReadFile(configFile)
	if !strings.Contains(string(raw), secretCipherPrefix) {
		t.Fatal("解不开时原始密文应保留")
	}
}

func TestMasterKeyFromEnv(t *testing.T) {
	setupSecure(t)

	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = byte(i)
	}
	os.Setenv("AFRP_WEB_MASTER_KEY", "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	defer os.Unsetenv("AFRP_WEB_MASTER_KEY")

	enc, err := encryptSecret("hello")
	if err != nil {
		t.Fatalf("加密失败: %v", err)
	}
	plain, ok := decryptSecret(enc)
	if !ok || plain != "hello" {
		t.Fatalf("解密结果不对: %q %v", plain, ok)
	}
}
