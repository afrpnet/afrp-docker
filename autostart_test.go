package main

import (
	"bytes"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// setup 把运行时路径指向临时目录，并返回日志缓冲区
func setup(t *testing.T) (*bytes.Buffer, string) {
	t.Helper()
	dir := t.TempDir()
	configDir = filepath.Join(dir, "config")
	configFile = filepath.Join(configDir, "config.json")
	frpcConfigFile = filepath.Join(configDir, "frpc.toml")
	logFile = filepath.Join(dir, "logs", "frpc.log")
	os.MkdirAll(configDir, 0755)
	os.MkdirAll(filepath.Dir(logFile), 0755)

	buf := &bytes.Buffer{}
	log.SetOutput(buf)
	return buf, dir
}

func writeCfg(t *testing.T, cfg Config) {
	t.Helper()
	data, _ := json.Marshal(cfg)
	os.WriteFile(configFile, data, 0644)
}

func TestAutoStartSkipsWhenNotEnabled(t *testing.T) {
	buf, _ := setup(t)
	writeCfg(t, Config{Enabled: false, AutoStart: true, User: "u", AccountSecrets: map[string]string{"u": "s"}})

	autoStartFrpc()
	if frpcCmd != nil {
		t.Fatal("未启用时不该启动 frpc")
	}
	if strings.Contains(buf.String(), "自动启动") {
		t.Fatalf("不该有启动日志: %s", buf.String())
	}
}

func TestAutoStartSkipsWithoutAutoStartFlag(t *testing.T) {
	buf, _ := setup(t)
	writeCfg(t, Config{Enabled: true, AutoStart: false, User: "u", AccountSecrets: map[string]string{"u": "s"}})

	autoStartFrpc()
	if frpcCmd != nil {
		t.Fatal("auto_start 为假时不该启动 frpc")
	}
	if strings.Contains(buf.String(), "自动启动") {
		t.Fatalf("不该有启动日志: %s", buf.String())
	}
}

func TestAutoStartAttemptsWhenEnabledAndSecretPresent(t *testing.T) {
	buf, _ := setup(t)
	writeCfg(t, Config{Enabled: true, AutoStart: true, User: "u", AccountSecrets: map[string]string{"u": "secret"},
		ServerAddr: "127.0.0.1", ServerPort: 7000, AuthOIDCTokenEndpoint: "https://x/token", AuthOIDCAudience: "frp-server", AuthOIDCScope: "frp"})

	autoStartFrpc()
	// 测试环境没有 frpc 二进制，启动必然失败，但必须走到启动这一步
	if !strings.Contains(buf.String(), "自动启动 frpc 失败") {
		t.Fatalf("应尝试启动并报错，实际日志: %s", buf.String())
	}
	if _, err := os.Stat(frpcConfigFile); err != nil {
		t.Fatalf("frpc.toml 未生成: %v", err)
	}
}

func TestWatchdogSkipsWhenAutoStartOff(t *testing.T) {
	buf, _ := setup(t)
	writeCfg(t, Config{Enabled: true, AutoStart: false, User: "u", AccountSecrets: map[string]string{"u": "s"}})

	stop := make(chan struct{})
	go func() { watchFrpc(); close(stop) }()
	time.Sleep(6 * time.Second)
	if frpcCmd != nil {
		t.Fatal("auto_start 关闭时守护不该拉起 frpc")
	}
	if strings.Contains(buf.String(), "自动拉起") {
		t.Fatalf("不该自动拉起: %s", buf.String())
	}
	close(stop)
}

func TestWatchdogRestartsWhenNotRunning(t *testing.T) {
	buf, _ := setup(t)
	writeCfg(t, Config{Enabled: true, AutoStart: true, User: "u", AccountSecrets: map[string]string{"u": "s"},
		ServerAddr: "127.0.0.1", ServerPort: 7000})

	stop := make(chan struct{})
	go func() { watchFrpc(); close(stop) }()
	time.Sleep(6 * time.Second)
	if !strings.Contains(buf.String(), "自动拉起") {
		t.Fatalf("守护应尝试拉起，日志: %s", buf.String())
	}
	close(stop)
}
